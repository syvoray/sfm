// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package httpapi

import (
	"context"
	"math"
	"time"

	"github.com/syvoray/sfm/server/internal/apperr"
	"github.com/syvoray/sfm/server/internal/auth"
	"github.com/syvoray/sfm/server/internal/httpapi/gen"
)

// Auth serves /v1/setup, /v1/auth/*, /v1/me and /v1/me/sessions.
type Auth struct{ Svc *auth.Service }

// GetSetupStatus reports whether the server still needs its first admin.
func (a Auth) GetSetupStatus(ctx context.Context, _ gen.GetSetupStatusRequestObject) (gen.GetSetupStatusResponseObject, error) {
	needed, err := a.Svc.SetupNeeded(ctx)
	if err != nil {
		return nil, err
	}
	return gen.GetSetupStatus200JSONResponse{Needed: needed}, nil
}

// CreateFirstAdmin creates the first admin and signs them in.
func (a Auth) CreateFirstAdmin(ctx context.Context, req gen.CreateFirstAdminRequestObject) (gen.CreateFirstAdminResponseObject, error) {
	b := req.Body
	if b == nil {
		return nil, missingBody()
	}
	is, err := a.Svc.CreateFirstAdmin(ctx,
		auth.NewUser{Email: b.Email, Name: b.Name, Password: b.Password, Locale: deref(b.Locale)},
		auth.Device{Name: b.DeviceName, Platform: string(b.Platform)})
	if err != nil {
		return nil, err
	}
	return gen.CreateFirstAdmin201JSONResponse(authSessionOf(is)), nil
}

// Login signs in with email and password.
func (a Auth) Login(ctx context.Context, req gen.LoginRequestObject) (gen.LoginResponseObject, error) {
	b := req.Body
	if b == nil {
		return nil, missingBody()
	}
	is, err := a.Svc.Login(ctx, b.Email, b.Password, auth.Device{Name: b.DeviceName, Platform: string(b.Platform)})
	if err != nil {
		return nil, err
	}
	return gen.Login200JSONResponse(authSessionOf(is)), nil
}

// RefreshSession exchanges a refresh token for new tokens.
func (a Auth) RefreshSession(ctx context.Context, req gen.RefreshSessionRequestObject) (gen.RefreshSessionResponseObject, error) {
	if req.Body == nil {
		return nil, missingBody()
	}
	is, err := a.Svc.Refresh(ctx, req.Body.RefreshToken)
	if err != nil {
		return nil, err
	}
	return gen.RefreshSession200JSONResponse(authSessionOf(is)), nil
}

// Logout revokes the session of the access token in use.
func (a Auth) Logout(ctx context.Context, _ gen.LogoutRequestObject) (gen.LogoutResponseObject, error) {
	p, err := auth.Require(ctx)
	if err != nil {
		return nil, err
	}
	if err := a.Svc.Logout(ctx, p); err != nil {
		return nil, err
	}
	return gen.Logout204Response{}, nil
}

// GetMe returns the signed-in user.
func (a Auth) GetMe(ctx context.Context, _ gen.GetMeRequestObject) (gen.GetMeResponseObject, error) {
	p, err := auth.Require(ctx)
	if err != nil {
		return nil, err
	}
	u, err := a.Svc.User(ctx, p.UserID)
	if err != nil {
		return nil, err
	}
	return gen.GetMe200JSONResponse(userOf(u)), nil
}

// UpdateMe changes the signed-in user's name, locale or password.
func (a Auth) UpdateMe(ctx context.Context, req gen.UpdateMeRequestObject) (gen.UpdateMeResponseObject, error) {
	p, err := auth.Require(ctx)
	if err != nil {
		return nil, err
	}
	b := req.Body
	if b == nil {
		return nil, missingBody()
	}
	u, err := a.Svc.UpdateMe(ctx, p, auth.MeChanges{
		Name: b.Name, Locale: b.Locale, CurrentPassword: b.CurrentPassword, NewPassword: b.NewPassword,
	})
	if err != nil {
		return nil, err
	}
	return gen.UpdateMe200JSONResponse(userOf(u)), nil
}

// ListSessions returns the signed-in user's live sessions.
func (a Auth) ListSessions(ctx context.Context, _ gen.ListSessionsRequestObject) (gen.ListSessionsResponseObject, error) {
	p, err := auth.Require(ctx)
	if err != nil {
		return nil, err
	}
	list, err := a.Svc.Sessions(ctx, p)
	if err != nil {
		return nil, err
	}
	items := make([]gen.Session, 0, len(list))
	for _, s := range list {
		items = append(items, sessionOf(s, s.ID == p.SessionID))
	}
	return gen.ListSessions200JSONResponse{Items: items, NextCursor: nil}, nil
}

// RevokeSession revokes one of the signed-in user's sessions.
func (a Auth) RevokeSession(ctx context.Context, req gen.RevokeSessionRequestObject) (gen.RevokeSessionResponseObject, error) {
	p, err := auth.Require(ctx)
	if err != nil {
		return nil, err
	}
	if err := a.Svc.RevokeSession(ctx, p, req.Id); err != nil {
		return nil, err
	}
	return gen.RevokeSession204Response{}, nil
}

func authSessionOf(is auth.Issued) gen.AuthSession {
	expiresIn := math.Round(time.Until(is.AccessExpiresAt).Seconds())
	return gen.AuthSession{
		AccessToken:  is.AccessToken,
		RefreshToken: is.RefreshToken,
		TokenType:    gen.AuthSessionTokenType("Bearer"),
		ExpiresIn:    int32(max(expiresIn, 0)),
		User:         userOf(is.User),
		Session:      sessionOf(is.Session, true),
	}
}

func userOf(u auth.User) gen.User {
	return gen.User{
		Id: u.ID, Email: u.Email, Name: u.Name, Role: gen.UserRole(u.Role), Locale: u.Locale,
		Disabled: u.Disabled, CreatedAt: u.CreatedAt,
	}
}

func sessionOf(s auth.Session, current bool) gen.Session {
	return gen.Session{
		Id: s.ID, DeviceName: s.DeviceName, Platform: gen.Platform(s.Platform),
		CreatedAt: s.CreatedAt, LastUsedAt: s.LastUsedAt, ExpiresAt: s.ExpiresAt, Current: current,
	}
}

// missingBody guards against a nil body; the generated decoder already refuses an empty one.
func missingBody() error {
	return apperr.New(apperr.Invalid, "invalid_body", "the request needs a JSON body")
}

func deref[T any](p *T) T {
	var zero T
	if p == nil {
		return zero
	}
	return *p
}
