// Package cache is a small cache interface with an in-memory implementation. The Redis
// implementation is the separate module cache/redis.
package cache

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"sync"
	"time"

	"github.com/dwi-mahardika05/go-paw-kit/concurrency"
)

// ErrNotFound means the key is absent or expired. Any other error means the cache failed.
var ErrNotFound = errors.New("cache: key not found")

type Cache interface {
	Get(ctx context.Context, key string) ([]byte, error)
	// Set stores value. A ttl of 0 means no expiry.
	Set(ctx context.Context, key string, value []byte, ttl time.Duration) error
	Delete(ctx context.Context, keys ...string) error
}

type entry struct {
	value   []byte
	expires time.Time
}

func (e entry) live(now time.Time) bool { return e.expires.IsZero() || now.Before(e.expires) }

// Memory is a per-process cache holding at most max entries. When full it drops an expired
// entry if it finds one, otherwise an arbitrary one (it is not an LRU).
type Memory struct {
	mu    sync.Mutex
	items map[string]entry
	max   int
}

// NewMemory holds up to max entries (10000 if max <= 0).
func NewMemory(max int) *Memory {
	if max <= 0 {
		max = 10_000
	}
	return &Memory{items: map[string]entry{}, max: max}
}

func (m *Memory) Get(_ context.Context, key string) ([]byte, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	e, ok := m.items[key]
	if !ok || !e.live(time.Now()) {
		delete(m.items, key)
		return nil, ErrNotFound
	}
	return slices.Clone(e.value), nil
}

func (m *Memory) Set(_ context.Context, key string, value []byte, ttl time.Duration) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.items[key]; !ok && len(m.items) >= m.max {
		m.evict()
	}
	e := entry{value: slices.Clone(value)}
	if ttl > 0 {
		e.expires = time.Now().Add(ttl)
	}
	m.items[key] = e
	return nil
}

// evict looks at a few random entries so Set stays fast.
func (m *Memory) evict() {
	now, n, victim := time.Now(), 0, ""
	for k, e := range m.items {
		victim = k
		if n++; !e.live(now) || n == 20 {
			break
		}
	}
	delete(m.items, victim)
}

func (m *Memory) Delete(_ context.Context, keys ...string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, k := range keys {
		delete(m.items, k)
	}
	return nil
}

// Loader is cache-aside for JSON values, loading each missing key only once at a time.
// The zero value is not usable; set Cache.
type Loader[T any] struct {
	Cache  Cache
	TTL    time.Duration
	flight concurrency.SingleFlight[T]
}

// Get returns the cached value or calls load. A broken cache never fails the request: it
// just falls back to load. Errors from load are not cached.
func (l *Loader[T]) Get(ctx context.Context, key string, load func(context.Context) (T, error)) (T, error) {
	var v T
	if b, err := l.Cache.Get(ctx, key); err == nil && json.Unmarshal(b, &v) == nil {
		return v, nil
	}
	return l.flight.Do(ctx, key, func(ctx context.Context) (T, error) {
		v, err := load(ctx)
		if err != nil {
			return v, err
		}
		if b, err := json.Marshal(v); err == nil {
			_ = l.Cache.Set(ctx, key, b, l.TTL)
		}
		return v, nil
	})
}
