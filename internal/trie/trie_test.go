package trie

import (
	"fmt"
	"math/rand"
	"reflect"
	"testing"
)

func words(s []Suggestion) []string {
	var out []string
	for _, x := range s {
		out = append(out, x.Word)
	}
	return out
}

func TestComplete(t *testing.T) {
	tr := New(3)
	for w, n := range map[string]uint32{"search": 50, "seattle": 5, "season": 20, "sea": 30, "set": 40, "go": 9} {
		tr.Insert(w, n)
	}
	want := []string{"search", "sea", "season"}
	if got := words(tr.Complete("sea", 3)); !reflect.DeepEqual(got, want) {
		t.Errorf("before Freeze: %v, want %v", got, want)
	}
	tr.Freeze()
	if got := words(tr.Complete("sea", 3)); !reflect.DeepEqual(got, want) {
		t.Errorf("after Freeze: %v, want %v", got, want)
	}
	if got := tr.Complete("xyz", 3); got != nil {
		t.Errorf("missing prefix returned %v", got)
	}
	if got := words(tr.Complete("s", 10)); len(got) != 5 { // k > cached topK falls back to DFS
		t.Errorf("k beyond cache: %v", got)
	}
	if tr.Len() != 6 {
		t.Errorf("Len = %d", tr.Len())
	}
}

// The cached (Freeze) answer must equal the brute-force DFS answer.
func TestFrozenMatchesDFS(t *testing.T) {
	rng := rand.New(rand.NewSource(7))
	tr := New(5)
	for i := 0; i < 3000; i++ {
		tr.Insert(fmt.Sprintf("w%x", rng.Intn(1<<16)), uint32(rng.Intn(100)+1))
	}
	for _, p := range []string{"w", "w1", "wa", "wff", "w12"} {
		slow := collect(nodeFor(tr, p), 5)
		tr.Freeze()
		fast := tr.Complete(p, 5)
		if !reflect.DeepEqual(slow, fast) {
			t.Errorf("prefix %q: dfs %v != cached %v", p, slow, fast)
		}
	}
}

func nodeFor(t *Trie, p string) *node {
	n := t.root
	for _, r := range p {
		if n = n.children[r]; n == nil {
			return &node{}
		}
	}
	return n
}
