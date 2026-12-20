package art

import (
	"strings"
	"sync"
	"time"
)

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
	if len(c.items) > 2048 {
		for k, it := range c.items {
			if now.After(it.exp) {
				delete(c.items, k)
			}
		}
	}
	c.items[key] = cacheItem{art: a, exp: now.Add(c.ttl)}
	c.mu.Unlock()
}

func CacheKey(provider string, q Query) string {
	provider = strings.ToLower(strings.TrimSpace(provider))
	if provider == "all" {
		provider = ""
	}
	return provider + "\x00" + string(q.Kind) + "\x00" + strings.ToLower(strings.TrimSpace(q.Artist)) + "\x00" + strings.ToLower(strings.TrimSpace(q.Album)) + "\x00" + string(q.Size)
}
