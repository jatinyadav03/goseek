// Package trie implements prefix autocomplete with a trie (prefix tree).
//
// Each edge is one character; a word is a path from the root. All words
// sharing a prefix share the same path, so finding every completion of
// "pro" means walking 3 nodes and then exploring only that subtree.
//
//	Insert:    O(L)                 L = word length
//	Complete:  O(P + S log K)       P = prefix length, S = subtree size, K = results
//
// Optimisation used by real autocomplete systems: each node caches the top-K
// completions of its subtree, making lookups O(P). We precompute that cache
// in Freeze(), trading memory for latency, which is exactly the trade-off to
// discuss in a system design interview.
package trie

import (
	"container/heap"
	"sort"
)

// Suggestion is a completed word and its weight (e.g. corpus frequency).
type Suggestion struct {
	Word   string `json:"word"`
	Weight uint32 `json:"weight"`
}

type node struct {
	children map[rune]*node
	weight   uint32 // > 0 if a word ends here
	word     string
	top      []Suggestion // cached best completions (filled by Freeze)
}

// Trie is safe for concurrent reads after Freeze; writes are not synchronised.
type Trie struct {
	root   *node
	topK   int
	frozen bool
	size   int
}

// New creates a trie that caches up to topK completions per node.
func New(topK int) *Trie {
	if topK <= 0 {
		topK = 10
	}
	return &Trie{root: &node{}, topK: topK}
}

// Insert adds word with weight; inserting again adds to the weight.
func (t *Trie) Insert(word string, weight uint32) {
	n := t.root
	for _, r := range word {
		if n.children == nil {
			n.children = map[rune]*node{}
		}
		c, ok := n.children[r]
		if !ok {
			c = &node{}
			n.children[r] = c
		}
		n = c
	}
	if n.weight == 0 {
		t.size++
	}
	n.weight += weight
	n.word = word
	t.frozen = false
}

// Len is the number of distinct words.
func (t *Trie) Len() int { return t.size }

// Freeze precomputes every node's top-K list bottom-up (post-order DFS):
// a node's best completions are the best of its own word plus its
// children's lists. Total cost O(N × K log K).
func (t *Trie) Freeze() {
	var build func(n *node) []Suggestion
	build = func(n *node) []Suggestion {
		var cand []Suggestion
		if n.weight > 0 {
			cand = append(cand, Suggestion{n.word, n.weight})
		}
		for _, c := range n.children {
			cand = append(cand, build(c)...)
		}
		sortSuggestions(cand)
		if len(cand) > t.topK {
			cand = cand[:t.topK]
		}
		n.top = cand
		return cand
	}
	build(t.root)
	t.frozen = true
}

// Complete returns up to k completions of prefix, best first.
func (t *Trie) Complete(prefix string, k int) []Suggestion {
	n := t.root
	for _, r := range prefix {
		n = n.children[r] // indexing a nil map is safe and returns nil
		if n == nil {
			return nil
		}
	}
	if t.frozen && k <= t.topK {
		return append([]Suggestion(nil), n.top[:min(k, len(n.top))]...)
	}
	return collect(n, k)
}

// collect walks the subtree keeping the best k with a min-heap. Used before
// Freeze or when k exceeds the cached size.
func collect(n *node, k int) []Suggestion {
	h := &sugHeap{}
	var dfs func(*node)
	dfs = func(n *node) {
		if n.weight > 0 {
			s := Suggestion{n.word, n.weight}
			if h.Len() < k {
				heap.Push(h, s)
			} else if less(s, (*h)[0]) {
				(*h)[0] = s
				heap.Fix(h, 0)
			}
		}
		for _, c := range n.children {
			dfs(c)
		}
	}
	dfs(n)
	out := []Suggestion(*h)
	sortSuggestions(out)
	return out
}

// less is "a ranks before b": higher weight first, then alphabetical.
func less(a, b Suggestion) bool {
	if a.Weight != b.Weight {
		return a.Weight > b.Weight
	}
	return a.Word < b.Word
}

func sortSuggestions(s []Suggestion) {
	sort.Slice(s, func(i, j int) bool { return less(s[i], s[j]) })
}

type sugHeap []Suggestion

func (h sugHeap) Len() int           { return len(h) }
func (h sugHeap) Less(i, j int) bool { return less(h[j], h[i]) } // worst at root
func (h sugHeap) Swap(i, j int)      { h[i], h[j] = h[j], h[i] }
func (h *sugHeap) Push(x any)        { *h = append(*h, x.(Suggestion)) }
func (h *sugHeap) Pop() any {
	old := *h
	x := old[len(old)-1]
	*h = old[:len(old)-1]
	return x
}
