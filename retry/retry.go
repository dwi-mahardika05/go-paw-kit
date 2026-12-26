// Package retry repeats a call with exponential backoff and jitter. Only retry calls that are
// safe to repeat.
package retry

import (
	"context"
	"math/rand/v2"
	"time"
)

type Config struct {
	Attempts  int              // total tries (default 3)
	Base      time.Duration    // first wait (default 100ms)
	Max       time.Duration    // longest wait (default 5s)
	Retryable func(error) bool // nil: retry every error
}

// Do runs fn until it succeeds, the attempts run out or ctx ends. It returns fn's last error.
func Do(ctx context.Context, c Config, fn func(context.Context) error) error {
	if c.Attempts <= 0 {
		c.Attempts = 3
	}
	if c.Base <= 0 {
		c.Base = 100 * time.Millisecond
	}
	if c.Max <= 0 {
		c.Max = 5 * time.Second
	}
	wait := c.Base
	for i := 1; ; i++ {
		err := fn(ctx)
		if err == nil || i >= c.Attempts || (c.Retryable != nil && !c.Retryable(err)) {
			return err
		}
		d := min(wait, c.Max)
		select {
		case <-ctx.Done():
			return err
		case <-time.After(d/2 + rand.N(d/2+1)):
		}
		wait = min(wait*2, c.Max)
	}
}
