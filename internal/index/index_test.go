package index

import (
	"fmt"
	"math/rand"
	"path/filepath"
	"strings"
	"testing"
)

func sample() *Index {
	ix := New()
	ix.Add("u0", "Go concurrency", "Goroutines and channels make concurrency simple in Go.")
	ix.Add("u1", "Cooking pasta", "Boil water, add salt, cook pasta for ten minutes.")
	ix.Add("u2", "Channels in depth", "Buffered channels, unbuffered channels, and select statements explained with channels.")
	ix.Add("u3", "A very long page", strings.Repeat("filler text about nothing in particular ", 200)+" channels")
	return ix
}

func TestSearchRanksRelevantFirst(t *testing.T) {
	r := sample().Search("channels", 0, 10)
	if r.Total != 3 {
		t.Fatalf("total = %d, want 3", r.Total)
	}
	// u2 has "channels" in its title (boosted) and many times in a short body.
	if r.Hits[0].Doc != 2 {
		t.Errorf("top hit = %d, want 2", r.Hits[0].Doc)
	}
	// u3 mentions it once in a huge page: BM25 length normalisation ranks it last.
	if last := r.Hits[len(r.Hits)-1].Doc; last != 3 {
		t.Errorf("last hit = %d, want 3 (long document)", last)
	}
}

func TestSearchNoMatchAndEmpty(t *testing.T) {
	ix := sample()
	if r := ix.Search("kubernetes", 0, 10); r.Total != 0 || len(r.Hits) != 0 {
		t.Errorf("unexpected hits: %+v", r)
	}
	if r := ix.Search("the and of", 0, 10); r.Total != 0 {
		t.Errorf("stopword-only query should match nothing, got %d", r.Total)
	}
	if r := New().Search("go", 0, 10); r.Total != 0 {
		t.Errorf("empty index returned hits")
	}
}

func TestStemmingMatches(t *testing.T) {
	if r := sample().Search("cooking", 0, 10); r.Total != 1 || r.Hits[0].Doc != 1 {
		t.Fatalf("'cooking' should match doc 1 via stem 'cook': %+v", r)
	}
}

func TestPagination(t *testing.T) {
	ix := sample()
	all := ix.Search("channels", 0, 10).Hits
	p1 := ix.Search("channels", 0, 2).Hits
	p2 := ix.Search("channels", 2, 2).Hits
	got := append(append([]Hit{}, p1...), p2...)
	if len(got) != len(all) {
		t.Fatalf("pages have %d hits, want %d", len(got), len(all))
	}
	for i := range all {
		if got[i].Doc != all[i].Doc {
			t.Errorf("position %d: paged doc %d, full doc %d", i, got[i].Doc, all[i].Doc)
		}
	}
	if r := ix.Search("channels", 50, 10); len(r.Hits) != 0 || r.Total != 3 {
		t.Errorf("offset past end: %+v", r)
	}
}

// The heap-based top-K must agree with simply sorting every score.
func TestTopKMatchesFullSort(t *testing.T) {
	rng := rand.New(rand.NewSource(1))
	words := []string{"alpha", "beta", "gamma", "delta", "omega", "sigma", "kappa"}
	ix := New()
	for i := 0; i < 500; i++ {
		var b strings.Builder
		for j := 0; j < 5+rng.Intn(50); j++ {
			b.WriteString(words[rng.Intn(len(words))] + " ")
		}
		ix.Add(fmt.Sprint(i), "", b.String())
	}
	full := ix.Search("alpha gamma", 0, 1000).Hits
	top := ix.Search("alpha gamma", 0, 10).Hits
	for i := range top {
		if top[i] != full[i] {
			t.Fatalf("rank %d: top-K %+v != full sort %+v", i, top[i], full[i])
		}
	}
}

func TestPageRankBoost(t *testing.T) {
	ix := New()
	ix.Add("a", "", "golang tutorial")
	ix.Add("b", "", "golang tutorial")
	if err := ix.SetPageRank([]float64{0.1, 0.9}); err != nil {
		t.Fatal(err)
	}
	r := ix.Search("golang", 0, 10)
	if r.Hits[0].Doc != 1 {
		t.Errorf("equal text, higher PageRank should win: %+v", r.Hits)
	}
	if err := ix.SetPageRank([]float64{1}); err == nil {
		t.Error("expected length mismatch error")
	}
}

func TestSnippet(t *testing.T) {
	ix := New()
	text := strings.Repeat("intro words here. ", 30) + "The scheduler multiplexes goroutines onto threads. " + strings.Repeat("tail ", 50)
	ix.Add("u", "t", text)
	s := ix.Snippet(0, []string{"goroutin"}, 80)
	if !strings.Contains(s, "goroutines") || !strings.HasPrefix(s, "…") {
		t.Errorf("snippet not centred on match: %q", s)
	}
	// Multi-byte text must never be cut mid-character.
	ix.Add("v", "t", strings.Repeat("नमस्ते ", 100))
	if s := ix.Snippet(1, nil, 50); !strings.HasSuffix(s, "…") || strings.ContainsRune(s, '�') {
		t.Errorf("bad unicode snippet: %q", s)
	}
}

func TestSaveLoadRoundTrip(t *testing.T) {
	ix := sample()
	ix.SetPageRank([]float64{0.4, 0.1, 0.3, 0.2})
	path := filepath.Join(t.TempDir(), "ix.gob")
	if err := ix.Save(path); err != nil {
		t.Fatal(err)
	}
	got, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	a, b := ix.Search("channels go", 0, 10), got.Search("channels go", 0, 10)
	if fmt.Sprint(a.Hits) != fmt.Sprint(b.Hits) {
		t.Errorf("results differ after reload:\n%v\n%v", a.Hits, b.Hits)
	}
}

func BenchmarkSearch(b *testing.B) {
	rng := rand.New(rand.NewSource(1))
	vocab := make([]string, 5000)
	for i := range vocab {
		vocab[i] = fmt.Sprintf("word%d", i)
	}
	ix := New()
	for i := 0; i < 10_000; i++ {
		var sb strings.Builder
		for j := 0; j < 200; j++ {
			// Zipf-like: low word numbers are far more common, like real text.
			sb.WriteString(vocab[int(float64(len(vocab))*rng.Float64()*rng.Float64()*rng.Float64())] + " ")
		}
		ix.Add(fmt.Sprint(i), "", sb.String())
	}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		ix.Search("word10 word200 word3000", 0, 10)
	}
}
