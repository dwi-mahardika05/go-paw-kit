package middleware

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestRateLimitBy(t *testing.T) {
	h := RateLimitBy(0.5, 1, func(r *http.Request) string { return r.Header.Get("K") })(
		http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	get := func(k string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("GET", "/", nil)
		r.Header.Set("K", k)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	if get("a").Code != 200 || get("b").Code != 200 {
		t.Fatal("each key has its own burst")
	}
	if w := get("a"); w.Code != 429 || w.Header().Get("Retry-After") != "2" {
		t.Fatalf("got %d, Retry-After %q", w.Code, w.Header().Get("Retry-After"))
	}
}
