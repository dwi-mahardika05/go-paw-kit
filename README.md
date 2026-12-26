# go-paw-kit

Helper Go bersama untuk service Paw. Modul: `gitlab.com/pawbytes/go-paw-kit`. Hanya pakai standard library.

| Paket | Isi |
|---|---|
| `lifecycle` | start/stop server dan resource, graceful shutdown |
| `breaker` | circuit breaker |
| `logger` | slog + redaksi password/token, logger per request |
| `telemetry` | metrics format Prometheus |
| `plugin` | kontrak plugin go-pawcore |
| `config` | `.env` + env bertipe, semua error dikumpulkan |
| `apperr` | error bisnis → status HTTP, penyebab internal tidak bocor |
| `httpx` | JSON masuk/keluar, server dengan timeout, `Register` ke lifecycle |
| `middleware` | request ID, access log, recover, security headers, CORS, rate limit, body limit |
| `security` | hash password (PBKDF2), token acak, nilai bertanda tangan + kedaluwarsa |
| `safehttp` | HTTP client anti-SSRF untuk URL dari user |
| `retry` | backoff + jitter |
| `health` | liveness dan readiness |
| `paginate` | `page` / `per_page` |

## Contoh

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

## OWASP Top 10 (2021)

Kit ini membantu, **bukan** jaminan aman.

| Risiko | Bantuan di kit | Tetap tugas service |
|---|---|---|
| A01 Access control | `plugin.Require` | cek kepemilikan data per user |
| A02 Kriptografi | `security` | TLS, simpan secret |
| A03 Injection | `httpx.Decode` (input ketat) | query selalu pakai parameter |
| A05 Misconfiguration | `SecureHeaders`, `CORS` tanpa wildcard, timeout | konfigurasi deploy |
| A07 Autentikasi | hash password, `RateLimit` | lockout, MFA, sesi |
| A09 Logging | `logger` (redaksi), `AccessLog` | alerting |
| A10 SSRF | `safehttp` | allowlist domain kalau bisa |

A04, A06 (jalankan `govulncheck ./...`) dan A08 tidak bisa diselesaikan oleh library.

## Publish

```bash
git init && git add . && git commit -m "go-paw-kit v0.1.0"
git remote add origin https://gitlab.com/pawbytes/go-paw-kit.git
git push -u origin HEAD
git tag v0.1.0 && git push origin v0.1.0
```

Kalau repo-nya private: `go env -w GOPRIVATE=gitlab.com/pawbytes` dan pastikan git sudah punya akses ke GitLab.

Modul lama `gitlab.com/pawbytes/kit` berganti nama, jadi project yang sudah memakainya (mis. go-pawcore) perlu ganti import.
