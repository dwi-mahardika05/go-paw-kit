package logger

import (
	"bytes"
	"context"
	"log/slog"
	"strings"
	"testing"
)

func TestContextAttrs(t *testing.T) {
	var out bytes.Buffer
	l := New(Config{Output: &out, ContextAttrs: func(context.Context) []slog.Attr {
		return []slog.Attr{slog.String("trace.id", "abc")}
	}})
	l.With("k", "v").InfoContext(context.Background(), "hi", "password", "p4ss")
	for _, want := range []string{`"trace.id":"abc"`, `"k":"v"`, `[REDACTED]`} {
		if !strings.Contains(out.String(), want) {
			t.Fatalf("missing %s in %s", want, out.String())
		}
	}
}
