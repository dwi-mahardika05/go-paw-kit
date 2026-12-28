// Package telemetry is a tiny, dependency-free metrics registry that serves the Prometheus
// text exposition format. It covers RPC and HTTP counts, latency and custom gauges;
// traces live in the separate tracing module; swap it for the Prometheus client library if you outgrow it.
package telemetry

import (
	"fmt"
	"io"
	"net/http"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
)

var buckets = []float64{0.005, 0.01, 0.025, 0.05, 0.1, 0.25, 0.5, 1, 2.5, 5, 10}

type callKey struct{ method, code string }

type histogram struct {
	counts []uint64 // per bucket (not cumulative); the last slot is +Inf
	sum    float64
	n      uint64
}

// Registry is safe for concurrent use.
type Registry struct {
	mu         sync.Mutex
	calls      map[callKey]uint64
	durations  map[string]*histogram
	collectors []func(w io.Writer)
	app        string
	http       httpStats
}

var invalidChars = regexp.MustCompile(`[^a-z0-9_]`)

func New(appName string) *Registry {
	app := invalidChars.ReplaceAllString(strings.ToLower(appName), "_")
	if app == "" {
		app = "app"
	}
	if app[0] >= '0' && app[0] <= '9' {
		app = "_" + app
	}
	return &Registry{calls: map[callKey]uint64{}, durations: map[string]*histogram{}, app: app}
}

// Name returns the full metric name for a suffix, for collectors that write their own lines:
// reg.Name("db_connections_open") -> "user_svc_db_connections_open".
func (r *Registry) Name(suffix string) string { return r.app + "_" + suffix }

// ObserveRPC records one finished call.
func (r *Registry) ObserveRPC(method, code string, d time.Duration) {
	sec := d.Seconds()
	r.mu.Lock()
	defer r.mu.Unlock()
	r.calls[callKey{method, code}]++
	h := r.durations[method]
	if h == nil {
		h = &histogram{counts: make([]uint64, len(buckets)+1)}
		r.durations[method] = h
	}
	i := sort.SearchFloat64s(buckets, sec) // first bucket whose upper bound >= sec
	h.counts[i]++
	h.sum += sec
	h.n++
}

// AddCollector registers a function that writes extra metric lines (for example pool gauges)
// each time /metrics is scraped.
func (r *Registry) AddCollector(fn func(w io.Writer)) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.collectors = append(r.collectors, fn)
}

func esc(s string) string {
	return strings.NewReplacer(`\`, `\\`, `"`, `\"`, "\n", `\n`).Replace(s)
}

// ServeHTTP writes all metrics in Prometheus text format.
func (r *Registry) ServeHTTP(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "text/plain; version=0.0.4; charset=utf-8")
	r.mu.Lock()
	keys := make([]callKey, 0, len(r.calls))
	for k := range r.calls {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool {
		if keys[i].method != keys[j].method {
			return keys[i].method < keys[j].method
		}
		return keys[i].code < keys[j].code
	})
	reqs, dur := r.Name("rpc_requests_total"), r.Name("rpc_duration_seconds")
	fmt.Fprintf(w, "# HELP %s Finished gRPC calls by method and status code.\n", reqs)
	fmt.Fprintf(w, "# TYPE %s counter\n", reqs)
	for _, k := range keys {
		fmt.Fprintf(w, "%s{method=\"%s\",code=\"%s\"} %d\n", reqs, esc(k.method), esc(k.code), r.calls[k])
	}

	methods := make([]string, 0, len(r.durations))
	for m := range r.durations {
		methods = append(methods, m)
	}
	sort.Strings(methods)
	fmt.Fprintf(w, "# HELP %s gRPC call latency.\n", dur)
	fmt.Fprintf(w, "# TYPE %s histogram\n", dur)
	for _, m := range methods {
		h := r.durations[m]
		var cum uint64
		for i, le := range buckets {
			cum += h.counts[i]
			fmt.Fprintf(w, "%s_bucket{method=\"%s\",le=\"%g\"} %d\n", dur, esc(m), le, cum)
		}
		fmt.Fprintf(w, "%s_bucket{method=\"%s\",le=\"+Inf\"} %d\n", dur, esc(m), h.n)
		fmt.Fprintf(w, "%s_sum{method=\"%s\"} %g\n", dur, esc(m), h.sum)
		fmt.Fprintf(w, "%s_count{method=\"%s\"} %d\n", dur, esc(m), h.n)
	}
	r.writeHTTP(w)
	collectors := append([]func(io.Writer){}, r.collectors...)
	r.mu.Unlock()
	for _, c := range collectors {
		c(w)
	}
}
