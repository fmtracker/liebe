package art

import (
	"sync"
	"time"
)

// budget is a token bucket: up to burst requests at once, refilled at
// perSec. It never waits; callers skip the source when it is spent.
type budget struct {
	perSec float64
	burst  float64

	mu     sync.Mutex
	tokens float64
	last   time.Time
}

func newBudget(perSec, burst float64) *budget {
	return &budget{perSec: perSec, burst: burst, tokens: burst}
}

func (b *budget) take() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	now := time.Now()
	if !b.last.IsZero() {
		b.tokens = min(b.burst, b.tokens+now.Sub(b.last).Seconds()*b.perSec)
	}
	b.last = now
	if b.tokens < 1 {
		return false
	}
	b.tokens--
	return true
}
