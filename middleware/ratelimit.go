package middleware

import (
	"math"
	"net"
	"net/http"
	"strconv"
	"sync"
	"time"

	"github.com/dwi-mahardika05/go-paw-kit/apperr"
	"github.com/dwi-mahardika05/go-paw-kit/httpx"
)

type bucket struct {
	tokens float64
	last   time.Time
}

// RateLimit allows perSecond requests per client address with the given burst. It is in memory
// (per instance). It keys on RemoteAddr and ignores X-Forwarded-For, which clients can forge;
// behind a trusted proxy use RateLimitBy with your own client address function.
func RateLimit(perSecond float64, burst int) Middleware {
	return RateLimitBy(perSecond, burst, func(r *http.Request) string {
		host, _, err := net.SplitHostPort(r.RemoteAddr)
		if err != nil {
			return r.RemoteAddr
		}
		return host
	})
}

// RateLimitBy is RateLimit with the bucket chosen by key, for example the user or tenant of an
// authenticated request. A rate or burst of zero or less turns the limit off.
func RateLimitBy(perSecond float64, burst int, key func(*http.Request) string) Middleware {
	if perSecond <= 0 || burst <= 0 {
		return func(next http.Handler) http.Handler { return next }
	}
	var (
		mu      sync.Mutex
		clients = map[string]*bucket{}
		swept   = time.Now()
	)
	idle := time.Duration(float64(burst) / perSecond * float64(time.Second)) // time to refill fully
	allow := func(key string) (bool, int) {
		mu.Lock()
		defer mu.Unlock()
		now := time.Now()
		if now.Sub(swept) > time.Minute {
			for k, b := range clients {
				if now.Sub(b.last) > idle {
					delete(clients, k)
				}
			}
			swept = now
		}
		b := clients[key]
		if b == nil {
			b = &bucket{tokens: float64(burst), last: now}
			clients[key] = b
		}
		b.tokens = min(float64(burst), b.tokens+now.Sub(b.last).Seconds()*perSecond)
		b.last = now
		if b.tokens < 1 {
			return false, int(math.Ceil((1 - b.tokens) / perSecond))
		}
		b.tokens--
		return true, 0
	}
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if ok, retry := allow(key(r)); !ok {
				w.Header().Set("Retry-After", strconv.Itoa(retry))
				httpx.Error(w, r, apperr.New(http.StatusTooManyRequests, "rate_limited", "too many requests"))
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}
