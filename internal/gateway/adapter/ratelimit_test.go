package adapter

import (
	"sync"
	"testing"
	"time"
)

func TestRateLimiterAllow(t *testing.T) {
	now := time.Now()
	curr := now
	timeMock := func() time.Time {
		return curr
	}

	tests := []struct {
		name       string
		limit      int
		window     time.Duration
		operations []struct {
			key       string
			advanceBy time.Duration
			wantAllow bool
		}
	}{
		{
			name:   "allows up to limit and blocks until window expires",
			limit:  2,
			window: 100 * time.Millisecond,
			operations: []struct {
				key       string
				advanceBy time.Duration
				wantAllow bool
			}{
				{key: "ip-1", advanceBy: 0, wantAllow: true},                      // 1st request (counter = 0)
				{key: "ip-1", advanceBy: 10 * time.Millisecond, wantAllow: true},  // 2nd request (counter = 1)
				{key: "ip-1", advanceBy: 10 * time.Millisecond, wantAllow: false}, // 3rd request (counter = 2 >= limit)
				{key: "ip-2", advanceBy: 0, wantAllow: true},                      // different key allowed
				{key: "ip-1", advanceBy: 100 * time.Millisecond, wantAllow: true}, // window passed, counter reset
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rl := &rateLimiter{
				limit:    tt.limit,
				window:   tt.window,
				counters: make(map[string]windowCounter),
				now:      timeMock,
			}

			for i, op := range tt.operations {
				curr = curr.Add(op.advanceBy)
				got := rl.allow(op.key)
				if got != op.wantAllow {
					t.Fatalf("op %d (key=%s): allow() = %v, want %v", i, op.key, got, op.wantAllow)
				}
			}
		})
	}
}

func TestNewRateLimiter(t *testing.T) {
	rl := newRateLimiter(10, time.Second)
	if rl == nil {
		t.Fatal("newRateLimiter returned nil")
	}
	if rl.limit != 10 || rl.window != time.Second {
		t.Fatalf("unexpected limiter config: %+v", rl)
	}
	if !rl.allow("client-1") {
		t.Fatal("expected allow to return true for first request")
	}
}

func TestRateLimiterSweep(t *testing.T) {
	now := time.Now()
	var (
		mu       sync.Mutex
		callOnce bool
		done     = make(chan struct{})
	)

	rl := &rateLimiter{
		limit:    10,
		window:   time.Millisecond,
		counters: make(map[string]windowCounter),
		now: func() time.Time {
			mu.Lock()
			defer mu.Unlock()
			if !callOnce {
				callOnce = true
				return now
			}
			// Trigger panic on second tick to terminate loop and run deferred ticker.Stop().
			panic("stop-sweep")
		},
	}

	rl.counters["old"] = windowCounter{windowStart: now.Add(-10 * time.Minute)}
	rl.counters["recent"] = windowCounter{windowStart: now}
	rl.counters["future"] = windowCounter{windowStart: now.Add(10 * time.Minute)}

	go func() {
		defer func() {
			_ = recover()
			close(done)
		}()
		rl.sweep()
	}()

	<-done

	if _, ok := rl.counters["old"]; ok {
		t.Fatal("expected old counter to be swept")
	}
	if _, ok := rl.counters["future"]; !ok {
		t.Fatal("expected future counter to be kept")
	}
	if _, ok := rl.counters["recent"]; !ok {
		t.Fatal("expected recent counter to be kept")
	}
}
