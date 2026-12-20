// Package problem implements RFC 9457 problem details. Services return *Error
// values; the HTTP layer renders them as application/problem+json.
package problem

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
)

// ContentType is the RFC 9457 media type.
const ContentType = "application/problem+json"

// FieldError describes a single invalid input field.
type FieldError struct {
	Field   string `json:"field"`
	Code    string `json:"code"`
	Message string `json:"message,omitempty"`
}

// Error is a problem that can be returned from any layer.
type Error struct {
	Status int          `json:"status"`
	Code   string       `json:"code"`
	Title  string       `json:"title"`
	Detail string       `json:"detail,omitempty"`
	Fields []FieldError `json:"errors,omitempty"`
	cause  error
}

func (e *Error) Error() string {
	if e.Detail != "" {
		return e.Code + ": " + e.Detail
	}
	return e.Code
}

// Unwrap returns the underlying cause, if any.
func (e *Error) Unwrap() error { return e.cause }

// Wrap attaches an internal cause (never rendered to clients).
func (e *Error) Wrap(cause error) *Error {
	c := *e
	c.cause = cause
	return &c
}

// WithDetail returns a copy with a human-readable detail.
func (e *Error) WithDetail(detail string) *Error {
	c := *e
	c.Detail = detail
	return &c
}

// New creates a problem.
func New(status int, code, title string) *Error {
	return &Error{Status: status, Code: code, Title: title}
}

// Validation returns a 422 problem with field errors.
func Validation(fields ...FieldError) *Error {
	return &Error{Status: http.StatusUnprocessableEntity, Code: "validation_failed", Title: "Validation failed", Fields: fields}
}

// Common problems.
var (
	ErrBadRequest   = New(http.StatusBadRequest, "bad_request", "Bad request")
	ErrUnauthorized = New(http.StatusUnauthorized, "unauthorized", "Authentication required")
	ErrForbidden    = New(http.StatusForbidden, "forbidden", "You do not have permission to do this")
	ErrNotFound     = New(http.StatusNotFound, "not_found", "Resource not found")
	ErrConflict     = New(http.StatusConflict, "conflict", "Conflict")
	ErrInternal     = New(http.StatusInternalServerError, "internal_error", "Internal server error")
)

type body struct {
	Type     string       `json:"type"`
	Title    string       `json:"title"`
	Status   int          `json:"status"`
	Detail   string       `json:"detail,omitempty"`
	Instance string       `json:"instance,omitempty"`
	Code     string       `json:"code"`
	Errors   []FieldError `json:"errors,omitempty"`
}

// From converts any error to a problem. Unknown errors become 500s.
func From(err error) *Error {
	var p *Error
	if errors.As(err, &p) {
		return p
	}
	return ErrInternal.Wrap(err)
}

// Write renders err as problem+json. Internal causes are logged, never sent.
func Write(w http.ResponseWriter, r *http.Request, err error) {
	p := From(err)
	// The client went away (navigated off, closed the tab): not a server fault.
	// 499 is the conventional "client closed request" status; nobody reads it.
	if p.Status >= 500 && errors.Is(err, context.Canceled) && r.Context().Err() != nil {
		p = &Error{Status: 499, Code: "client_closed_request", Title: "Client closed request"}
	}
	if p.Status >= 500 {
		slog.ErrorContext(r.Context(), "request failed", "err", err, "path", r.URL.Path)
	}
	w.Header().Set("Content-Type", ContentType)
	w.WriteHeader(p.Status)
	_ = json.NewEncoder(w).Encode(body{
		Type:     "/problems/" + p.Code,
		Title:    p.Title,
		Status:   p.Status,
		Detail:   p.Detail,
		Instance: r.URL.Path,
		Code:     p.Code,
		Errors:   p.Fields,
	})
}
