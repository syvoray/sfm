// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package httpapi

import (
	"errors"
	"net/http"
	"strings"

	"github.com/syvoray/sfm/server/internal/apperr"
	"github.com/syvoray/sfm/server/internal/auth"
)

// Authenticate reads "Authorization: Bearer <token>" and puts the principal in the context.
// It never rejects: without a usable token the request stays anonymous, and when the check
// itself fails (database down) it records auth.WithFailure, so auth.Require answers 503, not 401.
func Authenticate(svc *auth.Service) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			token, ok := bearerToken(r)
			if !ok {
				next.ServeHTTP(w, r)
				return
			}
			p, err := svc.Authenticate(r.Context(), token)
			var ae *apperr.Error
			switch {
			case err == nil:
				r = r.WithContext(auth.WithPrincipal(r.Context(), p))
			case errors.As(err, &ae):
				// A bad, expired or revoked token: the request goes on anonymous.
			default:
				r = r.WithContext(auth.WithFailure(r.Context(), err))
			}
			next.ServeHTTP(w, r)
		})
	}
}

// bearerToken returns the token of an "Authorization: Bearer" header. The scheme is matched
// without regard to case (RFC 9110).
func bearerToken(r *http.Request) (string, bool) {
	const scheme = "Bearer "
	h := r.Header.Get("Authorization")
	if len(h) < len(scheme) || !strings.EqualFold(h[:len(scheme)], scheme) {
		return "", false
	}
	token := strings.TrimSpace(h[len(scheme):])
	return token, token != ""
}
