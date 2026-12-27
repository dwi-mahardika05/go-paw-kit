// Package plugin is the contract between go-pawcore (the host) and a plugin, in one place so both
// sides import the same names. A plugin is a separate program that the host starts, supervises and
// reaches over a unix socket; the host does login and permission checks and tells the plugin who is
// calling through headers.
//
// A plugin's main is usually:
//
//	func main() {
//		err := plugin.Run(func(m *lifecycle.Manager) (http.Handler, error) {
//			db, err := sql.Open("pgx", plugin.DatabaseURL())
//			if err != nil {
//				return nil, err
//			}
//			m.OnClose("database", func(context.Context) error { return db.Close() })
//			mux := http.NewServeMux()
//			mux.HandleFunc("GET /notes", list(db))
//			return mux, nil
//		})
//		if err != nil {
//			log.Fatal(err)
//		}
//	}
//
// Paths reaching the handler have no /api/v1/plugins/<name> prefix: the plugin sees "/notes".
package plugin

import (
	"context"
	"crypto/subtle"
	"errors"
	"log"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/dwi-mahardika05/go-paw-kit/lifecycle"
	"github.com/dwi-mahardika05/go-paw-kit/logger"
)

// Environment the host gives a plugin. Nothing else of the host's environment is passed on.
const (
	EnvName        = "PAWCORE_PLUGIN_NAME"
	EnvVersion     = "PAWCORE_PLUGIN_VERSION"
	EnvSocket      = "PAWCORE_PLUGIN_SOCKET"  // unix socket to listen on
	EnvToken       = "PAWCORE_INTERNAL_TOKEN" // every request from the host carries it in HeaderToken
	EnvData        = "PAWCORE_PLUGIN_DATA"    // private folder that survives restarts and upgrades
	EnvDatabaseURL = "DATABASE_URL"
)

// Headers the host sets on every request. The host removes any X-Pawcore-* header that came from
// the browser first, so a plugin can trust these.
const (
	HeaderToken       = "X-Pawcore-Token"
	HeaderUserID      = "X-Pawcore-User-Id"
	HeaderEmail       = "X-Pawcore-User-Email"
	HeaderRoles       = "X-Pawcore-Roles"       // comma separated
	HeaderPermissions = "X-Pawcore-Permissions" // comma separated
	HeaderClientIP    = "X-Pawcore-Client-Ip"
	HeaderRequestID   = "X-Request-Id"
)

// HealthPath is answered by Run itself. The host polls it to learn that the plugin is up.
const HealthPath = "/healthz"

// Caller is the signed-in user, as verified by the host. The plugin never sees the JWT.
type Caller struct {
	UserID, Email, ClientIP, RequestID string
	Roles, Permissions                 []string
}

// Can reports whether the caller holds the permission, e.g. "notes:write".
func (c Caller) Can(permission string) bool {
	for _, p := range c.Permissions {
		if p == permission {
			return true
		}
	}
	return false
}

// CallerFrom reads the identity headers of r.
func CallerFrom(r *http.Request) Caller {
	split := func(s string) []string {
		if s == "" {
			return nil
		}
		return strings.Split(s, ",")
	}
	h := r.Header
	return Caller{
		UserID: h.Get(HeaderUserID), Email: h.Get(HeaderEmail), ClientIP: h.Get(HeaderClientIP),
		RequestID: h.Get(HeaderRequestID),
		Roles:     split(h.Get(HeaderRoles)), Permissions: split(h.Get(HeaderPermissions)),
	}
}

// Require wraps h so it answers 403 unless the caller holds the permission. The host already
// enforced the plugin's access_permission; use this for the finer ones.
func Require(permission string, h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !CallerFrom(r).Can(permission) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusForbidden)
			_, _ = w.Write([]byte(`{"code":"forbidden","message":"permission denied"}`))
			return
		}
		h(w, r)
	}
}

// DatabaseURL is the host's database. All plugins share one schema, so start every table name with
// the plugin's name (notes_items).
func DatabaseURL() string { return os.Getenv(EnvDatabaseURL) }

// DataDir is a private folder for files that must survive restarts and upgrades.
func DataDir() string { return os.Getenv(EnvData) }

// Name is the plugin's name from its manifest.
func Name() string { return os.Getenv(EnvName) }

// Run is the whole life of a plugin. setup opens what the plugin needs (register cleanups with
// m.OnClose) and returns the handler. Run then listens on the host's socket and serves until
// SIGTERM, shutting down in the order of lifecycle.Run: stop serving, then close resources.
//
// It also sets up logging the way the host expects: JSON lines on stdout (levels and attributes
// survive), the request-scoped logger in each request's context (logger.FromContext(r.Context())
// carries request_id and user_id), and the standard log package on stdout too.
func Run(setup func(m *lifecycle.Manager) (http.Handler, error)) error {
	sock, token := os.Getenv(EnvSocket), os.Getenv(EnvToken)
	if sock == "" || token == "" {
		return errors.New("plugin: not started by go-pawcore (" + EnvSocket + " / " + EnvToken + " missing)")
	}
	l := logger.New(logger.Config{Service: "plugin:" + Name(), Format: "json", Output: os.Stdout})
	slog.SetDefault(l)
	log.SetFlags(0)
	log.SetOutput(os.Stdout) // lifecycle logs through the standard log package

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, os.Interrupt)
	defer stop()

	// The host gives a plugin 8s after SIGTERM before SIGKILL; stay inside it.
	return lifecycle.Run(ctx, lifecycle.Options{ShutdownTimeout: 6 * time.Second}, func(m *lifecycle.Manager) error {
		h, err := setup(m)
		if err != nil {
			return err
		}
		_ = os.Remove(sock)
		ln, err := net.Listen("unix", sock)
		if err != nil {
			return err
		}
		_ = os.Chmod(sock, 0o600)

		srv := &http.Server{Handler: guard(token, h), ReadHeaderTimeout: 10 * time.Second}
		m.Server("http", func() error {
			if err := srv.Serve(ln); !errors.Is(err, http.ErrServerClosed) {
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
		return nil
	})
}

// guard refuses requests without the host's token, answers the health check, and puts a logger
// that carries request_id and user_id into the request's context.
func guard(token string, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if subtle.ConstantTimeCompare([]byte(r.Header.Get(HeaderToken)), []byte(token)) != 1 {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		if r.URL.Path == HealthPath {
			_, _ = w.Write([]byte("ok"))
			return
		}
		c := CallerFrom(r)
		ctx := logger.With(r.Context(), "request_id", c.RequestID, "user_id", c.UserID)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}
