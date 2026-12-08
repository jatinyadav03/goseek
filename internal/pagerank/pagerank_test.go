package pagerank

import (
	"math"
	"testing"
)

func sum(xs []float64) (s float64) {
	for _, x := range xs {
		s += x
	}
	return
}

func TestSumsToOneWithDanglingNodes(t *testing.T) {
	// 3 is dangling (no out-links), 0 has a self-loop and a duplicate edge.
	g := [][]int{{0, 1, 1, 2}, {2}, {0, 3}, {}}
	r := Compute(g, Options{})
	if math.Abs(sum(r.Scores)-1) > 1e-9 {
		t.Errorf("scores sum to %v, want 1", sum(r.Scores))
	}
	if r.Delta >= 1e-9 {
		t.Errorf("did not converge: delta %v after %d iterations", r.Delta, r.Iterations)
	}
}

func TestSymmetricCycleIsUniform(t *testing.T) {
	r := Compute([][]int{{1}, {2}, {3}, {0}}, Options{})
	for i, s := range r.Scores {
		if math.Abs(s-0.25) > 1e-9 {
			t.Errorf("node %d = %v, want 0.25", i, s)
		}
	}
}

func TestHubGetsHighestRank(t *testing.T) {
	// Everyone links to node 0; node 0 links to node 1.
	g := [][]int{{1}, {0}, {0}, {0}, {0}}
	r := Compute(g, Options{})
	for i := 1; i < len(g); i++ {
		if r.Scores[0] <= r.Scores[i] {
			t.Errorf("hub score %v not above node %d (%v)", r.Scores[0], i, r.Scores[i])
		}
	}
	// Node 1 is linked only by the hub, but the hub is important,
	// so node 1 must outrank the nodes nobody links to.
	if r.Scores[1] <= r.Scores[2] {
		t.Errorf("node linked by hub (%v) should beat unlinked node (%v)", r.Scores[1], r.Scores[2])
	}
}

func TestEmpty(t *testing.T) {
	if r := Compute(nil, Options{}); len(r.Scores) != 0 {
		t.Error("expected no scores")
	}
}
