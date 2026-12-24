package scrape

import (
	"context"
	"math/rand/v2"
	"sync"
	"time"
)

// Limiter gates outbound requests. Wait blocks until the next request slot is
// due or the context is cancelled.
type Limiter interface {
	Wait(context.Context) error
}

type noLimit struct{}

func (noLimit) Wait(context.Context) error { return nil }

// NoLimit disables throttling. Tests inject it instead of relying on a zero
// duration that production code might accidentally inherit.
var NoLimit Limiter = noLimit{}

type intervalLimiter struct {
	interval time.Duration
	jitter   float64

	mu        sync.Mutex
	next      time.Time
	now       func() time.Time
	sleep     func(context.Context, time.Duration) error
	randFloat func() float64
}

// NewLimiter creates a serialized interval limiter. The base interval is a
// minimum; jitter adds a random fraction in [0, jitter] to each pause.
// A non-positive interval disables waiting.
func NewLimiter(interval time.Duration, jitter float64) *intervalLimiter {
	if jitter < 0 {
		jitter = 0
	}
	if jitter > 1 {
		jitter = 1
	}
	return &intervalLimiter{
		interval:  interval,
		jitter:    jitter,
		now:       time.Now,
		sleep:     sleepContext,
		randFloat: rand.Float64,
	}
}

func (l *intervalLimiter) Wait(ctx context.Context) error {
	if l == nil || l.interval <= 0 {
		return nil
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return err
	}

	l.mu.Lock()
	now := l.now()
	scheduled := now
	if l.next.After(scheduled) {
		scheduled = l.next
	}
	pause := l.interval
	if l.jitter > 0 && l.randFloat != nil {
		pause += time.Duration(l.randFloat() * l.jitter * float64(l.interval))
	}
	l.next = scheduled.Add(pause)
	l.mu.Unlock()

	if delay := scheduled.Sub(now); delay > 0 {
		sleep := l.sleep
		if sleep == nil {
			sleep = sleepContext
		}
		return sleep(ctx, delay)
	}
	return nil
}

func sleepContext(ctx context.Context, delay time.Duration) error {
	if delay <= 0 {
		return nil
	}
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}
