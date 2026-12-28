// Package httpx has the small HTTP pieces every service repeats: JSON in and out, error
// responses and a server with safe timeouts that plugs into lifecycle.
package httpx

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"time"

	"github.com/dwi-mahardika05/go-paw-kit/apperr"
	"github.com/dwi-mahardika05/go-paw-kit/lifecycle"
	"github.com/dwi-mahardika05/go-paw-kit/logger"
)

// MaxBody is the largest JSON body Decode accepts.
const MaxBody = 1 << 20

func JSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

// Error writes {"code","message"}. Server errors are logged with their cause, which is never sent.
func Error(w http.ResponseWriter, r *http.Request, err error) {
	e := apperr.From(err)
	if e.Status >= 500 {
		logger.FromContext(r.Context()).Error("request failed", "error", e.Error())
	}
	body := map[string]any{"code": e.Code, "message": e.Message}
	if len(e.Fields) > 0 {
		body["fields"] = e.Fields
	}
	JSON(w, e.Status, body)
}

// Decode reads exactly one JSON value, rejecting unknown fields and oversized bodies.
func Decode(w http.ResponseWriter, r *http.Request, dst any) error {
	d := json.NewDecoder(http.MaxBytesReader(w, r.Body, MaxBody))
	d.DisallowUnknownFields()
	if err := d.Decode(dst); err != nil {
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			return apperr.TooLarge("request body too large")
		}
		return apperr.BadRequest("invalid JSON body").Wrap(err)
	}
	if err := d.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		return apperr.BadRequest("body must contain a single JSON value")
	}
	return nil
}

// NewServer returns a server with timeouts set. Raise WriteTimeout (or set 0) for streaming.
func NewServer(addr string, h http.Handler) *http.Server {
	return &http.Server{
		Addr: addr, Handler: h,
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       120 * time.Second,
		MaxHeaderBytes:    64 << 10,
	}
}

// Register hands srv to the lifecycle manager. It serves HTTPS when srv.TLSConfig is set (see
// package tlsx).
func Register(m *lifecycle.Manager, name string, srv *http.Server) {
	m.Server(name, func() error {
		serve := srv.ListenAndServe
		if srv.TLSConfig != nil {
			serve = func() error { return srv.ListenAndServeTLS("", "") }
		}
		if err := serve(); !errors.Is(err, http.ErrServerClosed) {
			return err
		}
		return nil
	}, func(ctx context.Context) error {
		err := srv.Shutdown(ctx)
		if err != nil {
			_ = srv.Close()
		}
		return err
	})
}
