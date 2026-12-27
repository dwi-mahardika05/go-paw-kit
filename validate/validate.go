// Package validate collects field errors and returns them as one 400 response:
//
//	v := validate.New()
//	v.Required("name", in.Name)
//	v.Email("email", in.Email)
//	if err := v.Err(); err != nil { httpx.Error(w, r, err); return }
package validate

import (
	"fmt"
	"net/mail"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/dwi-mahardika05/go-paw-kit/apperr"
)

type Validator struct{ fields map[string]string }

func New() *Validator { return &Validator{fields: map[string]string{}} }

// Check records msg for field when ok is false. The first message per field wins.
func (v *Validator) Check(ok bool, field, msg string) {
	if _, seen := v.fields[field]; !ok && !seen {
		v.fields[field] = msg
	}
}

func (v *Validator) Required(field, s string) {
	v.Check(strings.TrimSpace(s) != "", field, "is required")
}

// Length counts characters, not bytes. max <= 0 means no upper limit.
func (v *Validator) Length(field, s string, min, max int) {
	n := utf8.RuneCountInString(s)
	v.Check(n >= min, field, fmt.Sprintf("must be at least %d characters", min))
	v.Check(max <= 0 || n <= max, field, fmt.Sprintf("must be at most %d characters", max))
}

// Email accepts a bare address only, not "Name <a@b.c>".
func (v *Validator) Email(field, s string) {
	a, err := mail.ParseAddress(s)
	v.Check(err == nil && a.Address == s && len(s) <= 254, field, "must be a valid email address")
}

func (v *Validator) OneOf(field, s string, allowed ...string) {
	v.Check(slices.Contains(allowed, s), field, "must be one of: "+strings.Join(allowed, ", "))
}

func (v *Validator) Between(field string, n, min, max int) {
	v.Check(n >= min && n <= max, field, fmt.Sprintf("must be between %d and %d", min, max))
}

// Err returns nil, or an *apperr.Error carrying every field message.
func (v *Validator) Err() error {
	if len(v.fields) == 0 {
		return nil
	}
	e := apperr.BadRequest("validation failed")
	e.Fields = v.fields
	return e
}
