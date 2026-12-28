// Package logger builds the process logger (log/slog) and carries a request-scoped logger in
// the context, so any code that has a ctx logs with the same request id and user id.
package logger

import (
	"context"
	"io"
	"log/slog"
	"os"
	"strings"
)

// Config selects how log lines look.
type Config struct {
	Service string    // added to every line as "service"
	Level   string    // debug, info, warn or error (default info)
	Format  string    // "json" (default) or "text"
	Output  io.Writer // default os.Stderr
	// ContextAttrs adds attributes taken from the context of each record, for example a trace
	// id. It only sees the context of the *Context methods (InfoContext, ErrorContext, ...).
	ContextAttrs func(context.Context) []slog.Attr
}

// New builds a logger. Attributes whose key looks sensitive (password, secret, token,
// authorization, cookie, ...) are replaced by [REDACTED], so a careless
// logger.Info("x", "password", pw) cannot leak.
func New(c Config) *slog.Logger {
	var lvl slog.Level
	if err := lvl.UnmarshalText([]byte(c.Level)); err != nil {
		lvl = slog.LevelInfo
	}
	out := c.Output
	if out == nil {
		out = os.Stderr
	}
	opts := &slog.HandlerOptions{Level: lvl, ReplaceAttr: redact}
	var h slog.Handler = slog.NewJSONHandler(out, opts)
	if strings.EqualFold(c.Format, "text") {
		h = slog.NewTextHandler(out, opts)
	}
	if c.ContextAttrs != nil {
		h = contextHandler{h, c.ContextAttrs}
	}
	l := slog.New(h)
	if c.Service != "" {
		l = l.With("service", c.Service)
	}
	return l
}

type contextHandler struct {
	slog.Handler
	attrs func(context.Context) []slog.Attr
}

func (h contextHandler) Handle(ctx context.Context, r slog.Record) error {
	if extra := h.attrs(ctx); len(extra) > 0 {
		r = r.Clone()
		r.AddAttrs(extra...)
	}
	return h.Handler.Handle(ctx, r)
}

func (h contextHandler) WithAttrs(a []slog.Attr) slog.Handler {
	return contextHandler{h.Handler.WithAttrs(a), h.attrs}
}

func (h contextHandler) WithGroup(n string) slog.Handler {
	return contextHandler{h.Handler.WithGroup(n), h.attrs}
}

var sensitiveExact = map[string]bool{
	"authorization": true, "cookie": true, "set-cookie": true, "api_key": true, "apikey": true,
	"passwd": true, "pwd": true,
}

// sensitiveSuffix matches password, new_password, access_token, client_secret, ... but not
// counters such as "tokens_deleted".
var sensitiveSuffix = []string{"password", "secret", "token"}

func redact(_ []string, a slog.Attr) slog.Attr {
	k := strings.ToLower(a.Key)
	if sensitiveExact[k] {
		return slog.String(a.Key, "[REDACTED]")
	}
	for _, s := range sensitiveSuffix {
		if strings.HasSuffix(k, s) {
			return slog.String(a.Key, "[REDACTED]")
		}
	}
	return a
}

type ctxKey struct{}

// NewContext returns ctx carrying l.
func NewContext(ctx context.Context, l *slog.Logger) context.Context {
	return context.WithValue(ctx, ctxKey{}, l)
}

// FromContext returns the logger stored in ctx, or slog.Default() when there is none, so it is
// always safe to call (including in tests).
func FromContext(ctx context.Context) *slog.Logger {
	if l, ok := ctx.Value(ctxKey{}).(*slog.Logger); ok && l != nil {
		return l
	}
	return slog.Default()
}

// With returns a ctx whose logger has the extra attributes, e.g.
// ctx = logger.With(ctx, "request_id", id).
func With(ctx context.Context, args ...any) context.Context {
	return NewContext(ctx, FromContext(ctx).With(args...))
}
