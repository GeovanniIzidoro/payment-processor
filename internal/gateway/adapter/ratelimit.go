package adapter

import (
	"sync"
	"time"
)

// rateLimiter is a fix window counter per client key. A fixed
// window is simple and predictable, witch is what an edge needs. The
// tradeoff against sliding windows is discussed in the course.
type rateLimiter struct {
	mu       sync.Mutex
	limit    int
	window   time.Duration
	counters map[string]windowCounter
	now      func() time.Time
}

type windowCounter struct {
	windowStart time.Time
	counter     int
}

func newRateLimiter(limit int, window time.Duration) *rateLimiter {
	rl := &rateLimiter{
		limit:    limit,
		window:   window,
		counters: make(map[string]windowCounter),
		now:      time.Now,
	}

	go rl.sweep()
	return rl
}

func (rl *rateLimiter) allow(key string) bool {
	rl.mu.Lock()
	defer rl.mu.Unlock()

	now := rl.now()
	c, ok := rl.counters[key]
	if !ok || now.Sub(c.windowStart) > rl.window {
		rl.counters[key] = windowCounter{windowStart: now, counter: 1}
		return true
	}
	if c.counter >= rl.limit {
		return false
	}
	c.counter++
	rl.counters[key] = c

	return true
}

func (rl *rateLimiter) sweep() {
	ticker := time.NewTicker(rl.window)
	defer ticker.Stop()

	for range ticker.C {
		rl.mu.Lock()
		cutoff := rl.now().Add(-5 * time.Minute)
		for k, v := range rl.counters {
			if v.windowStart.Before(cutoff) {
				delete(rl.counters, k)
			}
		}
		rl.mu.Unlock()
	}
}
