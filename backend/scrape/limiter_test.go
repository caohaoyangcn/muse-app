package scrape

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestLimiterSpacesRequests(t *testing.T) {
	limiter := NewLimiter(20*time.Millisecond, 0)
	started := time.Now()

	for i := 0; i < 3; i++ {
		if err := limiter.Wait(context.Background()); err != nil {
			t.Fatalf("wait %d: %v", i, err)
		}
	}

	if elapsed := time.Since(started); elapsed < 35*time.Millisecond {
		t.Fatalf("three requests completed too quickly in %s", elapsed)
	}
}

func TestLimiterHonorsContextCancellation(t *testing.T) {
	limiter := NewLimiter(time.Hour, 0)
	if err := limiter.Wait(context.Background()); err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Millisecond)
	defer cancel()
	if err := limiter.Wait(ctx); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("wait error = %v, want context deadline exceeded", err)
	}
}

func TestLimiterAddsBoundedJitterToBaseInterval(t *testing.T) {
	current := time.Unix(1000, 0)
	var sleeps []time.Duration
	limiter := NewLimiter(100*time.Millisecond, 0.25)
	limiter.now = func() time.Time { return current }
	limiter.randFloat = func() float64 { return 0.5 }
	limiter.sleep = func(_ context.Context, delay time.Duration) error {
		sleeps = append(sleeps, delay)
		return nil
	}

	for i := 0; i < 3; i++ {
		if err := limiter.Wait(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	want := []time.Duration{112500 * time.Microsecond, 225 * time.Millisecond}
	if len(sleeps) != len(want) {
		t.Fatalf("sleeps = %v, want %v", sleeps, want)
	}
	for i := range want {
		if sleeps[i] != want[i] {
			t.Fatalf("sleeps = %v, want %v", sleeps, want)
		}
	}
}

func TestNoLimitDisablesWaiting(t *testing.T) {
	if err := NoLimit.Wait(context.Background()); err != nil {
		t.Fatalf("NoLimit.Wait = %v", err)
	}
}
