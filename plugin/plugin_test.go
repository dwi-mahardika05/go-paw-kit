package plugin

import (
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"gitlab.com/pawbytes/kit/lifecycle"
)

func TestGuardAndCaller(t *testing.T) {
	var got Caller
	h := guard("tok", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { got = CallerFrom(r) }))

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "/x", nil))
	if rec.Code != http.StatusForbidden {
		t.Fatalf("no token: want 403, got %d", rec.Code)
	}

	req := httptest.NewRequest("GET", HealthPath, nil)
	req.Header.Set(HeaderToken, "tok")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != 200 || rec.Body.String() != "ok" {
		t.Fatalf("health: %d %q", rec.Code, rec.Body.String())
	}

	req = httptest.NewRequest("GET", "/x", nil)
	req.Header.Set(HeaderToken, "tok")
	req.Header.Set(HeaderUserID, "u1")
	req.Header.Set(HeaderPermissions, "a:read,a:write")
	h.ServeHTTP(httptest.NewRecorder(), req)
	if got.UserID != "u1" || !got.Can("a:write") || got.Can("a:delete") {
		t.Fatalf("caller: %+v", got)
	}

	rec = httptest.NewRecorder()
	Require("a:delete", func(http.ResponseWriter, *http.Request) { t.Error("must not run") })(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Errorf("Require: want 403, got %d", rec.Code)
	}
}

func TestRunServesAndStopsOnSIGTERM(t *testing.T) {
	dir, err := os.MkdirTemp("", "pk")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	sock := filepath.Join(dir, "p.sock")
	t.Setenv(EnvSocket, sock)
	t.Setenv(EnvToken, "tok")
	t.Setenv(EnvName, "demo")

	closed := make(chan struct{})
	done := make(chan error, 1)
	go func() {
		done <- Run(func(m *lifecycle.Manager) (http.Handler, error) {
			m.OnClose("res", func(context.Context) error { close(closed); return nil })
			return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				_, _ = w.Write([]byte(CallerFrom(r).UserID))
			}), nil
		})
	}()

	client := &http.Client{Transport: &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		var d net.Dialer
		return d.DialContext(ctx, "unix", sock)
	}}}
	call := func(path string) string {
		req, _ := http.NewRequest("GET", "http://plugin"+path, nil)
		req.Header.Set(HeaderToken, "tok")
		req.Header.Set(HeaderUserID, "u9")
		resp, err := client.Do(req)
		if err != nil {
			return ""
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		return string(b)
	}
	deadline := time.Now().Add(5 * time.Second)
	for call(HealthPath) != "ok" {
		if time.Now().After(deadline) {
			t.Fatal("plugin never became healthy")
		}
		time.Sleep(20 * time.Millisecond)
	}
	if got := call("/anything"); got != "u9" {
		t.Fatalf("handler got %q", got)
	}

	_ = syscall.Kill(os.Getpid(), syscall.SIGTERM)
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("Run returned %v", err)
		}
	case <-time.After(8 * time.Second):
		t.Fatal("Run did not return after SIGTERM")
	}
	select {
	case <-closed:
	default:
		t.Error("resources registered with OnClose were not closed")
	}
}
