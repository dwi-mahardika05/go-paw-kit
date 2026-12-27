package auth

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/dwi-mahardika05/go-paw-kit/jwt"
)

func TestMiddleware(t *testing.T) {
	s, v, _ := jwt.NewHS256([]byte(strings.Repeat("k", 32)))
	tok, _ := s.Sign(jwt.Claims{Subject: "u1", Permissions: []string{"a:read"}}, time.Minute)
	ok := http.HandlerFunc(func(http.ResponseWriter, *http.Request) {})
	mw := Middleware(JWT(v, nil))
	for _, c := range []struct {
		header, perm string
		want         int
	}{
		{"", "a:read", 401},
		{"Bearer nope", "a:read", 401},
		{"Bearer " + tok, "a:write", 403},
		{"bearer " + tok, "a:read", 200},
	} {
		r := httptest.NewRequest("GET", "/", nil)
		r.Header.Set("Authorization", c.header)
		w := httptest.NewRecorder()
		mw(RequirePermission(c.perm)(ok)).ServeHTTP(w, r)
		if w.Code != c.want {
			t.Errorf("%q: got %d want %d", c.header, w.Code, c.want)
		}
	}
}
