package art

import (
	"sync"
	"time"
)

const (
	cacheMaxEntries = 2048
	cacheMaxBytes   = 64 << 20
	// A miss is short, as a new release may turn up.
	cacheMissTTL = time.Hour
)

// Cache is an in-memory TTL cache of art, and of what no source has, bounded to cacheMaxEntries and cacheMaxBytes.
type Cache struct {
	ttl   time.Duration
	mu    sync.Mutex
	items map[string]cacheItem
	bytes int
}

type cacheItem struct {
	art  *Art // nil for a miss
	size int
	exp  time.Time
}

func NewCache(ttl time.Duration) *Cache {
	if ttl <= 0 {
		ttl = 24 * time.Hour
	}
	return &Cache{ttl: ttl, items: map[string]cacheItem{}}
}

// Get returns nil art for a known miss.
func (c *Cache) Get(key string) (*Art, bool) {
	now := time.Now()
	c.mu.Lock()
	defer c.mu.Unlock()
	it, ok := c.items[key]
	if !ok {
		return nil, false
	}
	if now.After(it.exp) {
		c.remove(key)
		return nil, false
	}
	return it.art, true
}

func (c *Cache) Set(key string, a *Art) {
	// The capacity is what the body holds in memory.
	c.set(key, a, cap(a.Body), c.ttl)
}

// SetMiss remembers that every source was asked and none has it.
func (c *Cache) SetMiss(key string) {
	c.set(key, nil, 0, min(c.ttl, cacheMissTTL))
}

func (c *Cache) set(key string, a *Art, size int, ttl time.Duration) {
	now := time.Now()
	c.mu.Lock()
	defer c.mu.Unlock()
	c.remove(key)
	full := func() bool {
		return len(c.items) >= cacheMaxEntries || c.bytes+size > cacheMaxBytes
	}
	if full() {
		for k, it := range c.items {
			if now.After(it.exp) {
				c.remove(k)
			}
		}
		// Still full: evict arbitrary entries (map order is random).
		for k := range c.items {
			if !full() {
				break
			}
			c.remove(k)
		}
	}
	c.items[key] = cacheItem{art: a, size: size, exp: now.Add(ttl)}
	c.bytes += size
}

func (c *Cache) remove(key string) {
	if it, ok := c.items[key]; ok {
		c.bytes -= it.size
		delete(c.items, key)
	}
}
