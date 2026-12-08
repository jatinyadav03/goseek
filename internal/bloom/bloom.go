// Package bloom implements a Bloom filter: a compact probabilistic set.
//
//   - "definitely not seen"  -> always correct (no false negatives)
//   - "probably seen"        -> wrong with a small, tunable probability p
//
// The crawler uses it to remember visited URLs. 1 million URLs at p = 1%
// needs ~1.2 MB, versus ~100 MB for a map[string]bool of real URLs.
// The cost of a false positive is only that we skip one page.
package bloom

import (
	"hash/fnv"
	"math"
)

// Filter is a Bloom filter. It is NOT safe for concurrent use; the crawler
// only touches it from its single coordinator goroutine.
type Filter struct {
	bits []uint64
	m    uint64 // number of bits
	k    uint64 // number of hash functions
}

// New sizes the filter for n expected items at false-positive rate p using
// the standard formulas:
//
//	m = -n * ln(p) / (ln 2)^2      (bits)
//	k = (m / n) * ln 2             (hash functions)
func New(n int, p float64) *Filter {
	if n < 1 {
		n = 1
	}
	if p <= 0 || p >= 1 {
		p = 0.01
	}
	m := uint64(math.Ceil(-float64(n) * math.Log(p) / (math.Ln2 * math.Ln2)))
	k := uint64(math.Max(1, math.Round(float64(m)/float64(n)*math.Ln2)))
	return &Filter{bits: make([]uint64, (m+63)/64), m: m, k: k}
}

// hashes derives two 64-bit hashes from one FNV-1a pass. All k positions
// are then computed as h1 + i*h2 (Kirsch–Mitzenmacher double hashing),
// which is as good as k independent hash functions in practice.
func hashes(s string) (uint64, uint64) {
	h := fnv.New64a()
	h.Write([]byte(s))
	h1 := h.Sum64()
	h2 := h1>>33 | h1<<31 // rotate to get a second, different value
	h2 ^= 0x9e3779b97f4a7c15
	return h1, h2 | 1 // odd step so we cycle through all positions
}

// Add inserts s.
func (f *Filter) Add(s string) {
	h1, h2 := hashes(s)
	for i := uint64(0); i < f.k; i++ {
		pos := (h1 + i*h2) % f.m
		f.bits[pos/64] |= 1 << (pos % 64)
	}
}

// Test reports whether s may have been added.
func (f *Filter) Test(s string) bool {
	h1, h2 := hashes(s)
	for i := uint64(0); i < f.k; i++ {
		pos := (h1 + i*h2) % f.m
		if f.bits[pos/64]&(1<<(pos%64)) == 0 {
			return false
		}
	}
	return true
}

// TestAndAdd adds s and reports whether it was (probably) present before.
func (f *Filter) TestAndAdd(s string) bool {
	seen := f.Test(s)
	if !seen {
		f.Add(s)
	}
	return seen
}

// SizeBytes is the memory used by the bit array.
func (f *Filter) SizeBytes() int { return len(f.bits) * 8 }

// K is the number of hash functions in use.
func (f *Filter) K() int { return int(f.k) }
