// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"

	"github.com/syvoray/sfm/server/internal/apperr"
)

// renderError builds the problem WriteError writes, without writing it, and logs the cause. It
// has the signature of upload.Problem: the tus hooks render errors with it, so that tus and the
// rest of the API never answer differently. The tus hook context keeps the request's values, so
// the logger and the request id reach it.
func renderError(ctx context.Context, err error) (status int, header http.Header, body []byte) {
	status, code, detail := http.StatusInternalServerError, CodeInternal, ""
	header = http.Header{"Content-Type": {"application/problem+json"}}
	var ae *apperr.Error
	if errors.As(err, &ae) {
		status, code, detail = StatusOf(ae.Kind), ae.Code, ae.Detail
		if code == "" {
			code = string(ae.Kind)
		}
		if ae.Kind == apperr.Unauthenticated {
			header.Set("WWW-Authenticate", "Bearer")
		}
	}
	level := slog.LevelInfo
	if status >= http.StatusInternalServerError {
		level = slog.LevelError
	}
	loggerFrom(ctx).Log(ctx, level, "request failed",
		slog.Int("status", status),
		slog.String("code", code),
		slog.String("error", err.Error()),
		slog.String("request_id", RequestIDFrom(ctx)))
	body, merr := json.Marshal(NewProblem(ctx, status, code, detail))
	if merr != nil {
		// A gen.Problem always marshals; this only guards against a future schema change.
		status = http.StatusInternalServerError
		body = []byte(`{"type":"about:blank","title":"Internal Server Error","status":500,"code":"internal"}`)
	}
	return status, header, body
}
