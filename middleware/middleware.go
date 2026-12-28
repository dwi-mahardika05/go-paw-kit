// Package middleware holds net/http middleware. It works with net/http, chi and anything else
// that accepts func(http.Handler) http.Handler.
package middleware

import (
	"bufio"
	"crypto/rand"
	"net"
	"net/http"
	"runtime/debug"
	"slices"
	"time"

	"github.com/dwi-mahardika05/go-paw-kit/apperr"
	"github.com/dwi-mahardika05/go-paw-kit/cors"
	"github.com/dwi-mahardika05/go-paw-kit/httpx"
	"github.com/dwi-mahardika05/go-paw-kit/logger"
)

type Middleware = func(http.Handler) http.Handler

// Chain applies mw so that the first one is the outermost.
func Chain(h http.Handler, mw ...Middleware) http.Handler {
	for _, m := range slices.Backward(mw) {
		h = m(h)
	}
	return h
}

// RequestID sets a server-generated X-Request-Id and puts it in the request logger.
func RequestID(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id := rand.Text()
		w.Header().Set("X-Request-Id", id)
		next.ServeHTTP(w, r.WithContext(logger.With(r.Context(), "request_id", id)))
	})
}

type recorder struct {
	http.ResponseWriter
	status int
}

func (r *recorder) WriteHeader(s int) {
	if r.status == 0 && s >= 200 {
		r.status = s
	}
	r.ResponseWriter.WriteHeader(s)
}

func (r *recorder) Write(b []byte) (int, error) {
	if r.status == 0 {
		r.status = http.StatusOK
	}
	return r.ResponseWriter.Write(b)
}

func (r *recorder) Unwrap() http.ResponseWriter { return r.ResponseWriter }
func (r *recorder) Flush()                      { _ = http.NewResponseController(r.ResponseWriter).Flush() }
func (r *recorder) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	return http.NewResponseController(r.ResponseWriter).Hijack()
}

// AccessLog writes one line per request. The query string is left out: it often carries tokens.
func AccessLog(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start, rec := time.Now(), &recorder{ResponseWriter: w}
		defer func() {
			logger.FromContext(r.Context()).Info("request", "method", r.Method, "path", r.URL.Path,
				"status", rec.status, "duration_ms", time.Since(start).Milliseconds())
		}()
		next.ServeHTTP(rec, r)
	})
}

// Recover turns a panic into a 500 (or drops the connection if the response already started).
func Recover(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rec := &recorder{ResponseWriter: w}
		defer func() {
			v := recover()
			if v == nil {
				return
			}
			if v == http.ErrAbortHandler {
				panic(v)
			}
			logger.FromContext(r.Context()).Error("panic", "value", v, "stack", string(debug.Stack()))
			if rec.status != 0 {
				panic(http.ErrAbortHandler)
			}
			httpx.JSON(w, 500, map[string]string{"code": "internal", "message": "internal server error"})
		}()
		next.ServeHTTP(rec, r)
	})
}

// Headers configures SecureHeadersWith.
type Headers struct {
	CSP  string // Content-Security-Policy; default: nothing may load (JSON API)
	HSTS bool   // send Strict-Transport-Security; only for services reached over HTTPS
}

// SecureHeadersWith sets the usual security headers.
func SecureHeadersWith(c Headers) Middleware {
	if c.CSP == "" {
		c.CSP = "default-src 'none'; frame-ancestors 'none'"
	}
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			h := w.Header()
			h.Set("X-Content-Type-Options", "nosniff")
			h.Set("X-Frame-Options", "DENY")
			h.Set("Referrer-Policy", "no-referrer")
			h.Set("Content-Security-Policy", c.CSP)
			if c.HSTS {
				h.Set("Strict-Transport-Security", "max-age=31536000")
			}
			next.ServeHTTP(w, r)
		})
	}
}

// SecureHeaders sets headers suited to a JSON API served over HTTPS. Pages with their own assets
// (Swagger UI) need another Content-Security-Policy: use SecureHeadersWith.
func SecureHeaders(next http.Handler) http.Handler {
	return SecureHeadersWith(Headers{HSTS: true})(next)
}

// CORS allows exactly the listed origins (no wildcard), with credentials. Use package cors
// for more options.
func CORS(origins ...string) Middleware {
	origins = slices.DeleteFunc(slices.Clone(origins), func(o string) bool { return o == "*" })
	mw, _ := cors.New(cors.Config{Origins: origins, Credentials: true}) // cannot fail without "*"
	return mw
}

// BodyLimit caps request bodies; give upload routes their own larger limit.
func BodyLimit(n int64) Middleware {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.ContentLength > n {
				httpx.Error(w, r, apperr.TooLarge("request body too large"))
				return
			}
			r.Body = http.MaxBytesReader(w, r.Body, n)
			next.ServeHTTP(w, r)
		})
	}
}
