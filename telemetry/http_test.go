package telemetry

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestHTTPMetrics(t *testing.T) {
	reg := New("svc")
	mux := http.NewServeMux()
	mux.HandleFunc("GET /users/{id}", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(204) })
	h := HTTP(reg, nil)(mux)
	for _, path := range []string{"/users/1", "/users/2", "/nope"} {
		h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", path, nil))
	}
	w := httptest.NewRecorder()
	reg.ServeHTTP(w, httptest.NewRequest("GET", "/metrics", nil))
	for _, want := range []string{
		`svc_http_requests_total{method="GET",route="GET /users/{id}",code="204"} 2`,
		`svc_http_requests_total{method="GET",route="unmatched",code="404"} 1`,
		`svc_http_request_duration_seconds_count{method="GET",route="GET /users/{id}"} 2`,
	} {
		if !strings.Contains(w.Body.String(), want) {
			t.Fatalf("missing %s in\n%s", want, w.Body.String())
		}
	}
}
