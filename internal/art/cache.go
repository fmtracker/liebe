package art

import (
	"sync"
	"time"
)

const (
	cacheMaxEntries = 2048
	cacheMaxBytes   = 64 << 20
)

// Cache is an in-memory TTL cache bounded to cacheMaxEntries and cacheMaxBytes.
type Cache struct {
	ttl   time.Duration
	mu    sync.Mutex
	items map[string]cacheItem
	bytes int
}

type cacheItem struct {
	art *Art
	exp time.Time
}

func NewCache(ttl time.Duration) *Cache {
	if ttl <= 0 {
		ttl = 24 * time.Hour
	}
	return &Cache{ttl: ttl, items: map[string]cacheItem{}}
}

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
	now := time.Now()
	c.mu.Lock()
	defer c.mu.Unlock()
	c.remove(key)
	// The capacity is what the body holds in memory.
	size := cap(a.Body)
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
	c.items[key] = cacheItem{art: a, exp: now.Add(c.ttl)}
	c.bytes += size
}

func (c *Cache) remove(key string) {
	if it, ok := c.items[key]; ok {
		c.bytes -= cap(it.art.Body)
		delete(c.items, key)
	}
}
