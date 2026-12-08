package spell

import (
	"fmt"
	"math/rand"
	"sort"
	"testing"
)

func TestDistance(t *testing.T) {
	cases := []struct {
		a, b string
		d    int
	}{
		{"", "", 0}, {"abc", "", 3}, {"", "abc", 3}, {"kitten", "sitting", 3},
		{"flaw", "lawn", 2}, {"search", "serach", 2}, {"go", "go", 0}, {"café", "cafe", 1},
	}
	for _, c := range cases {
		if got := Distance(c.a, c.b); got != c.d {
			t.Errorf("Distance(%q,%q) = %d, want %d", c.a, c.b, got, c.d)
		}
		if got := Distance(c.b, c.a); got != c.d {
			t.Errorf("Distance not symmetric for %q,%q", c.a, c.b)
		}
	}
}

func TestCorrect(t *testing.T) {
	var bk BKTree
	for w, f := range map[string]uint32{"search": 100, "engine": 80, "golang": 60, "concurrency": 40, "starch": 2, "cat": 5,
		"change": 90, "channel": 10} {
		bk.Add(w, f)
	}
	cases := map[string]string{
		"serch": "search", "enigne": "engine", "goland": "golang",
		"concurency": "concurrency", "search": "", "zzzzzz": "", "cot": "cat",
		"channle": "channel", // swap = 1 edit, so it beats the more frequent "change"
	}
	for in, want := range cases {
		if got := bk.Correct(in); got != want {
			t.Errorf("Correct(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestTranspositionDistance(t *testing.T) {
	cases := []struct {
		a, b string
		d    int
	}{
		{"channle", "channel", 1}, {"channle", "change", 2}, {"ab", "ba", 1},
		{"kitten", "sitting", 3}, {"", "abc", 3}, {"abc", "abc", 0}, {"ca", "abc", 3},
	}
	for _, c := range cases {
		if got := TranspositionDistance(c.a, c.b); got != c.d {
			t.Errorf("TranspositionDistance(%q,%q) = %d, want %d", c.a, c.b, got, c.d)
		}
	}
}

// The BK-tree must return exactly what a brute-force scan returns,
// while visiting fewer nodes.
func TestBKTreeMatchesBruteForce(t *testing.T) {
	rng := rand.New(rand.NewSource(3))
	letters := "abcdefghij"
	var dict []string
	var bk BKTree
	for i := 0; i < 5000; i++ {
		b := make([]byte, 4+rng.Intn(6))
		for j := range b {
			b[j] = letters[rng.Intn(len(letters))]
		}
		dict = append(dict, string(b))
		bk.Add(string(b), 1)
	}
	totalVisited := 0
	for q := 0; q < 50; q++ {
		query := dict[rng.Intn(len(dict))] + "x"
		got, visited := bk.Search(query, 2)
		totalVisited += visited
		var want []string
		seen := map[string]bool{}
		for _, w := range dict {
			if !seen[w] && Distance(query, w) <= 2 {
				want = append(want, w)
			}
			seen[w] = true
		}
		var gotWords []string
		for _, m := range got {
			gotWords = append(gotWords, m.Word)
		}
		sort.Strings(want)
		sort.Strings(gotWords)
		if fmt.Sprint(want) != fmt.Sprint(gotWords) {
			t.Fatalf("query %q: bk-tree %v != brute force %v", query, gotWords, want)
		}
	}
	t.Logf("avg nodes visited: %d of %d", totalVisited/50, bk.Len())
}

func BenchmarkDistance(b *testing.B) {
	for i := 0; i < b.N; i++ {
		Distance("concurrency", "concurency")
	}
}
