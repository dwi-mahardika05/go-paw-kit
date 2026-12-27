//go:build unix

package plugin

import (
	"context"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"github.com/dwi-mahardika05/go-paw-kit/lifecycle"
)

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
