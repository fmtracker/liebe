package art

import (
	"sync"
	"time"
)

const cacheMaxEntries = 2048

// Cache is an in-memory TTL cache bounded to cacheMaxEntries.
type Cache struct {
	ttl   time.Duration
	mu    sync.Mutex
	items map[string]cacheItem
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
		delete(c.items, key)
		return nil, false
	}
	return it.art, true
}

func (c *Cache) Set(key string, a *Art) {
	now := time.Now()
	c.mu.Lock()
	defer c.mu.Unlock()
	if _, ok := c.items[key]; !ok && len(c.items) >= cacheMaxEntries {
		for k, it := range c.items {
			if now.After(it.exp) {
				delete(c.items, k)
			}
		}
		// Still full: evict arbitrary entries (map order is random).
		for k := range c.items {
			if len(c.items) < cacheMaxEntries {
				break
			}
			delete(c.items, k)
		}
	}
	c.items[key] = cacheItem{art: a, exp: now.Add(c.ttl)}
}
