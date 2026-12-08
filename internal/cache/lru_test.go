package cache

import (
	"fmt"
	"sync"
	"testing"
)

func TestEvictsLeastRecentlyUsed(t *testing.T) {
	c := New[string, int](2)
	c.Put("a", 1)
	c.Put("b", 2)
	c.Get("a")    // a is now most recent, b is least recent
	c.Put("c", 3) // evicts b
	if _, ok := c.Get("b"); ok {
		t.Error("b should have been evicted")
	}
	for k, want := range map[string]int{"a": 1, "c": 3} {
		if v, ok := c.Get(k); !ok || v != want {
			t.Errorf("Get(%s) = %d,%v", k, v, ok)
		}
	}
	s := c.Stats()
	if s.Evictions != 1 || s.Size != 2 {
		t.Errorf("stats = %+v", s)
	}
}

func TestUpdateRefreshes(t *testing.T) {
	c := New[string, int](2)
	c.Put("a", 1)
	c.Put("b", 2)
	c.Put("a", 10) // update: a becomes most recent
	c.Put("c", 3)  // evicts b
	if v, _ := c.Get("a"); v != 10 {
		t.Errorf("a = %d, want 10", v)
	}
	if _, ok := c.Get("b"); ok {
		t.Error("b should have been evicted")
	}
}

func TestCapacityOne(t *testing.T) {
	c := New[int, int](0) // clamps to 1
	c.Put(1, 1)
	c.Put(2, 2)
	if c.Len() != 1 {
		t.Errorf("Len = %d", c.Len())
	}
}

// Run with -race: many goroutines hammering the cache must not corrupt it.
func TestConcurrentAccess(t *testing.T) {
	c := New[string, int](100)
	var wg sync.WaitGroup
	for g := 0; g < 16; g++ {
		wg.Add(1)
		go func(g int) {
			defer wg.Done()
			for i := 0; i < 2000; i++ {
				k := fmt.Sprint((g * i) % 300)
				c.Put(k, i)
				c.Get(k)
			}
		}(g)
	}
	wg.Wait()
	if c.Len() > 100 {
		t.Errorf("cache grew past capacity: %d", c.Len())
	}
}

func BenchmarkGetPut(b *testing.B) {
	c := New[int, int](1000)
	for i := 0; i < b.N; i++ {
		c.Put(i%2000, i)
		c.Get(i % 1500)
	}
}
