package idempotency

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

func TestMiddleware(t *testing.T) {
	var runs atomic.Int32
	status := 201
	h := Middleware(Options{Store: NewMemory()})(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		runs.Add(1)
		w.WriteHeader(status)
		_, _ = w.Write([]byte("made"))
	}))
	do := func(key, body string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("POST", "/pay", strings.NewReader(body))
		r.Header.Set(Header, key)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	do("k1", "a")
	if w := do("k1", "a"); w.Code != 201 || w.Body.String() != "made" || runs.Load() != 1 {
		t.Fatal("not replayed", w.Code, runs.Load())
	}
	if w := do("k1", "different"); w.Code != 422 {
		t.Fatal("reuse", w.Code)
	}
	status = 500
	do("k2", "a")
	do("k2", "a")
	if runs.Load() != 3 {
		t.Fatal("5xx must be retryable", runs.Load())
	}
}

func TestConcurrentDuplicate(t *testing.T) {
	started, release := make(chan struct{}), make(chan struct{})
	h := Middleware(Options{Store: NewMemory()})(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		close(started)
		<-release
	}))
	req := func() *http.Request {
		r := httptest.NewRequest("POST", "/", nil)
		r.Header.Set(Header, "k")
		return r
	}
	done := make(chan struct{})
	go func() { h.ServeHTTP(httptest.NewRecorder(), req()); close(done) }()
	<-started
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req())
	close(release)
	<-done
	if w.Code != 409 {
		t.Fatal(w.Code)
	}
}
