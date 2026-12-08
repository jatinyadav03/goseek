package engine

import (
	"reflect"
	"strings"
	"testing"

	"goseek/internal/index"
)

func testEngine() *Engine {
	ix := index.New()
	ix.Add("https://x/go", "Golang concurrency", "Goroutines and channels make concurrency in golang simple. Golang scheduler.")
	ix.Add("https://x/search", "Search engines", "A search engine crawls pages, builds an inverted index and ranks results. Search search.")
	ix.Add("https://x/sea", "The sea", "Season by the seaside. The sea is calm this season.")
	return New(ix, 10)
}

func TestSearchFindsAndSnippets(t *testing.T) {
	r := testEngine().Search("inverted index", 1, 10)
	if r.Total != 1 || r.Results[0].URL != "https://x/search" {
		t.Fatalf("unexpected results: %+v", r)
	}
	if !strings.Contains(r.Results[0].Snippet, "inverted") {
		t.Errorf("snippet missing query word: %q", r.Results[0].Snippet)
	}
}

func TestAutoCorrectWhenNothingFound(t *testing.T) {
	r := testEngine().Search("concurency", 1, 10)
	if r.SearchedFor != "concurrency" || r.Total != 1 {
		t.Fatalf("expected auto-correct to 'concurrency', got %+v", r)
	}
}

func TestDidYouMeanWhenSomethingFound(t *testing.T) {
	// "golang" matches; "chanels" is a typo -> results still shown, plus a hint.
	r := testEngine().Search("golang chanels", 1, 10)
	if r.Total == 0 || r.SearchedFor != "" || r.DidYouMean != "golang channels" {
		t.Fatalf("got %+v", r)
	}
}

func TestCacheHit(t *testing.T) {
	e := testEngine()
	if e.Search("search engine", 1, 10).Cached {
		t.Fatal("first query should not be cached")
	}
	r := e.Search("  SEARCH   Engine ", 1, 10) // same normalised words
	if !r.Cached || r.Query != "SEARCH   Engine" {
		t.Fatalf("second query should hit the cache: %+v", r)
	}
	if s := e.Stats().Cache; s.Hits != 1 || s.Misses != 1 {
		t.Errorf("cache stats = %+v", s)
	}
}

func TestSuggest(t *testing.T) {
	e := testEngine()
	got := e.Suggest("golang sea", 3)
	want := []string{"golang search", "golang sea", "golang season"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Suggest = %v, want %v", got, want)
	}
	if got := e.Suggest("golang ", 3); got != nil {
		t.Errorf("trailing space should give no suggestions, got %v", got)
	}
	if got := e.Suggest("", 3); got != nil {
		t.Errorf("empty input gave %v", got)
	}
}

func TestLimits(t *testing.T) {
	e := testEngine()
	r := e.Search(strings.Repeat("é", 1000), -5, 10_000)
	if r.Page != 1 || r.PageSize != MaxPageSize || len([]rune(r.Query)) != MaxQueryLen {
		t.Errorf("limits not applied: page=%d size=%d qlen=%d", r.Page, r.PageSize, len([]rune(r.Query)))
	}
}
