// Package concurrency has bounded fan-out, a per-key lock and call de-duplication.
package concurrency

import (
	"context"
	"errors"
	"fmt"
	"sync"
)

// ForEach runs fn for every item with at most limit goroutines. The first error (or panic)
// cancels the context given to the others, stops new items and is returned.
func ForEach[T any](ctx context.Context, items []T, limit int, fn func(context.Context, T) error) error {
	_, err := Map(ctx, items, limit, func(ctx context.Context, v T) (struct{}, error) {
		return struct{}{}, fn(ctx, v)
	})
	return err
}

// Map is ForEach that collects results in input order. Results are nil on error.
func Map[T, R any](ctx context.Context, items []T, limit int, fn func(context.Context, T) (R, error)) ([]R, error) {
	if limit <= 0 {
		return nil, errors.New("concurrency: limit must be positive")
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	var (
		out   = make([]R, len(items))
		sem   = make(chan struct{}, limit)
		wg    sync.WaitGroup
		once  sync.Once
		first error
	)
	fail := func(err error) { once.Do(func() { first = err; cancel() }) }
loop:
	for i, item := range items {
		select {
		case sem <- struct{}{}:
		case <-ctx.Done():
			break loop
		}
		if ctx.Err() != nil {
			break
		}
		wg.Add(1)
		go func() {
			defer func() {
				if v := recover(); v != nil {
					fail(fmt.Errorf("concurrency: panic: %v", v))
				}
				<-sem
				wg.Done()
			}()
			r, err := fn(ctx, item)
			if err != nil {
				fail(err)
				return
			}
			out[i] = r
		}()
	}
	wg.Wait()
	if first == nil {
		first = ctx.Err()
	}
	if first != nil {
		return nil, first
	}
	return out, nil
}

// KeyedMutex locks per key, e.g. one balance update per account at a time. The zero value is
// ready. It only covers one process.
type KeyedMutex struct {
	mu    sync.Mutex
	locks map[string]*keyLock
}

type keyLock struct {
	ch   chan struct{}
	refs int
}

// Lock waits for key or for ctx to end. Call unlock exactly once; extra calls do nothing.
func (k *KeyedMutex) Lock(ctx context.Context, key string) (unlock func(), err error) {
	k.mu.Lock()
	if k.locks == nil {
		k.locks = map[string]*keyLock{}
	}
	l := k.locks[key]
	if l == nil {
		l = &keyLock{ch: make(chan struct{}, 1)}
		k.locks[key] = l
	}
	l.refs++
	k.mu.Unlock()

	release := func() {
		k.mu.Lock()
		defer k.mu.Unlock()
		if l.refs--; l.refs == 0 {
			delete(k.locks, key)
		}
	}
	select {
	case l.ch <- struct{}{}:
		return sync.OnceFunc(func() { <-l.ch; release() }), nil
	case <-ctx.Done():
		release()
		return nil, ctx.Err()
	}
}

type call[V any] struct {
	done chan struct{}
	val  V
	err  error
}

// SingleFlight makes concurrent calls with the same key share one execution. The zero value
// is ready.
type SingleFlight[V any] struct {
	mu    sync.Mutex
	calls map[string]*call[V]
}

// Do runs fn once per key at a time. fn gets a context that is not cancelled when one caller
// gives up, so give fn its own timeout.
func (s *SingleFlight[V]) Do(ctx context.Context, key string, fn func(context.Context) (V, error)) (V, error) {
	s.mu.Lock()
	if s.calls == nil {
		s.calls = map[string]*call[V]{}
	}
	c := s.calls[key]
	if c == nil {
		c = &call[V]{done: make(chan struct{})}
		s.calls[key] = c
		run := context.WithoutCancel(ctx)
		go func() {
			defer func() {
				if v := recover(); v != nil {
					c.err = fmt.Errorf("concurrency: panic: %v", v)
				}
				s.mu.Lock()
				delete(s.calls, key)
				s.mu.Unlock()
				close(c.done)
			}()
			c.val, c.err = fn(run)
		}()
	}
	s.mu.Unlock()
	select {
	case <-c.done:
		return c.val, c.err
	case <-ctx.Done():
		var zero V
		return zero, ctx.Err()
	}
}
