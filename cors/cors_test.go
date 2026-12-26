package cors

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestCORS(t *testing.T) {
	if _, err := New(Config{Origins: []string{"*"}, Credentials: true}); err == nil {
		t.Fatal("wildcard with credentials accepted")
	}
	mw, err := New(Config{Origins: []string{"https://a.test"}, Credentials: true})
	if err != nil {
		t.Fatal(err)
	}
	h := mw(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(200) }))
	do := func(method, origin string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, "/", nil)
		r.Header.Set("Origin", origin)
		r.Header.Set("Access-Control-Request-Method", "POST")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	if w := do("OPTIONS", "https://a.test"); w.Code != 204 || w.Header().Get("Access-Control-Allow-Origin") != "https://a.test" {
		t.Error("preflight", w.Code, w.Header())
	}
	if w := do("GET", "https://evil.test"); w.Header().Get("Access-Control-Allow-Origin") != "" {
		t.Error("foreign origin allowed")
	}
}
