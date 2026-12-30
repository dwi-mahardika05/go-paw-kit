# go-paw-kit

Shared Go helpers for Paw services. Module: `github.com/dwi-mahardika05/go-paw-kit` (mirror of `gitlab.com/pawbytes/go-paw-kit`). The core module uses the standard library only.

| Package | Contents |
|---|---|
| `lifecycle` | start/stop servers and resources, graceful shutdown |
| `breaker` | circuit breaker |
| `logger` | slog with password/token redaction, request logger, attributes from context |
| `telemetry` | Prometheus text metrics for RPC and HTTP |
| `plugin` | go-pawcore plugin contract |
| `config` | `.env` + typed env, all errors collected |
| `apperr` | business errors to HTTP status, internal causes not leaked |
| `httpx` | JSON in/out, server with timeouts, `Register` with the lifecycle (HTTP or HTTPS) |
| `middleware` | request ID, access log, recover, security headers, CORS, rate limit, body limit |
| `security` | password hashing (PBKDF2), random tokens, signed expiring values |
| `tlsx` | reloading server certificate, client config for a private CA |
| `safehttp` | HTTP client that resists SSRF, for user-supplied URLs |
| `retry` | backoff with jitter |
| `health` | liveness and readiness |
| `paginate` | `page` / `per_page` |
| `jwt` | sign/verify HS256 and EdDSA |
| `auth` | Bearer token, role and permission checks |
| `cors` | CORS with an allowlist |
| `idempotency` | `Idempotency-Key` header (the in-memory store suits one instance only) |
| `worker` | worker pool and periodic jobs |
| `concurrency` | bounded `ForEach`/`Map`, `KeyedMutex`, `SingleFlight` |
| `cache` | Get/Set/Delete interface, in memory |
| `db` | pool, reader/writer, `WithTx`, error mapping |
| `validate` | per-field validation |

Separate modules (with their own dependencies):

| Module | Contents |
|---|---|
| `cache/redis` | cache on Redis |
| `grpcx` | gRPC server: recovery, logging, health, auth |
| `tracing` | OpenTelemetry traces over OTLP/HTTP |

## Requirements

Go **1.26.11 or newer** (see `go.mod`; check with `go version`). This is a library, so it is compiled
together with the service that imports it.

## Example
```go
log := logger.New(logger.Config{Service: "orders"})
slog.SetDefault(log)

mux := http.NewServeMux()
mux.HandleFunc("GET /healthz", health.Live())
h := middleware.Chain(mux, middleware.RequestID, middleware.AccessLog,
    middleware.Recover, middleware.SecureHeaders, middleware.RateLimit(10, 20))

err := lifecycle.Run(ctx, lifecycle.Options{}, func(m *lifecycle.Manager) error {
    httpx.Register(m, "http", httpx.NewServer(":8080", h))
    return nil
})
```

## Metrics and traces

```go
shutdown, err := tracing.Setup(ctx, tracing.Config{Service: "orders", Env: "production"})
log := logger.New(logger.Config{Service: "orders", ContextAttrs: tracing.LogAttrs})
reg := telemetry.New("orders")

mux.Handle("GET /metrics", reg) // keep this off the public internet
h := tracing.Middleware(telemetry.HTTP(reg, nil)(mux))
client := &http.Client{Transport: tracing.Transport(nil)}
// on exit: shutdown(ctx)
```

Traces are sent only when `OTEL_EXPORTER_OTLP_ENDPOINT` is set, for example `http://collector:4318`.

## OWASP Top 10 (2021)

The kit helps, it does **not** guarantee security.

| Risk | Help in the kit | Still the service's job |
|---|---|---|
| A01 Access control | `plugin.Require` | check data ownership per user |
| A02 Cryptography | `security`, `tlsx` | use TLS, store secrets safely |
| A03 Injection | `httpx.Decode` (strict input) | always parameterise queries |
| A05 Misconfiguration | `SecureHeaders`, `CORS` without wildcard, timeouts | deployment settings |
| A07 Authentication | password hashing, `RateLimit` | lockout, MFA, sessions |
| A09 Logging | `logger` (redaction), `AccessLog` | alerting |
| A10 SSRF | `safehttp` | allowlist domains where possible |

A04, A06 (run `govulncheck ./...`) and A08 cannot be solved by a library.

## Separate modules

Run `go mod tidy` once in `cache/redis`, `grpcx` and `tracing` (creates `go.sum`) and commit the result.
`go test ./...` at the root does not test them, so run it inside each folder. The Redis test needs a
server: `REDIS_ADDR=localhost:6379 go test ./...`.

## Release

Tag the core and each changed module:

```bash
git push origin HEAD
git tag v0.4.0 && git tag tracing/v0.4.0 && git push origin v0.4.0 tracing/v0.4.0
```

If the repository is private: `go env -w GOPRIVATE=github.com/dwi-mahardika05/go-paw-kit` (mirror of `gitlab.com/pawbytes/go-paw-kit`; legacy imports from `gitlab.com/pawbytes/kit` / `gitlab.com/pawbytes/go-paw-kit` should be updated to `github.com/dwi-mahardika05/go-paw-kit`).