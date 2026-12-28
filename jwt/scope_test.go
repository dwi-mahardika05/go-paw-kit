package jwt

import (
	"testing"
	"time"
)

func TestScope(t *testing.T) {
	s, v, err := NewHS256([]byte("0123456789012345678901234567890123456789"))
	if err != nil {
		t.Fatal(err)
	}
	tok, err := s.Sign(Claims{Scope: "object:read  object:write"}, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	c, err := v.Verify(tok)
	if err != nil || len(c.Scopes()) != 2 {
		t.Fatalf("%v %v", c.Scopes(), err)
	}
}
