package tracing

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
)

func TestExportsSpans(t *testing.T) {
	var mu sync.Mutex
	var got []byte
	collector := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		mu.Lock()
		defer mu.Unlock()
		if r.URL.Path == "/v1/traces" {
			got = append(got, b...)
		}
	}))
	defer collector.Close()
	t.Setenv("OTEL_EXPORTER_OTLP_ENDPOINT", collector.URL)

	shutdown, err := Setup(context.Background(), Config{Service: "kit-test", Env: "test"})
	if err != nil {
		t.Fatal(err)
	}
	var attrs int
	h := Middleware(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/things" {
			attrs = len(LogAttrs(r.Context()))
		}
	}))
	h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/things?token=s3cr3t", nil))
	h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/healthz", nil))
	if err := shutdown(context.Background()); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	defer mu.Unlock()
	if attrs != 2 || !bytes.Contains(got, []byte("kit-test")) || !bytes.Contains(got, []byte("/things")) {
		t.Fatalf("attrs=%d, export=%q", attrs, got)
	}
	if bytes.Contains(got, []byte("s3cr3t")) {
		t.Fatal("query strings carry tokens and must not be exported")
	}
	if bytes.Contains(got, []byte("/healthz")) {
		t.Fatal("probes must not be traced")
	}
}

func TestOffByDefault(t *testing.T) {
	t.Setenv("OTEL_EXPORTER_OTLP_ENDPOINT", "")
	t.Setenv("OTEL_EXPORTER_OTLP_TRACES_ENDPOINT", "")
	if Enabled() || Transport(nil) != http.DefaultTransport {
		t.Fatal("tracing must be off")
	}
}
