package validate

import (
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/dwi-mahardika05/go-paw-kit/httpx"
)

func TestValidator(t *testing.T) {
	v := New()
	v.Required("name", " ")
	v.Email("email", "Budi <b@x.id>")
	v.Length("pin", "é1", 2, 4)
	v.OneOf("role", "root", "admin", "user")
	v.Between("age", 5, 1, 10)
	w := httptest.NewRecorder()
	httpx.Error(w, httptest.NewRequest("POST", "/", nil), v.Err())
	body := w.Body.String()
	if w.Code != 400 || !strings.Contains(body, `"email"`) || !strings.Contains(body, `"role"`) || strings.Contains(body, `"pin"`) {
		t.Fatal(w.Code, body)
	}
	if New().Err() != nil {
		t.Fatal("empty validator")
	}
}
