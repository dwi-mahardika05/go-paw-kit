// Package health serves liveness and readiness endpoints.
package health

import (
	"context"
	"net/http"
	"time"

	"github.com/dwi-mahardika05/go-paw-kit/httpx"
	"github.com/dwi-mahardika05/go-paw-kit/logger"
)

type Check func(context.Context) error

// Live answers 200 while the process runs.
func Live() http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) { httpx.JSON(w, 200, map[string]string{"status": "ok"}) }
}

// Ready answers 200 only when ready() is true (pass lifecycle Manager.Ready) and every check
// passes. The response names no dependency; failures go to the log.
func Ready(ready func() bool, checks map[string]Check) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
		defer cancel()
		ok := ready == nil || ready()
		for name, check := range checks {
			if err := check(ctx); err != nil {
				ok = false
				logger.FromContext(ctx).Warn("readiness check failed", "check", name, "error", err.Error())
			}
		}
		if !ok {
			httpx.JSON(w, 503, map[string]string{"status": "unavailable"})
			return
		}
		httpx.JSON(w, 200, map[string]string{"status": "ok"})
	}
}
