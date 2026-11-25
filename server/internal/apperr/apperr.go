// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

// Package apperr defines the error that handlers return for every client-visible failure.
package apperr

// Kind classifies a failure. Each Kind has one HTTP status (httpapi.StatusOf).
type Kind string

const (
	Unauthenticated Kind = "unauthenticated" // 401
	Forbidden       Kind = "forbidden"       // 403
	NotFound        Kind = "not_found"       // 404
	Conflict        Kind = "conflict"        // 409
	Invalid         Kind = "invalid"         // 422
	RateLimited     Kind = "rate_limited"    // 429
	Unavailable     Kind = "unavailable"     // 503
)

// Error is the only error type handlers return to signal a client-visible failure.
// Code is the stable machine code that goes into the problem's "code" field
// (for example "name_conflict"); when empty the Kind string is used.
type Error struct {
	Kind   Kind
	Code   string
	Detail string // safe to show to the client
	Err    error  // internal cause; logged, never sent
}

// New returns an *Error without an internal cause.
func New(kind Kind, code, detail string) *Error {
	return &Error{Kind: kind, Code: code, Detail: detail}
}

// Wrap returns an *Error that keeps cause for the logs.
func Wrap(kind Kind, code, detail string, cause error) *Error {
	return &Error{Kind: kind, Code: code, Detail: detail, Err: cause}
}

// Error returns "<kind>", then ": <detail>" and ": <cause>" when present.
func (e *Error) Error() string {
	msg := string(e.Kind)
	if e.Detail != "" {
		msg += ": " + e.Detail
	}
	if e.Err != nil {
		msg += ": " + e.Err.Error()
	}
	return msg
}

// Unwrap returns the internal cause.
func (e *Error) Unwrap() error { return e.Err }
