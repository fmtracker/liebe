package art

import (
	"log"
	"sync"
	"time"
)

const (
	imagesTTL = 24 * time.Hour
	imagesMax = 10_000
)

// images remembers for a day what searches found, also when that was nothing.
type images struct {
	mu    sync.Mutex
	items map[string]imagesItem
}

type imagesItem struct {
	images []spotifyImage
	exp    time.Time
}

func (m *images) get(key string) ([]spotifyImage, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	it, ok := m.items[key]
	return it.images, ok && time.Now().Before(it.exp)
}

func (m *images) set(key string, found []spotifyImage) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.items == nil {
		m.items = map[string]imagesItem{}
	}
	if len(m.items) >= imagesMax {
		// Map order is random, so this drops an arbitrary one.
		for k := range m.items {
			delete(m.items, k)
			break
		}
	}
	m.items[key] = imagesItem{images: found, exp: time.Now().Add(imagesTTL)}
}

// searchCount logs how many searches each hour had, to set the budget by. An hour is logged when
// the first search after it comes.
type searchCount struct {
	mu         sync.Mutex
	hour       time.Time
	sent, held int
}

func (c *searchCount) add(now time.Time, allowed bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if hour := now.Truncate(time.Hour); !hour.Equal(c.hour) {
		if c.sent+c.held > 0 {
			log.Printf("spotify: %d searches in the hour from %s, %d more held back by our limit", c.sent, c.hour.UTC().Format("15:04"), c.held)
		}
		c.hour, c.sent, c.held = hour, 0, 0
	}
	if allowed {
		c.sent++
	} else {
		c.held++
	}
}
