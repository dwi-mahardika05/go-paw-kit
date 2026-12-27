package kit_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/dwi-mahardika05/go-paw-kit/apperr"
	"github.com/dwi-mahardika05/go-paw-kit/config"
	"github.com/dwi-mahardika05/go-paw-kit/httpx"
	"github.com/dwi-mahardika05/go-paw-kit/middleware"
	"github.com/dwi-mahardika05/go-paw-kit/retry"
	"github.com/dwi-mahardika05/go-paw-kit/safehttp"
	"github.com/dwi-mahardika05/go-paw-kit/security"
)

func TestConfig(t *testing.T) {
	p := filepath.Join(t.TempDir(), ".env")
	os.WriteFile(p, []byte("# c\nexport KIT_A=\"x y\"\r\nKIT_N=abc\n"), 0o600)
	t.Cleanup(func() { os.Unsetenv("KIT_A"); os.Unsetenv("KIT_N") })
	if err := config.LoadDotEnv(p); err != nil {
		t.Fatal(err)
	}
	l := config.New()
	if l.String("KIT_A", "") != "x y" || l.Int("KIT_N", 7) != 7 {
		t.Fatal("wrong values")
	}
	l.Required("KIT_MISSING")
	if err := l.Err(); err == nil || !strings.Contains(err.Error(), "KIT_N") {
		t.Fatal(err)
	}
}

func TestSecurity(t *testing.T) {
	h, err := security.HashPassword("rahasia")
	if err != nil || !security.VerifyPassword(h, "rahasia") || security.VerifyPassword(h, "salah") {
		t.Fatal("password", err)
	}
	key := []byte(security.Token() + security.Token())
	s := security.Sign(key, "reset:1", time.Minute)
	if v, err := security.Verify(key, s); err != nil || v != "reset:1" {
		t.Fatal(v, err)
	}
	for _, bad := range []string{"", "a.b", s + "x", security.Sign(key, "old", -time.Minute)} {
		if _, err := security.Verify(key, bad); err == nil {
			t.Fatal("accepted", bad)
		}
	}
}

func TestSafeHTTP(t *testing.T) {
	for _, ip := range []string{"127.0.0.1", "10.0.0.1", "169.254.169.254", "::1", "::ffff:192.168.1.1", "100.64.0.1"} {
		if safehttp.Allowed(netip.MustParseAddr(ip)) {
			t.Error("allowed", ip)
		}
	}
	srv := httptest.NewServer(http.NotFoundHandler())
	defer srv.Close()
	if _, err := safehttp.Client(time.Second).Get(srv.URL); !errors.Is(err, safehttp.ErrBlocked) {
		t.Fatal(err)
	}
}

func TestMiddlewareAndDecode(t *testing.T) {
	h := middleware.Chain(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/panic" {
			panic("boom")
		}
		var in struct{ Name string }
		if err := httpx.Decode(w, r, &in); err != nil {
			httpx.Error(w, r, err)
		}
	}), middleware.RequestID, middleware.AccessLog, middleware.Recover, middleware.RateLimit(0.001, 3))
	do := func(path, body string) int {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest("POST", path, strings.NewReader(body)))
		return rec.Code
	}
	for _, c := range []struct {
		path, body string
		want       int
	}{{"/panic", "", 500}, {"/", `{"x":1}`, 400}, {"/", `{"name":"a"}`, 200}, {"/", `{}`, 429}} {
		if got := do(c.path, c.body); got != c.want {
			t.Errorf("%s %s: got %d want %d", c.path, c.body, got, c.want)
		}
	}
	if !errors.Is(apperr.NotFound("a").Wrap(os.ErrNotExist), apperr.NotFound("")) {
		t.Error("apperr.Is")
	}
}

func TestRetry(t *testing.T) {
	n := 0
	err := retry.Do(context.Background(), retry.Config{Base: time.Millisecond}, func(context.Context) error {
		if n++; n < 3 {
			return errors.New("x")
		}
		return nil
	})
	if err != nil || n != 3 {
		t.Fatal(n, err)
	}
}
