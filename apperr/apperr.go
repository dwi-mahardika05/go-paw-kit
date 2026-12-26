// Package apperr gives business errors a kind that transports can map to a status code, while
// keeping internal causes out of responses.
package apperr

import (
	"errors"
	"net/http"
)

type Error struct {
	Status  int    // HTTP status
	Code    string // stable, machine readable
	Message string // safe to show to the client
	Err     error  // internal cause, only for logs
	// Fields holds per-field messages for validation errors; they are sent to the client.
	Fields map[string]string
}

func (e *Error) Error() string {
	if e.Err != nil {
		return e.Code + ": " + e.Message + ": " + e.Err.Error()
	}
	return e.Code + ": " + e.Message
}

func (e *Error) Unwrap() error { return e.Err }

// Wrap returns a copy of e that carries the internal cause.
func (e *Error) Wrap(err error) *Error {
	c := *e
	c.Err = err
	return &c
}

// Is matches by code, so errors.Is(err, apperr.NotFound("")) works after Wrap.
func (e *Error) Is(target error) bool {
	t, ok := target.(*Error)
	return ok && t.Code == e.Code
}

func New(status int, code, msg string) *Error {
	return &Error{Status: status, Code: code, Message: msg}
}

func BadRequest(msg string) *Error   { return New(http.StatusBadRequest, "bad_request", msg) }
func Unauthorized(msg string) *Error { return New(http.StatusUnauthorized, "unauthorized", msg) }
func Forbidden(msg string) *Error    { return New(http.StatusForbidden, "forbidden", msg) }
func NotFound(msg string) *Error     { return New(http.StatusNotFound, "not_found", msg) }
func Conflict(msg string) *Error     { return New(http.StatusConflict, "conflict", msg) }
func TooLarge(msg string) *Error     { return New(http.StatusRequestEntityTooLarge, "too_large", msg) }

// From turns any error into an *Error. Unknown errors become a generic 500.
func From(err error) *Error {
	var e *Error
	if errors.As(err, &e) {
		return e
	}
	return New(http.StatusInternalServerError, "internal", "internal server error").Wrap(err)
}
