// Package jwt signs and verifies JSON Web Tokens with HS256 or EdDSA (Ed25519). A Verifier
// accepts exactly one algorithm, so a token cannot choose how it is checked.
package jwt

import (
	"crypto/ed25519"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"
)

var (
	ErrInvalid = errors.New("jwt: invalid token")
	ErrExpired = errors.New("jwt: token expired")
)

const (
	minSecret = 32
	maxToken  = 8 << 10
)

var b64 = base64.RawURLEncoding

// Claims are the registered claims plus roles and permissions.
type Claims struct {
	Subject     string   `json:"sub,omitempty"`
	Issuer      string   `json:"iss,omitempty"`
	Audience    Audience `json:"aud,omitempty"`
	ID          string   `json:"jti,omitempty"`
	IssuedAt    int64    `json:"iat,omitempty"`
	NotBefore   int64    `json:"nbf,omitempty"`
	ExpiresAt   int64    `json:"exp,omitempty"`
	Roles       []string `json:"roles,omitempty"`
	Permissions []string `json:"permissions,omitempty"`
	Scope       string   `json:"scope,omitempty"` // space separated (RFC 8693)
}

// Scopes splits the scope claim.
func (c Claims) Scopes() []string { return strings.Fields(c.Scope) }

// Audience accepts both forms allowed by RFC 7519: a string or a list.
type Audience []string

func (a *Audience) UnmarshalJSON(b []byte) error {
	var one string
	if json.Unmarshal(b, &one) == nil {
		*a = Audience{one}
		return nil
	}
	var many []string
	err := json.Unmarshal(b, &many)
	*a = many
	return err
}

type header struct {
	Alg string `json:"alg"`
	Typ string `json:"typ,omitempty"`
}

// Signer creates tokens.
type Signer struct {
	alg  string
	sign func([]byte) []byte
}

// Verifier checks tokens. Set Issuer and Audience before use.
type Verifier struct {
	Issuer   string        // if set, "iss" must match
	Audience string        // if set, "aud" must contain it; if empty, tokens with "aud" are rejected
	Leeway   time.Duration // tolerated clock difference

	alg    string
	verify func(msg, sig []byte) bool
}

func hs256(secret, msg []byte) []byte {
	m := hmac.New(sha256.New, secret)
	m.Write(msg)
	return m.Sum(nil)
}

// NewHS256 uses one shared secret of at least 32 bytes.
func NewHS256(secret []byte) (*Signer, *Verifier, error) {
	if len(secret) < minSecret {
		return nil, nil, errors.New("jwt: secret must be at least 32 bytes")
	}
	key := slices.Clone(secret)
	return &Signer{"HS256", func(m []byte) []byte { return hs256(key, m) }},
		&Verifier{alg: "HS256", verify: func(m, s []byte) bool { return hmac.Equal(s, hs256(key, m)) }}, nil
}

// NewEdDSASigner is for the service that issues tokens.
func NewEdDSASigner(key ed25519.PrivateKey) (*Signer, error) {
	if len(key) != ed25519.PrivateKeySize {
		return nil, errors.New("jwt: bad Ed25519 private key")
	}
	return &Signer{"EdDSA", func(m []byte) []byte { return ed25519.Sign(key, m) }}, nil
}

// NewEdDSAVerifier is for services that only check tokens.
func NewEdDSAVerifier(key ed25519.PublicKey) (*Verifier, error) {
	if len(key) != ed25519.PublicKeySize {
		return nil, errors.New("jwt: bad Ed25519 public key")
	}
	return &Verifier{alg: "EdDSA", verify: func(m, s []byte) bool { return ed25519.Verify(key, m, s) }}, nil
}

// Sign issues a token valid for ttl. IssuedAt and ExpiresAt are set here.
func (s *Signer) Sign(c Claims, ttl time.Duration) (string, error) {
	now := time.Now()
	c.IssuedAt, c.ExpiresAt = now.Unix(), now.Add(ttl).Unix()
	h, err := json.Marshal(header{s.alg, "JWT"})
	if err != nil {
		return "", err
	}
	p, err := json.Marshal(c)
	if err != nil {
		return "", err
	}
	msg := b64.EncodeToString(h) + "." + b64.EncodeToString(p)
	return msg + "." + b64.EncodeToString(s.sign([]byte(msg))), nil
}

func decode(part string, v any) error {
	b, err := b64.DecodeString(part)
	if err != nil {
		return err
	}
	return json.Unmarshal(b, v)
}

// Verify checks the signature, then exp (required), nbf, iss and aud.
func (v *Verifier) Verify(token string) (Claims, error) {
	var c Claims
	parts := strings.Split(token, ".")
	if len(token) > maxToken || len(parts) != 3 {
		return c, ErrInvalid
	}
	var h header
	if decode(parts[0], &h) != nil || h.Alg != v.alg {
		return c, ErrInvalid
	}
	sig, err := b64.DecodeString(parts[2])
	if err != nil || !v.verify([]byte(parts[0]+"."+parts[1]), sig) {
		return c, ErrInvalid
	}
	if decode(parts[1], &c) != nil || c.ExpiresAt == 0 {
		return Claims{}, ErrInvalid
	}
	now := time.Now()
	if !now.Before(time.Unix(c.ExpiresAt, 0).Add(v.Leeway)) {
		return Claims{}, ErrExpired
	}
	if c.NotBefore != 0 && now.Add(v.Leeway).Before(time.Unix(c.NotBefore, 0)) {
		return Claims{}, ErrInvalid
	}
	if v.Issuer != "" && c.Issuer != v.Issuer {
		return Claims{}, ErrInvalid
	}
	if v.Audience == "" && len(c.Audience) > 0 || v.Audience != "" && !slices.Contains(c.Audience, v.Audience) {
		return Claims{}, ErrInvalid
	}
	return c, nil
}
