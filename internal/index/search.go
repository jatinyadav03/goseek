package index

import (
	"container/heap"
	"math"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"

	"goseek/internal/textproc"
)

// BM25 parameters. These are the standard defaults used by Lucene.
//
//	k1 controls term-frequency saturation: the 10th "golang" in a page adds
//	   much less than the 1st (unlike raw TF-IDF, which grows linearly).
//	b  controls length normalisation: 0 = ignore length, 1 = fully normalise,
//	   so long pages don't win just by containing more words.
const (
	K1 = 1.2
	B  = 0.75
)

// PageRankWeight blends link authority into the text score:
//
//	final = bm25 * (1 + PageRankWeight * pagerank/maxPagerank)
//
// Multiplicative, so PageRank can reorder relevant pages but can never make
// an irrelevant page (bm25 == 0) appear.
const PageRankWeight = 0.5

// Hit is one ranked result.
type Hit struct {
	Doc      uint32
	Score    float64 // final blended score
	BM25     float64
	PageRank float64
}

// Result is a page of hits plus the total number of matching documents.
type Result struct {
	Total int
	Hits  []Hit
	Terms []string // processed query terms, used for highlighting
}

// IDF is BM25's inverse document frequency. Rare terms get high weight,
// terms in almost every document get weight close to 0. The "1 +" inside
// the log keeps it positive even for terms in more than half the docs.
func (ix *Index) IDF(term string) float64 {
	n := float64(len(ix.Docs))
	df := float64(ix.DocFreq(term))
	return math.Log(1 + (n-df+0.5)/(df+0.5))
}

// Search ranks documents for query and returns hits [offset, offset+limit).
//
// Algorithm (term-at-a-time scoring):
//  1. tokenize the query with the same pipeline used for documents
//  2. for each term, walk its postings list and add its BM25 contribution
//     to an accumulator per document
//  3. keep the best offset+limit documents with a size-bounded min-heap:
//     O(M log K) instead of O(M log M) for sorting all M matches.
func (ix *Index) Search(query string, offset, limit int) Result {
	terms := dedupe(textproc.Tokenize(query))
	res := Result{Terms: terms}
	if len(terms) == 0 || len(ix.Docs) == 0 || limit <= 0 || offset < 0 {
		return res
	}

	avgdl := ix.AvgDocLen()
	scores := map[uint32]float64{}
	for _, t := range terms {
		idf := ix.IDF(t)
		for _, p := range ix.Postings[t] {
			tf := float64(p.TF)
			dl := float64(ix.Docs[p.Doc].Len)
			scores[p.Doc] += idf * tf * (K1 + 1) / (tf + K1*(1-B+B*dl/avgdl))
		}
	}
	res.Total = len(scores)

	k := offset + limit
	h := &minHeap{}
	for doc, bm := range scores {
		hit := Hit{Doc: doc, BM25: bm, PageRank: ix.Docs[doc].PageRank}
		hit.Score = bm
		if ix.MaxPR > 0 {
			hit.Score = bm * (1 + PageRankWeight*hit.PageRank/ix.MaxPR)
		}
		if h.Len() < k {
			heap.Push(h, hit)
		} else if better(hit, (*h)[0]) {
			(*h)[0] = hit
			heap.Fix(h, 0)
		}
	}

	hits := []Hit(*h)
	sort.Slice(hits, func(i, j int) bool { return better(hits[i], hits[j]) })
	if offset >= len(hits) {
		return res
	}
	res.Hits = hits[offset:]
	return res
}

// better orders hits by score, then by doc ID so results are deterministic.
func better(a, b Hit) bool {
	if a.Score != b.Score {
		return a.Score > b.Score
	}
	return a.Doc < b.Doc
}

// minHeap keeps the WORST of the current top-K at the root, so a new hit
// only has to beat the root to get in.
type minHeap []Hit

func (h minHeap) Len() int           { return len(h) }
func (h minHeap) Less(i, j int) bool { return better(h[j], h[i]) }
func (h minHeap) Swap(i, j int)      { h[i], h[j] = h[j], h[i] }
func (h *minHeap) Push(x any)        { *h = append(*h, x.(Hit)) }
func (h *minHeap) Pop() any {
	old := *h
	x := old[len(old)-1]
	*h = old[:len(old)-1]
	return x
}

func dedupe(terms []string) []string {
	seen := map[string]bool{}
	out := terms[:0]
	for _, t := range terms {
		if !seen[t] {
			seen[t] = true
			out = append(out, t)
		}
	}
	return out
}

// Snippet returns a short excerpt of the document around the first word
// whose stem matches one of terms. Falls back to the start of the text.
func (ix *Index) Snippet(doc uint32, terms []string, width int) string {
	text := ix.Docs[doc].Text
	want := map[string]bool{}
	for _, t := range terms {
		want[t] = true
	}

	pos := -1
	start := -1
	for i, r := range text + " " {
		isWord := unicode.IsLetter(r) || unicode.IsDigit(r)
		if isWord && start < 0 {
			start = i
		} else if !isWord && start >= 0 {
			if want[textproc.Stem(strings.ToLower(text[start:i]))] {
				pos = start
				break
			}
			start = -1
		}
	}

	from := 0
	if pos > width/3 {
		from = pos - width/3
	}
	to := min(from+width, len(text))
	from, to = runeBoundary(text, from), runeBoundary(text, to)
	s := strings.TrimSpace(text[from:to])
	if from > 0 {
		s = "…" + s
	}
	if to < len(text) {
		s += "…"
	}
	return s
}

// runeBoundary moves i back to the start of a UTF-8 character so we never
// cut a multi-byte character (e.g. Hindi or emoji) in half.
func runeBoundary(s string, i int) int {
	for i > 0 && i < len(s) && !utf8.RuneStart(s[i]) {
		i--
	}
	return i
}
