// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package httpapi

import (
	"context"
	"log/slog"
	"net/http"

	"github.com/syvoray/sfm/server/internal/apperr"
)

type loggerKey struct{}

// WithLogger returns a copy of ctx carrying log, the logger WriteError uses. The outermost
// middleware of NewHandler stores Deps.Logger with it; tests call it directly.
func WithLogger(ctx context.Context, log *slog.Logger) context.Context {
	return context.WithValue(ctx, loggerKey{}, log)
}

func loggerFrom(ctx context.Context) *slog.Logger {
	if log, _ := ctx.Value(loggerKey{}).(*slog.Logger); log != nil {
		return log
	}
	return slog.Default()
}

// StatusOf maps a Kind to its HTTP status (the table in package apperr); 500 for anything else.
func StatusOf(k apperr.Kind) int {
	switch k {
	case apperr.Unauthenticated:
		return http.StatusUnauthorized
	case apperr.Forbidden:
		return http.StatusForbidden
	case apperr.NotFound:
		return http.StatusNotFound
	case apperr.Conflict:
		return http.StatusConflict
	case apperr.Invalid:
		return http.StatusUnprocessableEntity
	case apperr.RateLimited:
		return http.StatusTooManyRequests
	case apperr.Unavailable:
		return http.StatusServiceUnavailable
	default:
		return http.StatusInternalServerError
	}
}

// WriteError writes err as a problem. An *apperr.Error anywhere in the chain gives StatusOf(Kind),
// code = Code (or the Kind string) and detail = Detail; Unauthenticated also sets
// "WWW-Authenticate: Bearer". Any other error gives 500 "internal" with no detail.
// The cause is logged (Error level for 5xx, Info otherwise) with the logger of the request
// context, slog.Default() when there is none, and never sent.
func WriteError(w http.ResponseWriter, r *http.Request, err error) {
	status, header, body := renderError(r.Context(), err)
	for k, v := range header {
		w.Header()[k] = v
	}
	w.WriteHeader(status)
	_, _ = w.Write(body)
}
