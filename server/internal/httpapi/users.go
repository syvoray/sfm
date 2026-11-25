// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package httpapi

import (
	"context"
	"fmt"

	"github.com/syvoray/sfm/server/internal/apperr"
	"github.com/syvoray/sfm/server/internal/auth"
	"github.com/syvoray/sfm/server/internal/httpapi/gen"
)

// Admin serves /v1/admin/users.
type Admin struct{ Svc *auth.Service }

// Page sizes of every listing.
const (
	defaultPageLimit = 50
	maxPageLimit     = 200
)

// pageLimit validates the limit query parameter: absent means 50, outside 1 to 200 is
// 422 "invalid_limit".
func pageLimit(limit *int) (int, error) { return limitWithin(limit, defaultPageLimit, maxPageLimit) }

// limitWithin validates a limit: absent means def, outside 1 to most is 422 "invalid_limit".
func limitWithin(limit *int, def, most int) (int, error) {
	if limit == nil {
		return def, nil
	}
	if *limit < 1 || *limit > most {
		return 0, apperr.New(apperr.Invalid, "invalid_limit", fmt.Sprintf("limit must be between 1 and %d", most))
	}
	return *limit, nil
}

// nextCursor turns the "" of the last page into JSON null.
func nextCursor(next string) *string {
	if next == "" {
		return nil
	}
	return &next
}

// ListUsers pages through all users, oldest first.
func (a Admin) ListUsers(ctx context.Context, req gen.ListUsersRequestObject) (gen.ListUsersResponseObject, error) {
	if _, err := auth.RequireAdmin(ctx); err != nil {
		return nil, err
	}
	limit, err := pageLimit(req.Params.Limit)
	if err != nil {
		return nil, err
	}
	users, next, err := a.Svc.ListUsers(ctx, deref(req.Params.Cursor), limit)
	if err != nil {
		return nil, err
	}
	items := make([]gen.User, 0, len(users))
	for _, u := range users {
		items = append(items, userOf(u))
	}
	return gen.ListUsers200JSONResponse{Items: items, NextCursor: nextCursor(next)}, nil
}

// CreateUser creates a user. Without a locale the user gets the admin's.
func (a Admin) CreateUser(ctx context.Context, req gen.CreateUserRequestObject) (gen.CreateUserResponseObject, error) {
	p, err := auth.RequireAdmin(ctx)
	if err != nil {
		return nil, err
	}
	b := req.Body
	if b == nil {
		return nil, missingBody()
	}
	locale := deref(b.Locale)
	if b.Locale == nil {
		me, err := a.Svc.User(ctx, p.UserID)
		if err != nil {
			return nil, err
		}
		locale = me.Locale
	}
	u, err := a.Svc.CreateUser(ctx, auth.NewUser{
		Email: b.Email, Name: b.Name, Password: b.Password, Role: auth.Role(b.Role), Locale: locale,
	})
	if err != nil {
		return nil, err
	}
	return gen.CreateUser201JSONResponse(userOf(u)), nil
}

// UpdateUser changes a user, or disables the account.
func (a Admin) UpdateUser(ctx context.Context, req gen.UpdateUserRequestObject) (gen.UpdateUserResponseObject, error) {
	p, err := auth.RequireAdmin(ctx)
	if err != nil {
		return nil, err
	}
	b := req.Body
	if b == nil {
		return nil, missingBody()
	}
	ch := auth.UserChanges{Name: b.Name, Locale: b.Locale, Disabled: b.Disabled, Password: b.Password}
	if b.Role != nil {
		role := auth.Role(*b.Role)
		ch.Role = &role
	}
	u, err := a.Svc.UpdateUser(ctx, p, req.Id, ch)
	if err != nil {
		return nil, err
	}
	return gen.UpdateUser200JSONResponse(userOf(u)), nil
}
