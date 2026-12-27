// Package redis implements cache.Cache with Redis.
package redis

import (
	"context"
	"errors"
	"time"

	goredis "github.com/redis/go-redis/v9"

	"github.com/dwi-mahardika05/go-paw-kit/cache"
)

type Cache struct {
	c      goredis.UniversalClient
	prefix string
}

var _ cache.Cache = (*Cache)(nil)

// New wraps a client you own (and close). prefix keeps services apart, e.g. "orders:".
func New(c goredis.UniversalClient, prefix string) *Cache { return &Cache{c, prefix} }

func (r *Cache) Get(ctx context.Context, key string) ([]byte, error) {
	b, err := r.c.Get(ctx, r.prefix+key).Bytes()
	if errors.Is(err, goredis.Nil) {
		return nil, cache.ErrNotFound
	}
	return b, err
}

func (r *Cache) Set(ctx context.Context, key string, value []byte, ttl time.Duration) error {
	return r.c.Set(ctx, r.prefix+key, value, max(ttl, 0)).Err()
}

// Delete removes keys one at a time, which also works on Redis Cluster.
func (r *Cache) Delete(ctx context.Context, keys ...string) error {
	for _, k := range keys {
		if err := r.c.Del(ctx, r.prefix+k).Err(); err != nil {
			return err
		}
	}
	return nil
}
