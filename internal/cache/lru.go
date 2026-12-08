// Package cache implements a thread-safe LRU (least recently used) cache.
//
// Classic design, and a classic interview question (LeetCode 146):
//
//	hash map:            key  -> list node       O(1) lookup
//	doubly linked list:  most recent ... least recent
//
// Get moves the node to the front. Put inserts at the front and, when full,
// evicts from the back. Every operation is O(1).
//
// Search engines cache results because query popularity follows a power
// law: a small set of "head" queries makes up a large share of traffic.
package cache

import "sync"

type entry[K comparable, V any] struct {
	key        K
	val        V
	prev, next *entry[K, V]
}

// LRU is a fixed-capacity cache. The zero value is not usable; call New.
type LRU[K comparable, V any] struct {
	mu    sync.Mutex // Get mutates the list, so even reads need the full lock
	cap   int
	items map[K]*entry[K, V]
	head  *entry[K, V] // sentinel: head.next is the most recent
	tail  *entry[K, V] // sentinel: tail.prev is the least recent

	hits, misses, evictions uint64
}

// New creates a cache holding at most capacity items (minimum 1).
func New[K comparable, V any](capacity int) *LRU[K, V] {
	if capacity < 1 {
		capacity = 1
	}
	c := &LRU[K, V]{cap: capacity, items: make(map[K]*entry[K, V], capacity)}
	// Sentinel nodes remove every "is the list empty?" special case.
	c.head, c.tail = &entry[K, V]{}, &entry[K, V]{}
	c.head.next, c.tail.prev = c.tail, c.head
	return c
}

func (c *LRU[K, V]) unlink(e *entry[K, V]) {
	e.prev.next, e.next.prev = e.next, e.prev
}

func (c *LRU[K, V]) pushFront(e *entry[K, V]) {
	e.prev, e.next = c.head, c.head.next
	c.head.next.prev = e
	c.head.next = e
}

// Get returns the value for key and marks it most recently used.
func (c *LRU[K, V]) Get(key K) (V, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	e, ok := c.items[key]
	if !ok {
		c.misses++
		var zero V
		return zero, false
	}
	c.hits++
	c.unlink(e)
	c.pushFront(e)
	return e.val, true
}

// Put inserts or updates key, evicting the least recently used item if full.
func (c *LRU[K, V]) Put(key K, val V) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if e, ok := c.items[key]; ok {
		e.val = val
		c.unlink(e)
		c.pushFront(e)
		return
	}
	if len(c.items) >= c.cap {
		lru := c.tail.prev
		c.unlink(lru)
		delete(c.items, lru.key)
		c.evictions++
	}
	e := &entry[K, V]{key: key, val: val}
	c.items[key] = e
	c.pushFront(e)
}

// Len is the number of cached items.
func (c *LRU[K, V]) Len() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.items)
}

// Stats is a snapshot of cache counters.
type Stats struct {
	Size      int     `json:"size"`
	Capacity  int     `json:"capacity"`
	Hits      uint64  `json:"hits"`
	Misses    uint64  `json:"misses"`
	Evictions uint64  `json:"evictions"`
	HitRate   float64 `json:"hit_rate"`
}

// Stats returns current counters.
func (c *LRU[K, V]) Stats() Stats {
	c.mu.Lock()
	defer c.mu.Unlock()
	s := Stats{Size: len(c.items), Capacity: c.cap, Hits: c.hits, Misses: c.misses, Evictions: c.evictions}
	if total := c.hits + c.misses; total > 0 {
		s.HitRate = float64(c.hits) / float64(total)
	}
	return s
}
