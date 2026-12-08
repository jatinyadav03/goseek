// Package spell suggests corrections for misspelled query words.
//
// Two pieces:
//
//  1. Levenshtein edit distance (dynamic programming): the minimum number of
//     single-character inserts, deletes and substitutions to turn a into b.
//  2. A BK-tree, which indexes the dictionary by edit distance so we don't
//     compare the query word against every word in the vocabulary.
//
// BK-tree idea: edit distance is a metric, so it obeys the triangle
// inequality. Each child edge is labelled with its distance d to the parent.
// When searching for words within distance n of query q, and dist(q, node)
// is D, only children with edge label in [D-n, D+n] can possibly match.
// Every other subtree is pruned without being visited.
package spell

// Distance returns the Levenshtein distance between a and b.
//
// dp[i][j] = distance between a[:i] and b[:j]
//
//	dp[i][j] = dp[i-1][j-1]                   if a[i-1] == b[j-1]
//	         = 1 + min(dp[i-1][j],   // delete
//	                   dp[i][j-1],   // insert
//	                   dp[i-1][j-1]) // substitute
//
// We only ever need the previous row, so memory is O(min(len)) not O(m×n).
// Works on runes, so non-ASCII words are measured correctly.
func Distance(a, b string) int {
	ra, rb := []rune(a), []rune(b)
	if len(ra) < len(rb) {
		ra, rb = rb, ra // keep the row as short as possible
	}
	prev := make([]int, len(rb)+1)
	cur := make([]int, len(rb)+1)
	for j := range prev {
		prev[j] = j
	}
	for i := 1; i <= len(ra); i++ {
		cur[0] = i
		for j := 1; j <= len(rb); j++ {
			if ra[i-1] == rb[j-1] {
				cur[j] = prev[j-1]
			} else {
				cur[j] = 1 + min(prev[j], cur[j-1], prev[j-1])
			}
		}
		prev, cur = cur, prev
	}
	return prev[len(rb)]
}

// TranspositionDistance is Levenshtein plus "swap two adjacent letters" as a
// single edit (Optimal String Alignment / restricted Damerau-Levenshtein).
// "channle" -> "channel" is 1 here but 2 in plain Levenshtein, and swapped
// letters are one of the most common typing mistakes.
//
// Why not use it inside the BK-tree too? OSA distance breaks the triangle
// inequality, and BK-tree pruning is only correct for a true metric. So the
// tree finds candidates with Levenshtein, and we RANK them with this.
func TranspositionDistance(a, b string) int {
	ra, rb := []rune(a), []rune(b)
	// Needs two previous rows to look back for a swap.
	prev2 := make([]int, len(rb)+1)
	prev := make([]int, len(rb)+1)
	cur := make([]int, len(rb)+1)
	for j := range prev {
		prev[j] = j
	}
	for i := 1; i <= len(ra); i++ {
		cur[0] = i
		for j := 1; j <= len(rb); j++ {
			cost := 1
			if ra[i-1] == rb[j-1] {
				cost = 0
			}
			cur[j] = min(prev[j]+1, cur[j-1]+1, prev[j-1]+cost)
			if i > 1 && j > 1 && ra[i-1] == rb[j-2] && ra[i-2] == rb[j-1] {
				cur[j] = min(cur[j], prev2[j-2]+1)
			}
		}
		prev2, prev, cur = prev, cur, prev2
	}
	return prev[len(rb)]
}

type bkNode struct {
	word     string
	freq     uint32
	children map[int]*bkNode // edge label = distance to this node's word
}

// BKTree is safe for concurrent reads once built.
type BKTree struct {
	root *bkNode
	size int
}

// Add inserts word with corpus frequency freq.
func (t *BKTree) Add(word string, freq uint32) {
	if t.root == nil {
		t.root = &bkNode{word: word, freq: freq}
		t.size++
		return
	}
	n := t.root
	for {
		d := Distance(word, n.word)
		if d == 0 {
			n.freq += freq
			return
		}
		child, ok := n.children[d]
		if !ok {
			if n.children == nil {
				n.children = map[int]*bkNode{}
			}
			n.children[d] = &bkNode{word: word, freq: freq}
			t.size++
			return
		}
		n = child
	}
}

// Len is the number of distinct words.
func (t *BKTree) Len() int { return t.size }

// Match is a dictionary word near the query.
type Match struct {
	Word     string
	Distance int
	Freq     uint32
}

// Search returns all words within maxDist of q. It also reports how many
// nodes it visited, to show how much the tree prunes.
func (t *BKTree) Search(q string, maxDist int) (matches []Match, visited int) {
	if t.root == nil {
		return nil, 0
	}
	stack := []*bkNode{t.root} // iterative DFS: no recursion depth limits
	for len(stack) > 0 {
		n := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		visited++
		d := Distance(q, n.word)
		if d <= maxDist {
			matches = append(matches, Match{n.word, d, n.freq})
		}
		for label, c := range n.children {
			if label >= d-maxDist && label <= d+maxDist {
				stack = append(stack, c)
			}
		}
	}
	return matches, visited
}

// Correct returns the best correction for word, or "" if word is fine or
// nothing is close. Ranking: smallest transposition-aware edit distance,
// then most frequent, then alphabetical (for deterministic output).
// Short words get a tighter budget: "cat" -> "dog" is 3 edits but clearly
// not a typo.
func (t *BKTree) Correct(word string) string {
	maxDist := 2
	if n := len([]rune(word)); n <= 4 {
		maxDist = 1
	}
	matches, _ := t.Search(word, maxDist)
	best := Match{Distance: maxDist + 1}
	for _, m := range matches {
		if m.Distance == 0 {
			return "" // the word is in the dictionary
		}
		m.Distance = TranspositionDistance(word, m.Word)
		if m.Distance < best.Distance ||
			(m.Distance == best.Distance && m.Freq > best.Freq) ||
			(m.Distance == best.Distance && m.Freq == best.Freq && m.Word < best.Word) {
			best = m
		}
	}
	return best.Word
}
