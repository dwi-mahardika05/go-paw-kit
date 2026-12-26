package cache

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestMemory(t *testing.T) {
	ctx, c := context.Background(), NewMemory(2)
	_ = c.Set(ctx, "a", []byte("1"), 0)
	if v, err := c.Get(ctx, "a"); err != nil || string(v) != "1" {
		t.Fatal(v, err)
	}
	_ = c.Set(ctx, "t", []byte("x"), time.Nanosecond)
	time.Sleep(time.Millisecond)
	if _, err := c.Get(ctx, "t"); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
	_ = c.Set(ctx, "b", nil, 0)
	_ = c.Set(ctx, "c", nil, 0)
	if len(c.items) > 2 {
		t.Fatal("over capacity")
	}
	_ = c.Delete(ctx, "c")
	if _, err := c.Get(ctx, "c"); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
}

func TestLoader(t *testing.T) {
	l := &Loader[int]{Cache: NewMemory(0), TTL: time.Minute}
	calls := 0
	load := func(context.Context) (int, error) { calls++; return 5, nil }
	for range 3 {
		if v, err := l.Get(context.Background(), "k", load); v != 5 || err != nil {
			t.Fatal(v, err)
		}
	}
	if calls != 1 {
		t.Fatal(calls)
	}
}
