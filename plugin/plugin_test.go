package plugin

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestGuardAndCaller(t *testing.T) {
	var got Caller
	h := guard("tok", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { got = CallerFrom(r) }))

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "/x", nil))
	if rec.Code != http.StatusForbidden {
		t.Fatalf("no token: want 403, got %d", rec.Code)
	}

	req := httptest.NewRequest("GET", HealthPath, nil)
	req.Header.Set(HeaderToken, "tok")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != 200 || rec.Body.String() != "ok" {
		t.Fatalf("health: %d %q", rec.Code, rec.Body.String())
	}

	req = httptest.NewRequest("GET", "/x", nil)
	req.Header.Set(HeaderToken, "tok")
	req.Header.Set(HeaderUserID, "u1")
	req.Header.Set(HeaderPermissions, "a:read,a:write")
	h.ServeHTTP(httptest.NewRecorder(), req)
	if got.UserID != "u1" || !got.Can("a:write") || got.Can("a:delete") {
		t.Fatalf("caller: %+v", got)
	}

	rec = httptest.NewRecorder()
	Require("a:delete", func(http.ResponseWriter, *http.Request) { t.Error("must not run") })(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Errorf("Require: want 403, got %d", rec.Code)
	}
}
