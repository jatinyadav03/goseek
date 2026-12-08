package bloom

import (
	"fmt"
	"testing"
)

func TestNoFalseNegatives(t *testing.T) {
	f := New(10_000, 0.01)
	for i := 0; i < 10_000; i++ {
		f.Add(fmt.Sprintf("https://example.com/page/%d", i))
	}
	for i := 0; i < 10_000; i++ {
		if !f.Test(fmt.Sprintf("https://example.com/page/%d", i)) {
			t.Fatalf("false negative for item %d", i)
		}
	}
}

func TestFalsePositiveRate(t *testing.T) {
	const n, p = 50_000, 0.01
	f := New(n, p)
	for i := 0; i < n; i++ {
		f.Add(fmt.Sprintf("in-%d", i))
	}
	fp := 0
	const trials = 100_000
	for i := 0; i < trials; i++ {
		if f.Test(fmt.Sprintf("out-%d", i)) {
			fp++
		}
	}
	rate := float64(fp) / trials
	t.Logf("m=%d bytes k=%d observed FP rate=%.4f (target %.2f)", f.SizeBytes(), f.K(), rate, p)
	if rate > 2*p {
		t.Errorf("false-positive rate %.4f is more than 2x the target %.2f", rate, p)
	}
}

func TestTestAndAdd(t *testing.T) {
	f := New(100, 0.01)
	if f.TestAndAdd("a") {
		t.Error("first insert reported as seen")
	}
	if !f.TestAndAdd("a") {
		t.Error("second insert not reported as seen")
	}
}
