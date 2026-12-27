// Package idempotency makes retried requests run once. The client sends an Idempotency-Key
// header; a repeat with the same key and body gets the stored response back.
package idempotency

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"net/http"
	"sync"
	"time"

	"github.com/dwi-mahardika05/go-paw-kit/apperr"
	"github.com/dwi-mahardika05/go-paw-kit/httpx"
	"github.com/dwi-mahardika05/go-paw-kit/logger"
)

const (
	Header  = "Idempotency-Key"
	maxBody = 1 << 20
	maxKey  = 200
)

type Response struct {
	Status int
	Header http.Header
	Body   []byte
}

// Record is what a Store holds for a key. Response is nil while the first request runs.
type Record struct {
	Fingerprint string
	Response    *Response
}

// Store must make Reserve atomic. With more than one instance, implement it on a shared
// database or Redis (SET NX); Memory only covers a single process.
type Store interface {
	// Reserve claims key. If it is already claimed, it returns the existing record and false.
	Reserve(ctx context.Context, key, fingerprint string, ttl time.Duration) (Record, bool, error)
	Save(ctx context.Context, key string, rec Record, ttl time.Duration) error
	Release(ctx context.Context, key string) error
}

type Options struct {
	Store    Store         // required
	TTL      time.Duration // default 24h
	Required bool          // reject POST/PATCH without the header
	// Scope separates callers so one cannot read another's response. Default: a hash of the
	// Authorization header. Use the user id if tokens change between retries.
	Scope func(*http.Request) string
}

func hash(parts ...[]byte) string {
	h := sha256.New()
	for _, p := range parts {
		s := sha256.Sum256(p)
		h.Write(s[:])
	}
	return hex.EncodeToString(h.Sum(nil))
}

// Middleware applies to POST and PATCH. Responses with status 5xx are not stored, so the
// client can retry them.
func Middleware(o Options) func(http.Handler) http.Handler {
	if o.TTL <= 0 {
		o.TTL = 24 * time.Hour
	}
	if o.Scope == nil {
		o.Scope = func(r *http.Request) string { return r.Header.Get("Authorization") }
	}
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			key := r.Header.Get(Header)
			if r.Method != http.MethodPost && r.Method != http.MethodPatch || key == "" && !o.Required {
				next.ServeHTTP(w, r)
				return
			}
			if key == "" || len(key) > maxKey {
				httpx.Error(w, r, apperr.BadRequest("a valid Idempotency-Key header is required"))
				return
			}
			body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxBody))
			if err != nil {
				httpx.Error(w, r, apperr.TooLarge("request body too large").Wrap(err))
				return
			}
			r.Body = io.NopCloser(bytes.NewReader(body))

			id := hash([]byte(o.Scope(r)), []byte(r.Method), []byte(r.URL.Path), []byte(key))
			fp := hash([]byte(r.URL.RawQuery), body)
			rec, fresh, err := o.Store.Reserve(r.Context(), id, fp, o.TTL)
			switch {
			case err != nil:
				httpx.Error(w, r, err)
				return
			case !fresh && rec.Fingerprint != fp:
				httpx.Error(w, r, apperr.New(422, "key_reused", "Idempotency-Key was used for a different request"))
				return
			case !fresh && rec.Response == nil:
				httpx.Error(w, r, apperr.Conflict("the first request with this key is still running"))
				return
			case !fresh:
				for k, v := range rec.Response.Header {
					w.Header()[k] = v
				}
				w.Header().Set("Idempotent-Replayed", "true")
				w.WriteHeader(rec.Response.Status)
				_, _ = w.Write(rec.Response.Body)
				return
			}

			c := &capture{ResponseWriter: w}
			saved := false
			ctx := context.WithoutCancel(r.Context()) // store the result even if the client left
			defer func() {
				if !saved { // panic, 5xx or oversized response
					_ = o.Store.Release(ctx, id)
				}
			}()
			next.ServeHTTP(c, r)
			if c.status == 0 {
				c.status = http.StatusOK
			}
			if c.status >= 500 || c.overflow {
				return
			}
			h := w.Header().Clone()
			h.Del("Set-Cookie")
			h.Del("X-Request-Id")
			err = o.Store.Save(ctx, id, Record{fp, &Response{c.status, h, c.body.Bytes()}}, o.TTL)
			if err != nil {
				logger.FromContext(ctx).Error("idempotency save failed", "error", err.Error())
			}
			// The handler already ran: keep the key claimed even if saving failed.
			saved = true
		})
	}
}

type capture struct {
	http.ResponseWriter
	status   int
	body     bytes.Buffer
	overflow bool
}

func (c *capture) WriteHeader(s int) {
	if c.status == 0 && s >= 200 {
		c.status = s
	}
	c.ResponseWriter.WriteHeader(s)
}

func (c *capture) Write(b []byte) (int, error) {
	if c.body.Len()+len(b) > maxBody {
		c.overflow = true
	} else {
		c.body.Write(b)
	}
	return c.ResponseWriter.Write(b)
}

type item struct {
	rec     Record
	expires time.Time
}

// Memory is an in-process Store.
type Memory struct {
	mu    sync.Mutex
	items map[string]item
	swept time.Time
}

func NewMemory() *Memory { return &Memory{items: map[string]item{}} }

func (m *Memory) Reserve(_ context.Context, key, fp string, ttl time.Duration) (Record, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	now := time.Now()
	if now.Sub(m.swept) > time.Minute {
		for k, it := range m.items {
			if now.After(it.expires) {
				delete(m.items, k)
			}
		}
		m.swept = now
	}
	if it, ok := m.items[key]; ok && now.Before(it.expires) {
		return it.rec, false, nil
	}
	m.items[key] = item{Record{Fingerprint: fp}, now.Add(ttl)}
	return Record{Fingerprint: fp}, true, nil
}

func (m *Memory) Save(_ context.Context, key string, rec Record, ttl time.Duration) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.items[key] = item{rec, time.Now().Add(ttl)}
	return nil
}

func (m *Memory) Release(_ context.Context, key string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.items, key)
	return nil
}
