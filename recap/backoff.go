package recap

import (
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"time"
)

// Backoff spaces out the retries of a recap job step (one tenant's computation). It is for
// jobs, not HTTP calls: S2S calls already retry inside shared-service-client. Every retry
// waits longer (exponential, with jitter, under a cap) and gives up after Attempts, so a
// broken dependency never turns into a tight loop.
type Backoff struct {
	Base     time.Duration
	Max      time.Duration
	Attempts int
	Jitter   float64 // 0..1, the share of each delay that is randomised
}

// DefaultBackoff waits about 2s, 4s, 8s, 16s between 5 attempts, never more than 2 minutes.
func DefaultBackoff() Backoff {
	return Backoff{Base: 2 * time.Second, Max: 2 * time.Minute, Attempts: 5, Jitter: 0.2}
}

// ErrGaveUp wraps the last error once every attempt has failed.
var ErrGaveUp = errors.New("recap: gave up after retries")

type permanent struct{ err error }

func (p permanent) Error() string { return p.err.Error() }
func (p permanent) Unwrap() error { return p.err }

// Permanent marks an error that a retry cannot fix (bad input, our own 4xx); Retry stops at once.
func Permanent(err error) error {
	if err == nil {
		return nil
	}
	return permanent{err: err}
}

// Delay is the wait before retry number attempt (1 for the first retry).
func (b Backoff) Delay(attempt int) time.Duration {
	if attempt < 1 {
		attempt = 1
	}
	d := b.Base
	for i := 1; i < attempt && d < b.Max; i++ {
		d *= 2
	}
	if d > b.Max {
		d = b.Max
	}
	if b.Jitter > 0 {
		spread := float64(d) * b.Jitter
		d = time.Duration(float64(d) - spread + rand.Float64()*2*spread)
	}
	if d < 0 {
		d = 0
	}
	return d
}

// Retry runs fn until it succeeds, returns a Permanent error, the context ends, or the
// attempts run out. The returned error says which, so the caller can store it as the
// recap's last_error and alert.
func (b Backoff) Retry(ctx context.Context, fn func(ctx context.Context) error) error {
	attempts := b.Attempts
	if attempts < 1 {
		attempts = 1
	}
	var last error
	for i := 1; i <= attempts; i++ {
		if err := ctx.Err(); err != nil {
			return fmt.Errorf("recap: stopped: %w", err)
		}
		last = fn(ctx)
		if last == nil {
			return nil
		}
		var p permanent
		if errors.As(last, &p) {
			return p.err
		}
		if i == attempts {
			break
		}
		t := time.NewTimer(b.Delay(i))
		select {
		case <-ctx.Done():
			t.Stop()
			return fmt.Errorf("recap: stopped: %w", ctx.Err())
		case <-t.C:
		}
	}
	return fmt.Errorf("%w (%d attempts): %w", ErrGaveUp, attempts, last)
}
