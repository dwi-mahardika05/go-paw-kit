// Package cors handles cross-origin requests with an explicit origin allowlist.
package cors

import (
	"errors"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"
)

type Config struct {
	Origins     []string // exact origins, e.g. "https://app.example.com"; "*" only without Credentials
	Methods     []string // default GET, POST, PUT, PATCH, DELETE
	Headers     []string // default Authorization, Content-Type
	Expose      []string // response headers the browser may read
	Credentials bool
	MaxAge      time.Duration // default 10m
}

// New rejects "*" together with Credentials, which would let any site act as the user.
func New(c Config) (func(http.Handler) http.Handler, error) {
	any := slices.Contains(c.Origins, "*")
	if any && c.Credentials {
		return nil, errors.New(`cors: origin "*" cannot be used with credentials`)
	}
	if len(c.Methods) == 0 {
		c.Methods = []string{"GET", "POST", "PUT", "PATCH", "DELETE"}
	}
	if len(c.Headers) == 0 {
		c.Headers = []string{"Authorization", "Content-Type"}
	}
	if c.MaxAge <= 0 {
		c.MaxAge = 10 * time.Minute
	}
	methods, headers := strings.Join(c.Methods, ", "), strings.Join(c.Headers, ", ")
	expose := strings.Join(c.Expose, ", ")
	maxAge := strconv.Itoa(int(c.MaxAge.Seconds()))
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			h := w.Header()
			h.Add("Vary", "Origin")
			o := r.Header.Get("Origin")
			if o == "" || !(any || slices.Contains(c.Origins, o)) {
				next.ServeHTTP(w, r)
				return
			}
			if any {
				h.Set("Access-Control-Allow-Origin", "*")
			} else {
				h.Set("Access-Control-Allow-Origin", o)
			}
			if c.Credentials {
				h.Set("Access-Control-Allow-Credentials", "true")
			}
			if r.Method == http.MethodOptions && r.Header.Get("Access-Control-Request-Method") != "" {
				h.Set("Access-Control-Allow-Methods", methods)
				h.Set("Access-Control-Allow-Headers", headers)
				h.Set("Access-Control-Max-Age", maxAge)
				w.WriteHeader(http.StatusNoContent)
				return
			}
			if expose != "" {
				h.Set("Access-Control-Expose-Headers", expose)
			}
			next.ServeHTTP(w, r)
		})
	}, nil
}
