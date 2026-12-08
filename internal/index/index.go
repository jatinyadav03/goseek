// Package index implements an inverted index with BM25 ranking.
//
// An inverted index maps each term to the list of documents containing it
// (its "postings list"), the same core structure used by Lucene,
// Elasticsearch and web search engines. To answer a query we only touch the
// postings of the query's terms instead of scanning every document.
package index

import (
	"compress/gzip"
	"encoding/gob"
	"fmt"
	"math"
	"os"

	"goseek/internal/textproc"
)

// Document is one indexed page.
type Document struct {
	URL      string
	Title    string
	Text     string  // stored (truncated) body, used for snippets
	Len      int     // number of terms, used by BM25 length normalisation
	PageRank float64 // link-based authority score, filled in after build
}

// Posting records that a term appears TF times in document Doc.
type Posting struct {
	Doc uint32
	TF  uint32
}

// Index is the searchable, serialisable structure.
type Index struct {
	Docs     []Document
	Postings map[string][]Posting // term -> postings, sorted by Doc ascending
	Words    map[string]uint32    // surface word -> frequency (autocomplete, spelling)
	TotalLen int64                // sum of Docs[i].Len, for the average length
	MaxPR    float64              // largest PageRank, to normalise scores to [0,1]
}

// TitleBoost: title terms are counted this many times. A cheap form of
// field weighting (BM25F does this properly with per-field normalisation).
const TitleBoost = 3

// maxStoredText bounds memory used for snippets. Matches past this point are
// still indexed, but the snippet falls back to the page start. Trade-off:
// storing term positions in postings would fix that at the cost of a much
// larger index (this is what Lucene's "term vectors" are for).
const maxStoredText = 100_000

// New returns an empty index ready for Add.
func New() *Index {
	return &Index{Postings: map[string][]Posting{}, Words: map[string]uint32{}}
}

// Add indexes one document and returns its ID. IDs are assigned in increasing
// order, so every postings list stays sorted by Doc without extra work.
func (ix *Index) Add(url, title, text string) uint32 {
	id := uint32(len(ix.Docs))
	tf := map[string]uint32{}
	n := 0
	for _, t := range textproc.Tokenize(title) {
		tf[t] += TitleBoost
		n += TitleBoost
	}
	for _, t := range textproc.Tokenize(text) {
		tf[t]++
		n++
	}
	for term, c := range tf {
		ix.Postings[term] = append(ix.Postings[term], Posting{Doc: id, TF: c})
	}
	for _, w := range textproc.Words(title + " " + text) {
		if len(w) >= 3 && len(w) <= 25 && !textproc.IsStopword(w) && !isNumber(w) {
			ix.Words[w]++
		}
	}
	if len(text) > maxStoredText {
		text = text[:maxStoredText]
	}
	ix.Docs = append(ix.Docs, Document{URL: url, Title: title, Text: text, Len: n})
	ix.TotalLen += int64(n)
	return id
}

// PruneWords drops words seen fewer than minFreq times. Typos and one-off
// tokens would otherwise bloat the autocomplete trie and spelling dictionary.
func (ix *Index) PruneWords(minFreq uint32) {
	for w, c := range ix.Words {
		if c < minFreq {
			delete(ix.Words, w)
		}
	}
}

// SetPageRank stores link-analysis scores (one per document).
func (ix *Index) SetPageRank(pr []float64) error {
	if len(pr) != len(ix.Docs) {
		return fmt.Errorf("pagerank has %d scores for %d docs", len(pr), len(ix.Docs))
	}
	ix.MaxPR = 0
	for i, s := range pr {
		ix.Docs[i].PageRank = s
		ix.MaxPR = math.Max(ix.MaxPR, s)
	}
	return nil
}

// DocFreq is the number of documents containing term (already stemmed).
func (ix *Index) DocFreq(term string) int { return len(ix.Postings[term]) }

// AvgDocLen is the mean document length in terms.
func (ix *Index) AvgDocLen() float64 {
	if len(ix.Docs) == 0 {
		return 0
	}
	return float64(ix.TotalLen) / float64(len(ix.Docs))
}

func isNumber(w string) bool {
	for _, r := range w {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

// Save writes the index to path as gzip-compressed gob.
// It writes to a temp file first and renames, so a crash never leaves a
// half-written index behind (rename is atomic on the same filesystem).
func (ix *Index) Save(path string) error {
	tmp := path + ".tmp"
	f, err := os.Create(tmp)
	if err != nil {
		return err
	}
	zw := gzip.NewWriter(f)
	if err := gob.NewEncoder(zw).Encode(ix); err != nil {
		f.Close()
		return err
	}
	if err := zw.Close(); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// Load reads an index written by Save.
func Load(path string) (*Index, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	zr, err := gzip.NewReader(f)
	if err != nil {
		return nil, err
	}
	ix := New()
	if err := gob.NewDecoder(zr).Decode(ix); err != nil {
		return nil, fmt.Errorf("decode index: %w", err)
	}
	return ix, nil
}
