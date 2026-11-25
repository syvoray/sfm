// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package httpapi

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"regexp"
	"runtime/debug"
	"strings"
	"time"

	"github.com/google/uuid"
)

var validRequestID = regexp.MustCompile(`^[A-Za-z0-9._-]{1,64}$`)

// RequestID keeps an inbound X-Request-Id that matches ^[A-Za-z0-9._-]{1,64}$ and otherwise
// generates a UUIDv7. The id is stored in the context and echoed in the response header.
func RequestID(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id := r.Header.Get("X-Request-Id")
		if !validRequestID.MatchString(id) {
			id = uuid.Must(uuid.NewV7()).String()
		}
		w.Header().Set("X-Request-Id", id)
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), requestIDKey, id)))
	})
}

// Recover turns a panic into a 500 problem (code "internal", no detail) and logs the panic
// value and stack at Error level. It re-panics http.ErrAbortHandler.
func Recover(log *slog.Logger) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			defer func() {
				v := recover()
				if v == nil {
					return
				}
				if err, ok := v.(error); ok && errors.Is(err, http.ErrAbortHandler) {
					panic(v)
				}
				log.ErrorContext(r.Context(), "panic while serving a request",
					slog.String("panic", fmt.Sprint(v)),
					slog.String("stack", string(debug.Stack())),
					slog.String("request_id", RequestIDFrom(r.Context())))
				WriteProblem(w, r, http.StatusInternalServerError, CodeInternal, "")
			}()
			next.ServeHTTP(w, r)
		})
	}
}

// AccessLog writes one record per request with: method, path, route (r.Pattern), status, bytes,
// duration_ms, request_id, remote_addr, client_ip (ClientIP). Level Info, except /healthz and
// /readyz at Debug. The path of an upload URL is logged as /v1/uploads/{upload_id}: that segment
// is a credential.
// Its ResponseWriter wrapper implements Unwrap() so http.ResponseController keeps working.
func AccessLog(log *slog.Logger) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			start := time.Now()
			sw := &statusWriter{ResponseWriter: w, status: http.StatusOK}
			// The same *http.Request goes down the chain, so r.Pattern is readable afterwards.
			next.ServeHTTP(sw, r)

			level := slog.LevelInfo
			if r.URL.Path == "/healthz" || r.URL.Path == "/readyz" {
				level = slog.LevelDebug
			}
			log.LogAttrs(r.Context(), level, "request",
				slog.String("method", truncate(r.Method, maxLoggedMethod)),
				slog.String("path", loggedPath(r)),
				slog.String("route", r.Pattern),
				slog.Int("status", sw.status),
				slog.Int64("bytes", sw.bytes),
				slog.Float64("duration_ms", float64(time.Since(start).Microseconds())/1000),
				slog.String("request_id", RequestIDFrom(r.Context())),
				slog.String("remote_addr", r.RemoteAddr),
				slog.String("client_ip", ClientIP(r)))
		})
	}
}

// uploadPrefix starts every upload URL, whose last segment is the upload's secret.
const uploadPrefix = "/v1/uploads/"

// loggedPath is the request path, with the secret of an upload URL replaced by the route's
// wildcard. It also covers requests no route matched (a GET on an upload URL), whose pattern is "".
func loggedPath(r *http.Request) string {
	if strings.Contains(r.Pattern, "{upload_id}") || (strings.HasPrefix(r.URL.Path, uploadPrefix) && len(r.URL.Path) > len(uploadPrefix)) {
		return uploadPrefix + "{upload_id}"
	}
	return r.URL.Path
}

// maxLoggedMethod bounds the logged method: any token is a valid HTTP method, and a client
// could otherwise write up to the header size limit into every log record.
const maxLoggedMethod = 32

func truncate(s string, n int) string {
	if len(s) > n {
		return s[:n]
	}
	return s
}

// statusWriter records the status and the number of body bytes written.
type statusWriter struct {
	http.ResponseWriter
	status      int
	bytes       int64
	wroteHeader bool
}

func (s *statusWriter) WriteHeader(code int) {
	if !s.wroteHeader {
		s.status = code
		s.wroteHeader = true
	}
	s.ResponseWriter.WriteHeader(code)
}

func (s *statusWriter) Write(b []byte) (int, error) {
	if !s.wroteHeader {
		s.status = http.StatusOK
		s.wroteHeader = true
	}
	n, err := s.ResponseWriter.Write(b)
	s.bytes += int64(n)
	return n, err
}

// Unwrap lets http.ResponseController reach the underlying writer (Flush, deadlines).
func (s *statusWriter) Unwrap() http.ResponseWriter { return s.ResponseWriter }
