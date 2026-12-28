// Package config reads settings from environment variables and an optional .env file.
// Errors are collected, so a service reports every bad setting at once:
//
//	_ = config.LoadDotEnv(".env")
//	l := config.New()
//	port := l.String("HTTP_PORT", "8080")
//	secret := l.Required("JWT_SECRET")
//	if err := l.Err(); err != nil { log.Fatal(err) }
package config

import (
	"bufio"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"strconv"
	"strings"
	"time"
)

// LoadDotEnv sets variables from a KEY=VALUE file. Variables already set in the environment win,
// and a missing file is not an error. Values may be quoted; "export " prefixes are ignored.
func LoadDotEnv(path string) error {
	f, err := os.Open(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimPrefix(strings.TrimSpace(sc.Text()), "\ufeff")
		k, v, ok := strings.Cut(strings.TrimPrefix(line, "export "), "=")
		if !ok || strings.HasPrefix(line, "#") {
			continue
		}
		k, v = strings.TrimSpace(k), strings.TrimSpace(v)
		if n := len(v); n >= 2 && (v[0] == '"' || v[0] == '\'') && v[n-1] == v[0] {
			v = v[1 : n-1]
		}
		if _, set := os.LookupEnv(k); !set && k != "" {
			if err := os.Setenv(k, v); err != nil {
				return err
			}
		}
	}
	return sc.Err()
}

// Loader reads typed values and remembers what was wrong.
type Loader struct{ errs []error }

func New() *Loader { return &Loader{} }

// Add records a problem found by the service's own checks, so Err reports it with the rest.
// Do not put secret values in the message.
func (l *Loader) Add(err error) {
	if err != nil {
		l.errs = append(l.errs, err)
	}
}

// Err returns every problem found so far, or nil.
func (l *Loader) Err() error { return errors.Join(l.errs...) }

func (l *Loader) String(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

func (l *Loader) Required(key string) string {
	v := os.Getenv(key)
	if v == "" {
		l.errs = append(l.errs, fmt.Errorf("%s is required", key))
	}
	return v
}

func parse[T any](l *Loader, key string, def T, fn func(string) (T, error)) T {
	v := os.Getenv(key)
	if v == "" {
		return def
	}
	out, err := fn(v)
	if err != nil {
		// The value is left out of the message on purpose: it may be a secret.
		l.errs = append(l.errs, fmt.Errorf("%s has an invalid value", key))
		return def
	}
	return out
}

func (l *Loader) Int(key string, def int) int    { return parse(l, key, def, strconv.Atoi) }
func (l *Loader) Bool(key string, def bool) bool { return parse(l, key, def, strconv.ParseBool) }
func (l *Loader) Duration(key string, def time.Duration) time.Duration {
	return parse(l, key, def, time.ParseDuration)
}

// List splits a comma separated value and drops empty items.
func (l *Loader) List(key string, def ...string) []string {
	var out []string
	for _, s := range strings.Split(os.Getenv(key), ",") {
		if s = strings.TrimSpace(s); s != "" {
			out = append(out, s)
		}
	}
	if out == nil {
		return def
	}
	return out
}
