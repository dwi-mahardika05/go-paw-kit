// Package tracing sends OpenTelemetry traces over OTLP/HTTP. It is a separate module so the core
// kit stays free of dependencies.
//
// Tracing is off until OTEL_EXPORTER_OTLP_ENDPOINT (or ..._TRACES_ENDPOINT) is set, and then every
// function here follows the standard OTEL_* environment variables (headers, sampler, resource
// attributes). OTEL_SDK_DISABLED=true turns it off again.
package tracing

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"slices"
	"strings"

	"go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracehttp"
	"go.opentelemetry.io/otel/propagation"
	"go.opentelemetry.io/otel/sdk/resource"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/trace"
)

// Config describes this service in the traces.
type Config struct {
	Service string       // service.name; OTEL_SERVICE_NAME wins
	Env     string       // deployment.environment.name
	Version string       // service.version
	Log     *slog.Logger // export errors go here (default slog.Default())
}

// Enabled reports whether the environment asks for tracing.
func Enabled() bool {
	if strings.EqualFold(os.Getenv("OTEL_SDK_DISABLED"), "true") {
		return false
	}
	return os.Getenv("OTEL_EXPORTER_OTLP_ENDPOINT") != "" || os.Getenv("OTEL_EXPORTER_OTLP_TRACES_ENDPOINT") != ""
}

// Setup installs the global tracer provider and the W3C propagator. Call shutdown on exit (it
// flushes pending spans). When tracing is not enabled it does nothing.
func Setup(ctx context.Context, c Config) (shutdown func(context.Context) error, err error) {
	nop := func(context.Context) error { return nil }
	if !Enabled() {
		return nop, nil
	}
	log := c.Log
	if log == nil {
		log = slog.Default()
	}
	exp, err := otlptracehttp.New(ctx) // does not connect yet: a missing collector is not fatal
	if err != nil {
		return nop, fmt.Errorf("otlp exporter: %w", err)
	}
	var attrs []attribute.KeyValue
	for k, v := range map[string]string{
		"service.name": c.Service, "service.version": c.Version, "deployment.environment.name": c.Env,
	} {
		if v != "" {
			attrs = append(attrs, attribute.String(k, v))
		}
	}
	res, err := resource.New(ctx, resource.WithTelemetrySDK(), resource.WithAttributes(attrs...), resource.WithFromEnv())
	if err != nil {
		return nop, fmt.Errorf("resource: %w", err)
	}
	tp := sdktrace.NewTracerProvider(sdktrace.WithBatcher(exp), sdktrace.WithResource(res))
	otel.SetTracerProvider(tp)
	otel.SetTextMapPropagator(propagation.NewCompositeTextMapPropagator(propagation.TraceContext{}, propagation.Baggage{}))
	otel.SetErrorHandler(otel.ErrorHandlerFunc(func(err error) { log.Warn("tracing", "error", err) }))
	return tp.Shutdown, nil
}

var probes = []string{"/healthz", "/livez", "/readyz", "/hc", "/metrics"}

// Middleware starts a span for every request except health and metrics probes. Put it outermost.
// Call it after Setup; when tracing is off it returns next unchanged.
//
// The span is named after the method. Routers that know the pattern can rename it in the handler:
// trace.SpanFromContext(ctx).SetName(pattern).
func Middleware(next http.Handler) http.Handler {
	if !Enabled() {
		return next
	}
	return otelhttp.NewHandler(next, "http",
		otelhttp.WithSpanNameFormatter(func(_ string, r *http.Request) string { return r.Method }),
		otelhttp.WithFilter(func(r *http.Request) bool { return !slices.Contains(probes, r.URL.Path) }),
	)
}

// Transport traces outgoing requests and passes the trace to the next service. nil means
// http.DefaultTransport.
func Transport(base http.RoundTripper) http.RoundTripper {
	if base == nil {
		base = http.DefaultTransport
	}
	if !Enabled() {
		return base
	}
	return otelhttp.NewTransport(base)
}

// LogAttrs returns trace.id and span.id of the current span. Use it as logger.Config.ContextAttrs.
func LogAttrs(ctx context.Context) []slog.Attr {
	sc := trace.SpanContextFromContext(ctx)
	if !sc.IsValid() {
		return nil
	}
	return []slog.Attr{slog.String("trace.id", sc.TraceID().String()), slog.String("span.id", sc.SpanID().String())}
}
