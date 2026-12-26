package concurrency

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestMap(t *testing.T) {
	var cur, peak atomic.Int32
	out, err := Map(context.Background(), []int{1, 2, 3, 4, 5}, 2, func(_ context.Context, n int) (int, error) {
		c := cur.Add(1)
		for p := peak.Load(); c > p && !peak.CompareAndSwap(p, c); p = peak.Load() {
		}
		time.Sleep(time.Millisecond)
		cur.Add(-1)
		return n * 2, nil
	})
	if err != nil || out[4] != 10 || peak.Load() > 2 {
		t.Fatal(out, err, peak.Load())
	}
	boom := errors.New("boom")
	if err := ForEach(context.Background(), []int{1, 2, 3}, 1, func(context.Context, int) error { return boom }); !errors.Is(err, boom) {
		t.Fatal(err)
	}
}

func TestKeyedMutex(t *testing.T) {
	var k KeyedMutex
	var wg sync.WaitGroup
	n := 0
	for range 100 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			unlock, _ := k.Lock(context.Background(), "a")
			defer unlock()
			n++
		}()
	}
	wg.Wait()
	if n != 100 || len(k.locks) != 0 {
		t.Fatal(n, len(k.locks))
	}
}

func TestSingleFlight(t *testing.T) {
	var s SingleFlight[int]
	var runs atomic.Int32
	release := make(chan struct{})
	var wg sync.WaitGroup
	for range 10 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			v, err := s.Do(context.Background(), "k", func(context.Context) (int, error) {
				runs.Add(1)
				<-release
				return 7, nil
			})
			if v != 7 || err != nil {
				t.Error(v, err)
			}
		}()
	}
	time.Sleep(50 * time.Millisecond)
	close(release)
	wg.Wait()
	if runs.Load() != 1 {
		t.Fatal(runs.Load())
	}
}
