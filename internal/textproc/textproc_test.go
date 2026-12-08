package textproc

import (
	"reflect"
	"testing"
)

func TestStem(t *testing.T) {
	cases := map[string]string{
		"ponies": "pony", "caresses": "caress", "cats": "cat", "searches": "search",
		"search": "search", "boxes": "box", "running": "run", "jumped": "jump",
		"stopped": "stop", "falling": "fall", "missed": "miss", "cache": "cach",
		"caches": "cach", "cached": "cach", "caching": "cach", "status": "status",
		"analysis": "analysis", "sing": "sing", "seed": "seed", "trees": "tree",
		"go": "go", "bus": "bus",
	}
	for in, want := range cases {
		if got := Stem(in); got != want {
			t.Errorf("Stem(%q) = %q, want %q", in, got, want)
		}
	}
}

// Related forms must share a stem, or queries miss documents.
func TestStemGroupsAgree(t *testing.T) {
	groups := [][]string{
		{"index", "indexes", "indexed", "indexing"},
		{"crawl", "crawls", "crawled", "crawling"},
		{"rank", "ranks", "ranked", "ranking"},
	}
	for _, g := range groups {
		for _, w := range g[1:] {
			if Stem(w) != Stem(g[0]) {
				t.Errorf("Stem(%q)=%q but Stem(%q)=%q", w, Stem(w), g[0], Stem(g[0]))
			}
		}
	}
}

func TestTokenize(t *testing.T) {
	got := Tokenize("The Crawlers are RUNNING, fast! (and it's 2026)")
	want := []string{"crawler", "run", "fast", "2026"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("Tokenize = %v, want %v", got, want)
	}
}

func TestTokenizeUnicode(t *testing.T) {
	got := Tokenize("Café naïve résumé")
	want := []string{"café", "naïv", "résumé"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("Tokenize = %q, want %q", got, want)
	}
}
