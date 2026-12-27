// Package auth authenticates Bearer tokens and checks roles and permissions.
package auth

import (
	"context"
	"net/http"
	"slices"
	"strings"

	"github.com/dwi-mahardika05/go-paw-kit/apperr"
	"github.com/dwi-mahardika05/go-paw-kit/httpx"
	"github.com/dwi-mahardika05/go-paw-kit/jwt"
)

// Principal is the signed-in caller.
type Principal struct {
	Subject     string
	Roles       []string
	Permissions []string
}

func (p Principal) HasRole(r string) bool { return slices.Contains(p.Roles, r) }
func (p Principal) Can(perm string) bool  { return slices.Contains(p.Permissions, perm) }

// Authenticator turns a token into a Principal.
type Authenticator func(ctx context.Context, token string) (Principal, error)

// JWT authenticates with v. When load is nil, roles and permissions come from the token.
// Pass load to read them from the database instead, so revoking takes effect immediately.
func JWT(v *jwt.Verifier, load func(ctx context.Context, subject string) (Principal, error)) Authenticator {
	return func(ctx context.Context, token string) (Principal, error) {
		c, err := v.Verify(token)
		if err != nil || c.Subject == "" {
			return Principal{}, apperr.Unauthorized("invalid or expired token").Wrap(err)
		}
		if load != nil {
			return load(ctx, c.Subject)
		}
		return Principal{Subject: c.Subject, Roles: c.Roles, Permissions: c.Permissions}, nil
	}
}

type ctxKey struct{}

func NewContext(ctx context.Context, p Principal) context.Context {
	return context.WithValue(ctx, ctxKey{}, p)
}

func FromContext(ctx context.Context) (Principal, bool) {
	p, ok := ctx.Value(ctxKey{}).(Principal)
	return p, ok
}

// Bearer extracts the token from an Authorization header value.
func Bearer(header string) (string, bool) {
	scheme, token, ok := strings.Cut(header, " ")
	token = strings.TrimSpace(token)
	return token, ok && strings.EqualFold(scheme, "Bearer") && token != ""
}

// Middleware rejects requests without a valid token. Errors from the Authenticator that are
// not *apperr.Error (database down) answer 500, not 401.
func Middleware(a Authenticator) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			token, ok := Bearer(r.Header.Get("Authorization"))
			if !ok {
				w.Header().Set("WWW-Authenticate", "Bearer")
				httpx.Error(w, r, apperr.Unauthorized("authentication required"))
				return
			}
			p, err := a(r.Context(), token)
			if err != nil {
				httpx.Error(w, r, err)
				return
			}
			next.ServeHTTP(w, r.WithContext(NewContext(r.Context(), p)))
		})
	}
}

func require(allow func(Principal) bool) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			p, ok := FromContext(r.Context())
			switch {
			case !ok:
				httpx.Error(w, r, apperr.Unauthorized("authentication required"))
			case !allow(p):
				httpx.Error(w, r, apperr.Forbidden("permission denied"))
			default:
				next.ServeHTTP(w, r)
			}
		})
	}
}

// RequirePermission and RequireRole go after Middleware in the chain.
func RequirePermission(perm string) func(http.Handler) http.Handler {
	return require(func(p Principal) bool { return p.Can(perm) })
}

func RequireRole(role string) func(http.Handler) http.Handler {
	return require(func(p Principal) bool { return p.HasRole(role) })
}
