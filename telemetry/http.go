package telemetry

import (
	"fmt"
	"io"
	"net/http"
	"sort"
	"time"
)

type httpKey struct{ method, route, code string }

type routeKey struct{ method, route string }

type httpStats struct {
	calls     map[httpKey]uint64
	durations map[routeKey]*histogram
}

// ObserveHTTP records one finished request. route must be a pattern ("/users/{id}"), never a
// raw path: every distinct value becomes its own time series.
func (r *Registry) ObserveHTTP(method, route string, status int, d time.Duration) {
	switch method {
	case http.MethodGet, http.MethodHead, http.MethodPost, http.MethodPut, http.MethodPatch,
		http.MethodDelete, http.MethodOptions:
	default:
		method = "other" // clients choose the method, so it must not create series
	}
	sec := d.Seconds()
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.http.calls == nil {
		r.http = httpStats{calls: map[httpKey]uint64{}, durations: map[routeKey]*histogram{}}
	}
	r.http.calls[httpKey{method, route, fmt.Sprint(status)}]++
	k := routeKey{method, route}
	h := r.http.durations[k]
	if h == nil {
		h = &histogram{counts: make([]uint64, len(buckets)+1)}
		r.http.durations[k] = h
	}
	h.counts[sort.SearchFloat64s(buckets, sec)]++
	h.sum += sec
	h.n++
}

// writeHTTP must be called with r.mu held.
func (r *Registry) writeHTTP(w io.Writer) {
	if len(r.http.calls) == 0 {
		return
	}
	reqs, dur := r.Name("http_requests_total"), r.Name("http_request_duration_seconds")

	lines := make([]string, 0, len(r.http.calls))
	for k, n := range r.http.calls {
		lines = append(lines, fmt.Sprintf("%s{method=\"%s\",route=\"%s\",code=\"%s\"} %d\n",
			reqs, k.method, esc(k.route), k.code, n))
	}
	sort.Strings(lines)
	fmt.Fprintf(w, "# HELP %s Finished HTTP requests.\n# TYPE %s counter\n", reqs, reqs)
	for _, l := range lines {
		io.WriteString(w, l)
	}

	keys := make([]routeKey, 0, len(r.http.durations))
	for k := range r.http.durations {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool {
		if keys[i].route != keys[j].route {
			return keys[i].route < keys[j].route
		}
		return keys[i].method < keys[j].method
	})
	fmt.Fprintf(w, "# HELP %s HTTP request latency.\n# TYPE %s histogram\n", dur, dur)
	for _, k := range keys {
		h := r.http.durations[k]
		labels := fmt.Sprintf("method=\"%s\",route=\"%s\"", k.method, esc(k.route))
		var cum uint64
		for i, le := range buckets {
			cum += h.counts[i]
			fmt.Fprintf(w, "%s_bucket{%s,le=\"%g\"} %d\n", dur, labels, le, cum)
		}
		fmt.Fprintf(w, "%s_bucket{%s,le=\"+Inf\"} %d\n", dur, labels, h.n)
		fmt.Fprintf(w, "%s_sum{%s} %g\n%s_count{%s} %d\n", dur, labels, h.sum, dur, labels, h.n)
	}
}

type statusWriter struct {
	http.ResponseWriter
	status int
}

func (w *statusWriter) WriteHeader(s int) {
	if w.status == 0 && s >= 200 {
		w.status = s
	}
	w.ResponseWriter.WriteHeader(s)
}

func (w *statusWriter) Write(b []byte) (int, error) {
	if w.status == 0 {
		w.status = http.StatusOK
	}
	return w.ResponseWriter.Write(b)
}

func (w *statusWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }
func (w *statusWriter) Flush()                      { _ = http.NewResponseController(w.ResponseWriter).Flush() }

// HTTP returns middleware that records every request in reg. route returns the matched pattern
// after the handler ran; nil uses http.Request.Pattern (set by http.ServeMux). An empty route is
// counted as "unmatched".
func HTTP(reg *Registry, route func(*http.Request) string) func(http.Handler) http.Handler {
	if route == nil {
		route = func(r *http.Request) string { return r.Pattern }
	}
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			start, sw, done := time.Now(), &statusWriter{ResponseWriter: w}, false
			defer func() {
				status := sw.status
				if status == 0 {
					status = http.StatusOK
					if !done { // the handler panicked before answering
						status = http.StatusInternalServerError
					}
				}
				name := route(r)
				if name == "" {
					name = "unmatched"
				}
				reg.ObserveHTTP(r.Method, name, status, time.Since(start))
			}()
			next.ServeHTTP(sw, r)
			done = true
		})
	}
}
