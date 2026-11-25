// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

// Package httpapi serves the SFM HTTP API: the generated routes, errors as problem+json, and the
// middlewares around them.
package httpapi

import (
	"context"
	"encoding/json"
	"net/http"

	"github.com/syvoray/sfm/server/internal/httpapi/gen"
)

// Stable machine-readable error codes for the problem's "code" field.
const (
	CodeBadRequest       = "bad_request"
	CodeNotFound         = "not_found"
	CodeMethodNotAllowed = "method_not_allowed"
	CodeNotReady         = "not_ready"
	CodeInternal         = "internal"
	CodeBodyTooLarge     = "body_too_large"
)

type ctxKey int

const requestIDKey ctxKey = iota

// RequestIDFrom returns the request id stored by RequestID, or "" when there is none.
func RequestIDFrom(ctx context.Context) string {
	id, _ := ctx.Value(requestIDKey).(string)
	return id
}

// NewProblem builds the problem body: type "about:blank", title http.StatusText(status),
// detail omitted when empty, request_id taken from ctx (omitted when absent).
func NewProblem(ctx context.Context, status int, code, detail string) gen.Problem {
	p := gen.Problem{
		Type:   "about:blank",
		Title:  http.StatusText(status),
		Status: int32(status),
		Code:   code,
	}
	if detail != "" {
		p.Detail = &detail
	}
	if id := RequestIDFrom(ctx); id != "" {
		p.RequestId = &id
	}
	return p
}

// WriteProblem writes NewProblem as application/problem+json with the given status.
func WriteProblem(w http.ResponseWriter, r *http.Request, status int, code, detail string) {
	body, err := json.Marshal(NewProblem(r.Context(), status, code, detail))
	if err != nil {
		// A gen.Problem always marshals; this only guards against a future schema change.
		status = http.StatusInternalServerError
		body = []byte(`{"type":"about:blank","title":"Internal Server Error","status":500,"code":"internal"}`)
	}
	w.Header().Set("Content-Type", "application/problem+json")
	w.WriteHeader(status)
	_, _ = w.Write(body)
}
