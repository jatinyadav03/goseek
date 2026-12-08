// Package engine wires the index, autocomplete trie, spelling corrector and
// result cache into one query-serving component used by the HTTP server and
// the CLI.
package engine

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"goseek/internal/cache"
	"goseek/internal/index"
	"goseek/internal/spell"
	"goseek/internal/textproc"
	"goseek/internal/trie"
)

// Limits protect the server from expensive requests.
const (
	MaxQueryLen = 200
	MaxPageSize = 50
	MaxPage     = 100
	snippetLen  = 220
)

// Engine is safe for concurrent use: the index, trie and BK-tree are
// read-only after construction and the cache has its own lock.
type Engine struct {
	ix    *index.Index
	trie  *trie.Trie
	spell *spell.BKTree
	cache *cache.LRU[string, Response]
	built time.Duration
}

// Result is one search hit as shown to users.
type Result struct {
	URL      string  `json:"url"`
	Title    string  `json:"title"`
	Snippet  string  `json:"snippet"`
	Score    float64 `json:"score"`
	BM25     float64 `json:"bm25"`
	PageRank float64 `json:"pagerank"`
}

// Response is a page of search results.
type Response struct {
	Query       string   `json:"query"`
	SearchedFor string   `json:"searched_for,omitempty"` // set when we auto-corrected a zero-result query
	DidYouMean  string   `json:"did_you_mean,omitempty"`
	Total       int      `json:"total"`
	Page        int      `json:"page"`
	PageSize    int      `json:"page_size"`
	Results     []Result `json:"results"`
	Terms       []string `json:"terms"` // stemmed terms, for highlighting
	TookMs      float64  `json:"took_ms"`
	Cached      bool     `json:"cached"`
}

// New builds the in-memory helper structures from a loaded index.
func New(ix *index.Index, cacheSize int) *Engine {
	start := time.Now()
	e := &Engine{ix: ix, trie: trie.New(10), spell: &spell.BKTree{}, cache: cache.New[string, Response](cacheSize)}

	// Sorted insertion makes the BK-tree shape (and therefore results on
	// ties) identical on every run.
	words := make([]string, 0, len(ix.Words))
	for w := range ix.Words {
		words = append(words, w)
	}
	sort.Strings(words)
	for _, w := range words {
		e.trie.Insert(w, ix.Words[w])
		e.spell.Add(w, ix.Words[w])
	}
	e.trie.Freeze()
	e.built = time.Since(start)
	return e
}

// Search runs a query with caching and spelling correction.
func (e *Engine) Search(q string, page, size int) Response {
	start := time.Now()
	q = strings.TrimSpace(q)
	if r := []rune(q); len(r) > MaxQueryLen {
		q = string(r[:MaxQueryLen]) // cut on a character boundary, not a byte
	}
	page = clamp(page, 1, MaxPage)
	size = clamp(size, 1, MaxPageSize)

	// Cache key uses the normalised words, so "Go  Lang" and "go lang" share an entry.
	key := fmt.Sprintf("%s|%d|%d", strings.Join(textproc.Words(q), " "), page, size)
	if r, ok := e.cache.Get(key); ok {
		r.Query = q
		r.Cached = true
		r.TookMs = ms(time.Since(start))
		return r
	}

	resp := Response{Query: q, Page: page, PageSize: size}
	offset := (page - 1) * size
	res := e.ix.Search(q, offset, size)

	if fixed := e.Correct(q); fixed != "" {
		if res.Total == 0 {
			// Nothing found: search the corrected query instead (like Google's
			// "Showing results for ...").
			res = e.ix.Search(fixed, offset, size)
			resp.SearchedFor = fixed
		} else {
			resp.DidYouMean = fixed
		}
	}

	resp.Total = res.Total
	resp.Terms = res.Terms
	resp.Results = make([]Result, 0, len(res.Hits))
	for _, h := range res.Hits {
		d := e.ix.Docs[h.Doc]
		resp.Results = append(resp.Results, Result{
			URL: d.URL, Title: d.Title, Snippet: e.ix.Snippet(h.Doc, res.Terms, snippetLen),
			Score: h.Score, BM25: h.BM25, PageRank: h.PageRank,
		})
	}
	resp.TookMs = ms(time.Since(start))
	e.cache.Put(key, resp)
	return resp
}

// Correct returns q with unknown words replaced by their closest dictionary
// word, or "" if no word needed changing.
func (e *Engine) Correct(q string) string {
	words := textproc.Words(q)
	changed := false
	for i, w := range words {
		if len(w) < 3 || textproc.IsStopword(w) || e.known(w) {
			continue
		}
		if c := e.spell.Correct(w); c != "" {
			words[i] = c
			changed = true
		}
	}
	if !changed {
		return ""
	}
	return strings.Join(words, " ")
}

// known: the exact word was seen, or its stem is indexed.
func (e *Engine) known(w string) bool {
	if _, ok := e.ix.Words[w]; ok {
		return true
	}
	return e.ix.DocFreq(textproc.Stem(w)) > 0
}

// Suggest autocompletes the LAST word of q and keeps the words before it,
// so "binary sea" -> "binary search", "binary searching", ...
func (e *Engine) Suggest(q string, k int) []string {
	k = clamp(k, 1, 10)
	if len(q) > MaxQueryLen {
		return nil
	}
	lower := strings.ToLower(q)
	if lower == "" || strings.HasSuffix(lower, " ") {
		return nil // user finished the word; nothing to complete
	}
	words := textproc.Words(lower)
	if len(words) == 0 {
		return nil
	}
	last := words[len(words)-1]
	prefix := strings.Join(words[:len(words)-1], " ")
	if prefix != "" {
		prefix += " "
	}
	var out []string
	for _, s := range e.trie.Complete(last, k) {
		out = append(out, prefix+s.Word)
	}
	return out
}

// Stats describes the loaded index and engine.
type Stats struct {
	Documents    int         `json:"documents"`
	Terms        int         `json:"terms"`
	Postings     int         `json:"postings"`
	AvgDocLen    float64     `json:"avg_doc_len"`
	Vocabulary   int         `json:"vocabulary"`
	EngineInitMs float64     `json:"engine_init_ms"`
	Cache        cache.Stats `json:"cache"`
}

// Stats returns a snapshot.
func (e *Engine) Stats() Stats {
	postings := 0
	for _, p := range e.ix.Postings {
		postings += len(p)
	}
	return Stats{
		Documents: len(e.ix.Docs), Terms: len(e.ix.Postings), Postings: postings,
		AvgDocLen: e.ix.AvgDocLen(), Vocabulary: e.trie.Len(),
		EngineInitMs: ms(e.built), Cache: e.cache.Stats(),
	}
}

func clamp(v, lo, hi int) int { return max(lo, min(v, hi)) }

func ms(d time.Duration) float64 { return float64(d.Microseconds()) / 1000 }
