package middleware

import (
	"net"
	"net/http"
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
// behind a reverse proxy, limit at the proxy or set RemoteAddr from a trusted header first.
func RateLimit(perSecond float64, burst int) Middleware {
	var (
		mu      sync.Mutex
		clients = map[string]*bucket{}
		swept   = time.Now()
	)
	idle := time.Duration(float64(burst) / perSecond * float64(time.Second)) // time to refill fully
	allow := func(key string) bool {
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
			return false
		}
		b.tokens--
		return true
	}
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			key, _, err := net.SplitHostPort(r.RemoteAddr)
			if err != nil {
				key = r.RemoteAddr
			}
			if !allow(key) {
				w.Header().Set("Retry-After", "1")
				httpx.Error(w, r, apperr.New(http.StatusTooManyRequests, "rate_limited", "too many requests"))
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}
