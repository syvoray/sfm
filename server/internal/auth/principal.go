// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

// Package auth holds who is calling (the principal), password hashing, and the tokens that carry
// a session: access tokens, refresh tokens and signed content URLs.
package auth

import (
	"context"

	"github.com/google/uuid"

	"github.com/syvoray/sfm/server/internal/apperr"
)

// Role is a user's role on the server.
type Role string

const (
	RoleAdmin Role = "admin"
	RoleUser  Role = "user"
)

// Principal is the authenticated caller of a request.
type Principal struct {
	UserID    uuid.UUID
	SessionID uuid.UUID
	Role      Role
}

type ctxKey struct{}

// ctxValue is what the context holds: a principal, or the failure to check the credentials.
type ctxValue struct {
	principal Principal
	ok        bool
	failure   error
}

func valueOf(ctx context.Context) ctxValue {
	v, _ := ctx.Value(ctxKey{}).(ctxValue)
	return v
}

// From returns the principal of ctx. It reports false when there is none and when the
// credentials could not be checked.
func From(ctx context.Context) (Principal, bool) {
	v := valueOf(ctx)
	if v.failure != nil || !v.ok {
		return Principal{}, false
	}
	return v.principal, true
}

// Require returns the principal of ctx: apperr.Unauthenticated when absent, apperr.Unavailable
// when the credentials could not be checked.
func Require(ctx context.Context) (Principal, error) {
	v := valueOf(ctx)
	if v.failure != nil {
		return Principal{}, unavailable(v.failure)
	}
	if !v.ok {
		return Principal{}, apperr.New(apperr.Unauthenticated, "", "sign in to continue")
	}
	return v.principal, nil
}

// RequireAdmin is Require for actions reserved to admins: apperr.Forbidden when the principal
// is not an admin.
func RequireAdmin(ctx context.Context) (Principal, error) {
	p, err := Require(ctx)
	if err != nil {
		return Principal{}, err
	}
	if p.Role != RoleAdmin {
		return Principal{}, apperr.New(apperr.Forbidden, "", "this action is reserved to administrators")
	}
	return p, nil
}

// WithPrincipal returns a copy of ctx carrying p. For tests and internal callers.
func WithPrincipal(ctx context.Context, p Principal) context.Context {
	return context.WithValue(ctx, ctxKey{}, ctxValue{principal: p, ok: true})
}

// WithFailure records that the credentials could not be checked (the database did not answer).
// From then reports false, and Require and RequireAdmin return apperr.Unavailable wrapping cause,
// so that a client keeps its session instead of being signed out by a 401.
func WithFailure(ctx context.Context, cause error) context.Context {
	return context.WithValue(ctx, ctxKey{}, ctxValue{failure: cause})
}

func unavailable(cause error) error {
	return apperr.Wrap(apperr.Unavailable, "", "the credentials could not be checked, try again", cause)
}
