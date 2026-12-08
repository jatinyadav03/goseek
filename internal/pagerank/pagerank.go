// Package pagerank computes PageRank over a link graph.
//
// Intuition: a "random surfer" clicks a random link on the current page with
// probability d (the damping factor, 0.85), or jumps to a random page with
// probability 1-d. A page's PageRank is the fraction of time the surfer
// spends on it in the long run. Pages linked from many important pages
// score high.
//
// We compute it by power iteration:
//
//	PR(p) = (1-d)/N + d * ( Σ PR(q)/outdeg(q) for q linking to p
//	                        + Σ PR(dangling)/N )
//
// Dangling pages (no outgoing links) would leak probability mass, so their
// rank is spread evenly over all pages. The scores always sum to 1.
package pagerank

import "math"

// Options for Compute.
type Options struct {
	Damping   float64 // default 0.85
	Tolerance float64 // stop when the L1 change between iterations is below this
	MaxIter   int
}

// Result holds the scores and how many iterations it took to converge.
type Result struct {
	Scores     []float64
	Iterations int
	Delta      float64 // final L1 change
}

// Compute runs PageRank. links[i] lists the nodes that node i links to.
// Duplicate edges and self-links are ignored.
// Time: O(iterations × (N + E)). Memory: O(N + E).
func Compute(links [][]int, opt Options) Result {
	n := len(links)
	if n == 0 {
		return Result{}
	}
	if opt.Damping <= 0 || opt.Damping >= 1 {
		opt.Damping = 0.85
	}
	if opt.Tolerance <= 0 {
		opt.Tolerance = 1e-9
	}
	if opt.MaxIter <= 0 {
		opt.MaxIter = 100
	}

	// Clean the graph once: drop self-loops, duplicates, out-of-range targets.
	out := make([][]int, n)
	for i, ts := range links {
		seen := map[int]bool{}
		for _, t := range ts {
			if t != i && t >= 0 && t < n && !seen[t] {
				seen[t] = true
				out[i] = append(out[i], t)
			}
		}
	}

	d := opt.Damping
	pr := make([]float64, n)
	next := make([]float64, n)
	for i := range pr {
		pr[i] = 1 / float64(n)
	}

	res := Result{}
	for it := 1; it <= opt.MaxIter; it++ {
		dangling := 0.0
		for i := range next {
			next[i] = 0
		}
		for i, ts := range out {
			if len(ts) == 0 {
				dangling += pr[i]
				continue
			}
			share := pr[i] / float64(len(ts))
			for _, t := range ts {
				next[t] += share
			}
		}
		base := (1-d)/float64(n) + d*dangling/float64(n)
		delta := 0.0
		for i := range next {
			next[i] = base + d*next[i]
			delta += math.Abs(next[i] - pr[i])
		}
		pr, next = next, pr
		res.Iterations, res.Delta = it, delta
		if delta < opt.Tolerance {
			break
		}
	}
	res.Scores = pr
	return res
}
