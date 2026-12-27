// Package worker runs background jobs on a fixed number of goroutines, with a bounded queue,
// periodic jobs and graceful shutdown. Jobs live in memory and are lost if the process dies;
// use a durable queue for work that must not be lost.
package worker

import (
	"context"
	"errors"
	"fmt"
	"runtime/debug"
	"sync"
	"time"

	"github.com/dwi-mahardika05/go-paw-kit/lifecycle"
)

var (
	ErrQueueFull = errors.New("worker: queue is full")
	ErrClosed    = errors.New("worker: pool is closed")
)

type Job func(ctx context.Context) error

type Options struct {
	Workers int         // default 4
	Queue   int         // waiting jobs (default 100)
	OnError func(error) // called for job errors and panics
}

type Pool struct {
	jobs    chan Job
	onError func(error)
	ctx     context.Context
	cancel  context.CancelFunc
	stop    chan struct{}
	mu      sync.RWMutex
	closed  bool
	wg      sync.WaitGroup
}

func New(o Options) *Pool {
	if o.Workers <= 0 {
		o.Workers = 4
	}
	if o.Queue <= 0 {
		o.Queue = 100
	}
	if o.OnError == nil {
		o.OnError = func(error) {}
	}
	ctx, cancel := context.WithCancel(context.Background())
	p := &Pool{jobs: make(chan Job, o.Queue), onError: o.OnError, ctx: ctx, cancel: cancel, stop: make(chan struct{})}
	for range o.Workers {
		p.wg.Add(1)
		go func() {
			defer p.wg.Done()
			for j := range p.jobs {
				p.run(j)
			}
		}()
	}
	return p
}

func (p *Pool) run(j Job) {
	defer func() {
		if v := recover(); v != nil {
			p.onError(fmt.Errorf("worker: panic: %v\n%s", v, debug.Stack()))
		}
	}()
	if err := j(p.ctx); err != nil {
		p.onError(err)
	}
}

// Submit queues a job without blocking.
func (p *Pool) Submit(j Job) error {
	p.mu.RLock()
	defer p.mu.RUnlock()
	if p.closed {
		return ErrClosed
	}
	select {
	case p.jobs <- j:
		return nil
	default:
		return ErrQueueFull
	}
}

// Every runs j each interval until shutdown. A run never overlaps the previous one.
func (p *Pool) Every(interval time.Duration, j Job) error {
	if interval <= 0 {
		return errors.New("worker: interval must be positive")
	}
	p.mu.RLock()
	defer p.mu.RUnlock()
	if p.closed {
		return ErrClosed
	}
	p.wg.Add(1)
	go func() {
		defer p.wg.Done()
		t := time.NewTicker(interval)
		defer t.Stop()
		for {
			select {
			case <-p.stop:
				return
			case <-t.C:
				p.run(j)
			}
		}
	}()
	return nil
}

// Shutdown stops accepting jobs and waits for queued ones. When ctx ends first, the context
// given to jobs is cancelled.
func (p *Pool) Shutdown(ctx context.Context) error {
	p.mu.Lock()
	if !p.closed {
		p.closed = true
		close(p.stop)
		close(p.jobs)
	}
	p.mu.Unlock()
	done := make(chan struct{})
	go func() { p.wg.Wait(); close(done) }()
	defer p.cancel()
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// Register drains the pool on shutdown. Call it after registering the resources jobs use
// (database, cache), so the pool closes before them.
func (p *Pool) Register(m *lifecycle.Manager) { m.OnClose("workers", p.Shutdown) }
