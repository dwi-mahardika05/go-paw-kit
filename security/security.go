// Package security wraps the standard library for password hashing, random tokens and signed,
// expiring values, so services do not hand-roll them.
package security

import (
	"crypto/hmac"
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
)

const (
	iterations = 600_000 // OWASP figure for PBKDF2-HMAC-SHA256
	maxIter    = 5_000_000
	keyLen     = 32
)

var b64 = base64.RawURLEncoding

// HashPassword returns "pbkdf2-sha256$iterations$salt$key".
func HashPassword(password string) (string, error) {
	salt := make([]byte, 16)
	rand.Read(salt)
	key, err := pbkdf2.Key(sha256.New, password, salt, iterations, keyLen)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("pbkdf2-sha256$%d$%s$%s", iterations, b64.EncodeToString(salt), b64.EncodeToString(key)), nil
}

// VerifyPassword reports whether password matches a hash made by HashPassword.
func VerifyPassword(hash, password string) bool {
	p := strings.Split(hash, "$")
	if len(p) != 4 || p[0] != "pbkdf2-sha256" {
		return false
	}
	n, err := strconv.Atoi(p[1])
	salt, err1 := b64.DecodeString(p[2])
	want, err2 := b64.DecodeString(p[3])
	if err != nil || err1 != nil || err2 != nil || n < 1 || n > maxIter || len(want) != keyLen {
		return false
	}
	got, err := pbkdf2.Key(sha256.New, password, salt, n, keyLen)
	return err == nil && hmac.Equal(got, want)
}

// Token returns a random URL-safe string with at least 128 bits of entropy.
func Token() string { return rand.Text() }

var ErrInvalid = errors.New("invalid or expired value")

func mac(secret []byte, s string) []byte {
	h := hmac.New(sha256.New, secret)
	h.Write([]byte(s))
	return h.Sum(nil)
}

// Sign returns value with an expiry and an HMAC. The value is readable by anyone (not encrypted).
// Use a random secret of at least 32 bytes, and put a purpose in the value ("reset:42").
func Sign(secret []byte, value string, ttl time.Duration) string {
	body := b64.EncodeToString([]byte(value)) + "." + strconv.FormatInt(time.Now().Add(ttl).Unix(), 10)
	return body + "." + b64.EncodeToString(mac(secret, body))
}

// Verify returns the value of a string made by Sign with the same secret.
func Verify(secret []byte, signed string) (string, error) {
	i := strings.LastIndexByte(signed, '.')
	if i < 0 {
		return "", ErrInvalid
	}
	body := signed[:i]
	sig, err := b64.DecodeString(signed[i+1:])
	if err != nil || !hmac.Equal(sig, mac(secret, body)) {
		return "", ErrInvalid
	}
	v, exp, _ := strings.Cut(body, ".")
	unix, err := strconv.ParseInt(exp, 10, 64)
	if err != nil || time.Now().Unix() >= unix {
		return "", ErrInvalid
	}
	out, err := b64.DecodeString(v)
	if err != nil {
		return "", ErrInvalid
	}
	return string(out), nil
}
