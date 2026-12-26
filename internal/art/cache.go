package art

import (
	"errors"
	"sync"
	"time"
)

// ErrNotCached is the answer for a key the cache knows nothing about.
var ErrNotCached = errors.New("not cached")

const (
	cacheMaxEntries = 2048
	cacheMaxBytes   = 64 << 20
	// A miss is short, as a new release may turn up.
	cacheMissTTL = time.Hour
	// A source that limits requests may have it later.
	cacheRestTTL = 5 * time.Minute
)

// Cache is an in-memory TTL cache of art, and of what no source has, bounded to cacheMaxEntries and cacheMaxBytes.
type Cache struct {
	ttl   time.Duration
	mu    sync.Mutex
	items map[string]cacheItem
	bytes int
}

type cacheItem struct {
	art  *Art
	err  error // instead of art
	size int
	exp  time.Time
}

func NewCache(ttl time.Duration) *Cache {
	if ttl <= 0 {
		ttl = 24 * time.Hour
	}
	return &Cache{ttl: ttl, items: map[string]cacheItem{}}
}

// Get returns the art or the error that is stored, or ErrNotCached.
func (c *Cache) Get(key string) (*Art, error) {
	now := time.Now()
	c.mu.Lock()
	defer c.mu.Unlock()
	it, ok := c.items[key]
	if !ok {
		return nil, ErrNotCached
	}
	if now.After(it.exp) {
		c.remove(key)
		return nil, ErrNotCached
	}
	return it.art, it.err
}

func (c *Cache) Set(key string, a *Art) {
	ttl := c.ttl
	if a.Guess {
		ttl = min(ttl, cacheMissTTL)
	}
	// The capacity is what the body holds in memory.
	c.set(key, cacheItem{art: a, size: cap(a.Body)}, ttl)
}

// SetError remembers that no source has it, or for less long that one limits requests. Other errors may be gone at once.
func (c *Cache) SetError(key string, err error) {
	switch {
	case errors.Is(err, ErrNotFound):
		c.set(key, cacheItem{err: ErrNotFound}, min(c.ttl, cacheMissTTL))
	case errors.Is(err, ErrResting):
		c.set(key, cacheItem{err: ErrResting}, min(c.ttl, cacheRestTTL))
	}
}

func (c *Cache) set(key string, it cacheItem, ttl time.Duration) {
	now := time.Now()
	c.mu.Lock()
	defer c.mu.Unlock()
	c.remove(key)
	full := func() bool {
		return len(c.items) >= cacheMaxEntries || c.bytes+it.size > cacheMaxBytes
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
	it.exp = now.Add(ttl)
	c.items[key] = it
	c.bytes += it.size
}

func (c *Cache) remove(key string) {
	if it, ok := c.items[key]; ok {
		c.bytes -= it.size
		delete(c.items, key)
	}
}
