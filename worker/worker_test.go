package worker

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"
)

func TestPool(t *testing.T) {
	var ran, failed atomic.Int32
	p := New(Options{Workers: 2, Queue: 10, OnError: func(error) { failed.Add(1) }})
	for range 5 {
		if err := p.Submit(func(context.Context) error { ran.Add(1); return nil }); err != nil {
			t.Fatal(err)
		}
	}
	_ = p.Submit(func(context.Context) error { panic("boom") })
	if err := p.Shutdown(context.Background()); err != nil {
		t.Fatal(err)
	}
	if ran.Load() != 5 || failed.Load() != 1 {
		t.Fatal(ran.Load(), failed.Load())
	}
	if err := p.Submit(nil); !errors.Is(err, ErrClosed) {
		t.Fatal(err)
	}
}

func TestQueueFullAndEvery(t *testing.T) {
	p := New(Options{Workers: 1, Queue: 1})
	block, started := make(chan struct{}), make(chan struct{})
	_ = p.Submit(func(context.Context) error { close(started); <-block; return nil })
	<-started
	_ = p.Submit(func(context.Context) error { return nil })
	if err := p.Submit(func(context.Context) error { return nil }); !errors.Is(err, ErrQueueFull) {
		t.Fatal(err)
	}
	tick := make(chan struct{}, 1)
	_ = p.Every(time.Millisecond, func(context.Context) error {
		select {
		case tick <- struct{}{}:
		default:
		}
		return nil
	})
	select {
	case <-tick:
	case <-time.After(time.Second):
		t.Fatal("periodic job did not run")
	}
	close(block)
	if err := p.Shutdown(context.Background()); err != nil {
		t.Fatal(err)
	}
}
