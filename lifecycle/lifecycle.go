// Package lifecycle owns the start and stop of a process: it opens resources, runs
// servers, and on SIGTERM/SIGINT or a server failure shuts everything down in order.
//
// Shutdown order: not-ready -> BeforeStop hooks -> optional drain delay -> stop servers
// (graceful, bounded by the shutdown timeout) -> close resources in reverse order.
package lifecycle

import (
	"context"
	"errors"
	"fmt"
	"log"
	"sync"
	"sync/atomic"
	"time"
)

type Options struct {
	// ShutdownTimeout bounds the whole shutdown (default 15s).
	ShutdownTimeout time.Duration
	// DrainDelay is how long to keep running after readiness flips to "not ready", so load
	// balancers stop sending traffic before listeners close. Use a few seconds on Kubernetes.
	DrainDelay time.Duration
}

type closer struct {
	name string
	fn   func(context.Context) error
}

type server struct {
	name  string
	serve func() error
	stop  func(context.Context) error
}

// Manager is handed to the setup function of Run.
type Manager struct {
	opts       Options
	closers    []closer
	servers    []server
	beforeStop []func()
	ready      atomic.Bool
}

// OnClose registers cleanup for something already opened (database, cache, ...).
// Cleanups run in reverse registration order after the servers have stopped.
func (m *Manager) OnClose(name string, fn func(context.Context) error) {
	m.closers = append(m.closers, closer{name, fn})
}

// Server registers a server. serve must block until the server stops and return nil on a
// graceful stop; stop must make serve return, and should force-close when ctx expires.
func (m *Manager) Server(name string, serve func() error, stop func(context.Context) error) {
	m.servers = append(m.servers, server{name, serve, stop})
}

// BeforeStop registers a hook that runs as soon as shutdown begins, before servers stop
// (for example marking the gRPC health service NOT_SERVING).
func (m *Manager) BeforeStop(fn func()) { m.beforeStop = append(m.beforeStop, fn) }

// Ready is true while the process is running normally and false once shutdown has begun.
// Health endpoints should report it.
func (m *Manager) Ready() bool { return m.ready.Load() }

// Run calls setup (open resources, register servers), runs until ctx is cancelled or a
// server fails, then shuts down gracefully. A failure in setup closes what was opened.
func Run(ctx context.Context, opts Options, setup func(*Manager) error) error {
	if opts.ShutdownTimeout <= 0 {
		opts.ShutdownTimeout = 15 * time.Second
	}
	m := &Manager{opts: opts}

	if err := setup(m); err != nil {
		stopCtx, cancel := context.WithTimeout(context.Background(), opts.ShutdownTimeout)
		defer cancel()
		m.closeAll(stopCtx)
		return err
	}
	return m.run(ctx)
}

func (m *Manager) run(ctx context.Context) error {
	errCh := make(chan error, len(m.servers))
	var serving sync.WaitGroup
	for _, s := range m.servers {
		serving.Add(1)
		go func(s server) {
			defer serving.Done()
			log.Printf("lifecycle: starting %s", s.name)
			if err := s.serve(); err != nil {
				errCh <- fmt.Errorf("%s: %w", s.name, err)
			}
		}(s)
	}
	m.ready.Store(true)

	var runErr error
	select {
	case <-ctx.Done():
		log.Println("lifecycle: shutdown signal received")
	case runErr = <-errCh:
		log.Printf("lifecycle: server failed, shutting down: %v", runErr)
	}

	m.ready.Store(false)
	for _, fn := range m.beforeStop {
		fn()
	}
	if m.opts.DrainDelay > 0 {
		log.Printf("lifecycle: draining for %s", m.opts.DrainDelay)
		time.Sleep(m.opts.DrainDelay)
	}

	stopCtx, cancel := context.WithTimeout(context.Background(), m.opts.ShutdownTimeout)
	defer cancel()

	var stopping sync.WaitGroup
	for i := len(m.servers) - 1; i >= 0; i-- {
		stopping.Add(1)
		go func(s server) {
			defer stopping.Done()
			if err := s.stop(stopCtx); err != nil {
				log.Printf("lifecycle: stopping %s: %v", s.name, err)
			}
		}(m.servers[i])
	}
	stopping.Wait()

	done := make(chan struct{})
	go func() { serving.Wait(); close(done) }()
	select {
	case <-done:
	case <-stopCtx.Done():
		log.Println("lifecycle: timed out waiting for servers to return")
	}

	m.closeAll(stopCtx)
	log.Println("lifecycle: shutdown complete")
	return errors.Join(runErr)
}

func (m *Manager) closeAll(ctx context.Context) {
	for i := len(m.closers) - 1; i >= 0; i-- {
		c := m.closers[i]
		log.Printf("lifecycle: closing %s", c.name)
		if err := c.fn(ctx); err != nil {
			log.Printf("lifecycle: closing %s: %v", c.name, err)
		}
	}
}
