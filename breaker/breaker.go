// Package breaker is a small circuit breaker for calls to things that can fail or hang
// (other services, caches, third-party APIs). After repeated failures it "opens" and rejects
// calls immediately, so a struggling dependency is not hammered and callers fail fast.
//
//	closed    -> normal; FailureThreshold consecutive failures open it
//	open      -> every call returns ErrOpen until OpenTimeout has passed
//	half-open -> HalfOpenMax probe calls are let through; SuccessThreshold successes close it,
//	             any failure opens it again
package breaker

import (
	"errors"
	"sync"
	"time"
)

var ErrOpen = errors.New("circuit breaker is open")

type State int

const (
	Closed State = iota
	Open
	HalfOpen
)

func (s State) String() string {
	switch s {
	case Closed:
		return "closed"
	case Open:
		return "open"
	default:
		return "half-open"
	}
}

type Config struct {
	Name             string
	FailureThreshold int           // consecutive failures that open the breaker (default 5)
	SuccessThreshold int           // successful probes that close it again (default 2)
	OpenTimeout      time.Duration // time spent open before probing (default 30s)
	HalfOpenMax      int           // concurrent probes while half-open (default 1)
	// IsFailure decides whether an error counts against the dependency. Business errors such
	// as "not found" should return false. Nil means every non-nil error is a failure.
	IsFailure func(error) bool
	// OnStateChange is called under the breaker's lock, so keep it fast (log, metric).
	OnStateChange func(name string, from, to State)
}

type Breaker struct {
	cfg       Config
	mu        sync.Mutex
	state     State
	gen       uint64
	failures  int
	successes int
	inflight  int
	openedAt  time.Time
}

func New(cfg Config) *Breaker {
	if cfg.FailureThreshold <= 0 {
		cfg.FailureThreshold = 5
	}
	if cfg.SuccessThreshold <= 0 {
		cfg.SuccessThreshold = 2
	}
	if cfg.OpenTimeout <= 0 {
		cfg.OpenTimeout = 30 * time.Second
	}
	if cfg.HalfOpenMax <= 0 {
		cfg.HalfOpenMax = 1
	}
	return &Breaker{cfg: cfg}
}

// State returns the current state (an expired open state is reported as half-open).
func (b *Breaker) State() State {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.state == Open && time.Since(b.openedAt) >= b.cfg.OpenTimeout {
		return HalfOpen
	}
	return b.state
}

// Execute runs fn unless the breaker is open. The error from fn is returned unchanged.
func (b *Breaker) Execute(fn func() error) error {
	gen, err := b.before()
	if err != nil {
		return err
	}
	ok := false // stays false if fn panics
	defer func() { b.after(gen, ok) }()
	err = fn()
	ok = err == nil || (b.cfg.IsFailure != nil && !b.cfg.IsFailure(err))
	return err
}

func (b *Breaker) before() (uint64, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.state == Open {
		if time.Since(b.openedAt) < b.cfg.OpenTimeout {
			return 0, ErrOpen
		}
		b.setState(HalfOpen)
	}
	if b.state == HalfOpen {
		if b.inflight >= b.cfg.HalfOpenMax {
			return 0, ErrOpen
		}
		b.inflight++
	}
	return b.gen, nil
}

func (b *Breaker) after(gen uint64, ok bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if gen != b.gen {
		return // the state changed while this call was running; its result is stale
	}
	switch b.state {
	case Closed:
		if ok {
			b.failures = 0
			return
		}
		b.failures++
		if b.failures >= b.cfg.FailureThreshold {
			b.setState(Open)
		}
	case HalfOpen:
		b.inflight--
		if !ok {
			b.setState(Open)
			return
		}
		b.successes++
		if b.successes >= b.cfg.SuccessThreshold {
			b.setState(Closed)
		}
	}
}

func (b *Breaker) setState(to State) {
	from := b.state
	b.state = to
	b.gen++
	b.failures, b.successes, b.inflight = 0, 0, 0
	if to == Open {
		b.openedAt = time.Now()
	}
	if b.cfg.OnStateChange != nil && from != to {
		b.cfg.OnStateChange(b.cfg.Name, from, to)
	}
}
