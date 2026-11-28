package imagediff

import (
	"sync"
)

type cacheKey struct {
	hashA       string
	hashB       string
	sensitivity int
}

// Cache stores Analyses keyed by content hashes and sensitivity.
type Cache struct {
	mu    sync.RWMutex
	items map[cacheKey]Analysis
	order []cacheKey
	limit int
}

// NewCache returns an LRU-ish cache (evicts oldest insert when over limit).
func NewCache(limit int) *Cache {
	if limit <= 0 {
		limit = 64
	}
	return &Cache{
		items: make(map[cacheKey]Analysis),
		limit: limit,
	}
}

// Get returns a cached analysis when present.
func (c *Cache) Get(hashA, hashB string, sensitivity int) (Analysis, bool) {
	if c == nil {
		return Analysis{}, false
	}
	c.mu.RLock()
	defer c.mu.RUnlock()
	a, ok := c.items[cacheKey{hashA, hashB, sensitivity}]
	return a, ok
}

// Put stores an analysis.
func (c *Cache) Put(hashA, hashB string, sensitivity int, a Analysis) {
	if c == nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	k := cacheKey{hashA, hashB, sensitivity}
	if _, ok := c.items[k]; !ok {
		c.order = append(c.order, k)
	}
	c.items[k] = a
	for len(c.order) > c.limit {
		old := c.order[0]
		c.order = c.order[1:]
		delete(c.items, old)
	}
}
