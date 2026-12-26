package jwt

import (
	"crypto/ed25519"
	"errors"
	"strings"
	"testing"
	"time"
)

func TestHS256(t *testing.T) {
	s, v, err := NewHS256([]byte(strings.Repeat("k", 32)))
	if err != nil {
		t.Fatal(err)
	}
	v.Issuer = "me"
	tok, _ := s.Sign(Claims{Subject: "u1", Issuer: "me"}, time.Minute)
	if c, err := v.Verify(tok); err != nil || c.Subject != "u1" {
		t.Fatal(c, err)
	}
	old, _ := s.Sign(Claims{Issuer: "me"}, -time.Minute)
	if _, err := v.Verify(old); !errors.Is(err, ErrExpired) {
		t.Fatal(err)
	}
	wrongIss, _ := s.Sign(Claims{Issuer: "x"}, time.Minute)
	aud, _ := s.Sign(Claims{Issuer: "me", Audience: Audience{"other"}}, time.Minute)
	none := b64.EncodeToString([]byte(`{"alg":"none"}`)) + "." + strings.Split(tok, ".")[1] + "."
	for _, bad := range []string{"", "a.b.c", none, tok + "x", wrongIss, aud} {
		if _, err := v.Verify(bad); err == nil {
			t.Error("accepted", bad)
		}
	}
	if _, _, err := NewHS256([]byte("short")); err == nil {
		t.Error("short secret accepted")
	}
}

func TestEdDSAAndAlgorithmPinning(t *testing.T) {
	pub, priv, _ := ed25519.GenerateKey(nil)
	s, _ := NewEdDSASigner(priv)
	v, _ := NewEdDSAVerifier(pub)
	tok, _ := s.Sign(Claims{Subject: "u"}, time.Minute)
	if _, err := v.Verify(tok); err != nil {
		t.Fatal(err)
	}
	// A token signed with the public key as an HMAC secret must not pass.
	hs, _, _ := NewHS256(pub)
	forged, _ := hs.Sign(Claims{Subject: "u"}, time.Minute)
	if _, err := v.Verify(forged); err == nil {
		t.Fatal("algorithm confusion")
	}
}
