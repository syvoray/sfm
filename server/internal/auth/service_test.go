// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package auth_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/syvoray/sfm/server/internal/apperr"
	"github.com/syvoray/sfm/server/internal/auth"
	"github.com/syvoray/sfm/server/internal/store"
	"github.com/syvoray/sfm/server/internal/testutil/pgtest"
)

type clock struct{ now time.Time }

func (c *clock) Now() time.Time { return c.now }

// newService returns a Service over a fresh migrated database, with a clock that starts at t0.
func newService(t *testing.T) (*auth.Service, *store.Store, *clock) {
	t.Helper()
	ctx := context.Background()
	dsn := pgtest.NewDatabase(t)
	if _, err := store.Migrate(ctx, dsn); err != nil {
		t.Fatal(err)
	}
	st, err := store.Open(ctx, dsn, 10*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(st.Close)
	clk := &clock{now: t0}
	tk := auth.NewTokens(keyring(t, 1), 15*time.Minute)
	tk.Now = clk.Now
	return auth.NewService(st, tk, 1440*time.Hour), st, clk
}

func codeOf(err error) string {
	var ae *apperr.Error
	if errors.As(err, &ae) {
		return ae.Code
	}
	return ""
}

var phone = auth.Device{Name: "Pixel 9", Platform: "android"}

const anaPassword = "correct horse battery staple"

func ana() auth.NewUser {
	return auth.NewUser{Email: " Ana@Example.com", Name: "Ana", Password: anaPassword, Role: auth.RoleAdmin, Locale: "pt-br"}
}

func principalOf(is auth.Issued) auth.Principal {
	return auth.Principal{UserID: is.User.ID, SessionID: is.Session.ID, Role: is.User.Role}
}

func mustSetup(t *testing.T, svc *auth.Service) auth.Issued {
	t.Helper()
	is, err := svc.CreateFirstAdmin(context.Background(), ana(), phone)
	if err != nil {
		t.Fatal(err)
	}
	return is
}

func TestFirstAdminSetup(t *testing.T) {
	ctx := context.Background()
	svc, _, _ := newService(t)
	if req, err := svc.SetupNeeded(ctx); err != nil || !req {
		t.Fatalf("SetupNeeded on an empty server = %v, %v", req, err)
	}
	in := ana()
	in.Role = auth.RoleUser // ignored: the first user is always an admin
	got, err := svc.CreateFirstAdmin(ctx, in, phone)
	if err != nil {
		t.Fatal(err)
	}
	if got.User.Email != "ana@example.com" || got.User.Role != auth.RoleAdmin || got.User.Locale != "pt-BR" {
		t.Errorf("user = %+v", got.User)
	}
	if got.AccessToken == "" || !strings.HasPrefix(got.RefreshToken, "sfr_") ||
		!got.AccessExpiresAt.Equal(t0.Add(15*time.Minute)) {
		t.Errorf("tokens = %q, %q, %v", got.AccessToken, got.RefreshToken, got.AccessExpiresAt)
	}
	if got.Session.DeviceName != "Pixel 9" || got.Session.Platform != "android" ||
		!got.Session.ExpiresAt.Equal(t0.Add(1440*time.Hour)) || !got.Session.LastUsedAt.Equal(t0) {
		t.Errorf("session = %+v", got.Session)
	}
	if req, _ := svc.SetupNeeded(ctx); req {
		t.Error("SetupNeeded must be false once a user exists")
	}
	if _, err := svc.CreateFirstAdmin(ctx, ana(), phone); codeOf(err) != "setup_done" || kindOf(err) != apperr.Conflict {
		t.Errorf("second setup = %v, want conflict setup_done", err)
	}
}

func TestConcurrentFirstAdminCreatesOne(t *testing.T) {
	ctx := context.Background()
	svc, st, _ := newService(t)
	errs := make([]error, 4)
	var wg sync.WaitGroup
	for i := range errs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			in := ana()
			in.Email = fmt.Sprintf("admin%d@example.com", i)
			_, errs[i] = svc.CreateFirstAdmin(ctx, in, phone)
		}()
	}
	wg.Wait()
	created := 0
	for _, err := range errs {
		switch {
		case err == nil:
			created++
		case codeOf(err) != "setup_done":
			t.Errorf("unexpected error: %v", err)
		}
	}
	if n, _ := st.Queries().CountUsers(ctx); created != 1 || n != 1 {
		t.Errorf("created = %d, users = %d; want exactly one admin", created, n)
	}
}

func TestLoginChecksCredentials(t *testing.T) {
	ctx := context.Background()
	svc, _, _ := newService(t)
	admin := mustSetup(t, svc)

	got, err := svc.Login(ctx, "  ANA@example.COM ", anaPassword, auth.Device{Name: "MacBook", Platform: "macos"})
	if err != nil {
		t.Fatal(err)
	}
	if got.User.ID != admin.User.ID || got.Session.ID == admin.Session.ID || got.Session.Platform != "macos" {
		t.Errorf("login = %+v", got)
	}
	for name, c := range map[string][2]string{
		"wrong password": {"ana@example.com", "Correct horse battery staple"},
		"unknown email":  {"bob@example.com", anaPassword},
		"empty":          {"", ""},
	} {
		_, err := svc.Login(ctx, c[0], c[1], phone)
		if codeOf(err) != "invalid_credentials" || kindOf(err) != apperr.Unauthenticated {
			t.Errorf("%s: %v, want unauthenticated invalid_credentials", name, err)
		}
	}
	if _, err := svc.Login(ctx, "ana@example.com", anaPassword, auth.Device{Name: "Amiga", Platform: "amigaos"}); codeOf(err) != "invalid_platform" {
		t.Errorf("unknown platform: %v", err)
	}
	if _, err := svc.Login(ctx, "ana@example.com", anaPassword, auth.Device{Name: " ", Platform: "linux"}); codeOf(err) != "invalid_device_name" {
		t.Errorf("blank device name: %v", err)
	}
}

func TestRefreshRotationGraceAndReuse(t *testing.T) {
	ctx := context.Background()
	svc, _, clk := newService(t)
	gen1 := mustSetup(t, svc).RefreshToken

	// The app refreshes ten minutes later: generation 2.
	clk.now = t0.Add(10 * time.Minute)
	a, err := svc.Refresh(ctx, gen1)
	if err != nil || a.RefreshToken == gen1 || a.AccessToken == "" {
		t.Fatalf("rotation: %+v, %v", a, err)
	}
	if !a.Session.LastUsedAt.Equal(clk.now) || !a.Session.ExpiresAt.Equal(clk.now.Add(1440*time.Hour)) {
		t.Errorf("rotation must move last use and expiry: %+v", a.Session)
	}

	// 30 s later a background job refreshes with the token it still holds: it gets the same
	// refresh token as the app and a fresh access token. Nobody is signed out.
	clk.now = clk.now.Add(30 * time.Second)
	b, err := svc.Refresh(ctx, gen1)
	if err != nil || b.RefreshToken != a.RefreshToken || b.AccessToken == "" {
		t.Fatalf("grace: %+v, %v", b, err)
	}

	// The current token keeps rotating normally: generation 3.
	c, err := svc.Refresh(ctx, a.RefreshToken)
	if err != nil || c.RefreshToken == a.RefreshToken {
		t.Fatalf("second rotation: %+v, %v", c, err)
	}

	// Generation 1 is now two generations old: that is reuse, and the session is revoked.
	if _, err := svc.Refresh(ctx, gen1); codeOf(err) != "refresh_reused" || kindOf(err) != apperr.Unauthenticated {
		t.Errorf("reuse: %v, want unauthenticated refresh_reused", err)
	}
	if _, err := svc.Refresh(ctx, c.RefreshToken); codeOf(err) != "session_ended" {
		t.Errorf("after reuse the current token must stop working: %v", err)
	}
	if _, err := svc.Authenticate(ctx, c.AccessToken); codeOf(err) != "session_ended" {
		t.Errorf("after reuse the access token must stop working: %v", err)
	}
}

func TestRefreshGraceLastsSixtySeconds(t *testing.T) {
	ctx := context.Background()
	svc, _, clk := newService(t)
	gen1 := mustSetup(t, svc).RefreshToken
	a, err := svc.Refresh(ctx, gen1)
	if err != nil {
		t.Fatal(err)
	}
	clk.now = t0.Add(auth.RefreshGrace)
	if b, err := svc.Refresh(ctx, gen1); err != nil || b.RefreshToken != a.RefreshToken {
		t.Errorf("60 s after the rotation: %+v, %v; want the current token", b, err)
	}
	clk.now = t0.Add(auth.RefreshGrace + time.Second)
	if _, err := svc.Refresh(ctx, gen1); codeOf(err) != "refresh_reused" {
		t.Errorf("61 s after the rotation: %v, want refresh_reused", err)
	}
	if _, err := svc.Refresh(ctx, a.RefreshToken); codeOf(err) != "session_ended" {
		t.Errorf("the session must be revoked: %v", err)
	}
}

func TestRefreshRejectsBadAndExpiredTokens(t *testing.T) {
	ctx := context.Background()
	svc, _, clk := newService(t)
	admin := mustSetup(t, svc)
	if _, err := svc.Refresh(ctx, "sfr_garbage"); codeOf(err) != "invalid_refresh_token" {
		t.Errorf("garbage: %v", err)
	}
	if _, err := svc.Refresh(ctx, admin.AccessToken); codeOf(err) != "invalid_refresh_token" {
		t.Errorf("an access token: %v", err)
	}
	clk.now = t0.Add(1440*time.Hour + time.Second)
	if _, err := svc.Refresh(ctx, admin.RefreshToken); codeOf(err) != "session_ended" {
		t.Errorf("after the session expired: %v", err)
	}
}

func TestAuthenticateFollowsTheSession(t *testing.T) {
	ctx := context.Background()
	svc, _, clk := newService(t)
	admin := mustSetup(t, svc)
	p, err := svc.Authenticate(ctx, admin.AccessToken)
	if err != nil || p != principalOf(admin) {
		t.Fatalf("Authenticate = %+v, %v", p, err)
	}
	if ok, err := svc.SessionActive(ctx, p.SessionID); err != nil || !ok {
		t.Errorf("SessionActive = %v, %v", ok, err)
	}
	if _, err := svc.Authenticate(ctx, "not-a-token"); codeOf(err) != "invalid_token" {
		t.Errorf("garbage: %v", err)
	}
	clk.now = t0.Add(15 * time.Minute)
	if _, err := svc.Authenticate(ctx, admin.AccessToken); codeOf(err) != "invalid_token" {
		t.Errorf("expired: %v", err)
	}
	clk.now = t0
	if err := svc.Logout(ctx, p); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Authenticate(ctx, admin.AccessToken); codeOf(err) != "session_ended" || kindOf(err) != apperr.Unauthenticated {
		t.Errorf("after logout: %v", err)
	}
	if ok, _ := svc.SessionActive(ctx, p.SessionID); ok {
		t.Error("SessionActive after logout must be false")
	}
}

func TestAuthenticateReadsTheCurrentRole(t *testing.T) {
	ctx := context.Background()
	svc, _, _ := newService(t)
	actor := principalOf(mustSetup(t, svc))
	bob, err := svc.CreateUser(ctx, auth.NewUser{Email: "bob@example.com", Name: "Bob", Password: "12345678", Role: auth.RoleUser})
	if err != nil {
		t.Fatal(err)
	}
	s, err := svc.Login(ctx, "bob@example.com", "12345678", phone)
	if err != nil {
		t.Fatal(err)
	}
	admin := auth.RoleAdmin
	if _, err := svc.UpdateUser(ctx, actor, bob.ID, auth.UserChanges{Role: &admin}); err != nil {
		t.Fatal(err)
	}
	if p, err := svc.Authenticate(ctx, s.AccessToken); err != nil || p.Role != auth.RoleAdmin {
		t.Errorf("after promotion: %+v, %v; want role admin without signing in again", p, err)
	}
}

func TestCreateUserValidates(t *testing.T) {
	ctx := context.Background()
	svc, _, _ := newService(t)
	mustSetup(t, svc)
	good := auth.NewUser{Email: "bob@example.com", Name: "Bob", Password: "12345678", Role: auth.RoleUser, Locale: "en"}
	cases := map[string]struct {
		mutate func(*auth.NewUser)
		code   string
	}{
		"email without at":   {func(u *auth.NewUser) { u.Email = "bob.example.com" }, "invalid_email"},
		"email with a space": {func(u *auth.NewUser) { u.Email = "bob smith@example.com" }, "invalid_email"},
		"blank name":         {func(u *auth.NewUser) { u.Name = "   " }, "invalid_name"},
		"short password":     {func(u *auth.NewUser) { u.Password = "1234567" }, "invalid_password"},
		"long password":      {func(u *auth.NewUser) { u.Password = strings.Repeat("x", 1025) }, "invalid_password"},
		"unknown role":       {func(u *auth.NewUser) { u.Role = "root" }, "invalid_role"},
		"bad locale":         {func(u *auth.NewUser) { u.Locale = "not a language" }, "invalid_locale"},
		"email taken":        {func(u *auth.NewUser) { u.Email = "ANA@example.com" }, "email_taken"},
	}
	for name, tc := range cases {
		in := good
		tc.mutate(&in)
		if _, err := svc.CreateUser(ctx, in); codeOf(err) != tc.code {
			t.Errorf("%s: err = %v, want code %s", name, err, tc.code)
		}
	}
	u, err := svc.CreateUser(ctx, good)
	if err != nil || u.Email != "bob@example.com" || u.Role != auth.RoleUser || u.Disabled || u.ID.Version() != 7 {
		t.Errorf("CreateUser = %+v, %v", u, err)
	}
	in := good
	in.Email, in.Locale = "carla@example.com", ""
	if u, err := svc.CreateUser(ctx, in); err != nil || u.Locale != "en" {
		t.Errorf("empty locale: %+v, %v; want en", u, err)
	}
	in.Email, in.Password = "dora@example.com", "senha com acentuação ✓" // 8+ characters, multibyte
	if _, err := svc.CreateUser(ctx, in); err != nil {
		t.Errorf("multibyte password: %v", err)
	}
}

func TestLastAdminCannotBeDemotedOrDisabled(t *testing.T) {
	ctx := context.Background()
	svc, _, _ := newService(t)
	admin := mustSetup(t, svc)
	actor := principalOf(admin)
	user, yes := auth.RoleUser, true
	if _, err := svc.UpdateUser(ctx, actor, admin.User.ID, auth.UserChanges{Role: &user}); codeOf(err) != "last_admin" {
		t.Errorf("demote the only admin: %v", err)
	}
	if _, err := svc.UpdateUser(ctx, actor, admin.User.ID, auth.UserChanges{Disabled: &yes}); codeOf(err) != "last_admin" {
		t.Errorf("disable the only admin: %v", err)
	}
	if _, err := svc.CreateUser(ctx, auth.NewUser{Email: "bia@example.com", Name: "Bia", Password: "12345678", Role: auth.RoleAdmin}); err != nil {
		t.Fatal(err)
	}
	if u, err := svc.UpdateUser(ctx, actor, admin.User.ID, auth.UserChanges{Role: &user}); err != nil || u.Role != auth.RoleUser {
		t.Errorf("with a second admin: %+v, %v", u, err)
	}
	name := "x"
	if _, err := svc.UpdateUser(ctx, actor, uuid.New(), auth.UserChanges{Name: &name}); codeOf(err) != "user_not_found" {
		t.Errorf("unknown user: %v", err)
	}
}

func TestDisablingOrResettingAUserEndsTheirSessions(t *testing.T) {
	ctx := context.Background()
	svc, _, _ := newService(t)
	actor := principalOf(mustSetup(t, svc))
	bob, _ := svc.CreateUser(ctx, auth.NewUser{Email: "bob@example.com", Name: "Bob", Password: "12345678", Role: auth.RoleUser})
	s1, _ := svc.Login(ctx, "bob@example.com", "12345678", phone)

	yes, no := true, false
	if u, err := svc.UpdateUser(ctx, actor, bob.ID, auth.UserChanges{Disabled: &yes}); err != nil || !u.Disabled {
		t.Fatalf("disable: %+v, %v", u, err)
	}
	if _, err := svc.Authenticate(ctx, s1.AccessToken); codeOf(err) != "session_ended" {
		t.Errorf("disabled user's token: %v", err)
	}
	if _, err := svc.Login(ctx, "bob@example.com", "12345678", phone); codeOf(err) != "account_disabled" {
		t.Errorf("disabled user's login: %v", err)
	}
	if _, err := svc.UpdateUser(ctx, actor, bob.ID, auth.UserChanges{Disabled: &no}); err != nil {
		t.Fatal(err)
	}
	s2, err := svc.Login(ctx, "bob@example.com", "12345678", phone)
	if err != nil {
		t.Fatalf("enabled again: %v", err)
	}
	pw := "a brand new password"
	if _, err := svc.UpdateUser(ctx, actor, bob.ID, auth.UserChanges{Password: &pw}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Authenticate(ctx, s2.AccessToken); codeOf(err) != "session_ended" {
		t.Errorf("after an admin reset the password: %v", err)
	}
	if _, err := svc.Login(ctx, "bob@example.com", pw, phone); err != nil {
		t.Errorf("login with the new password: %v", err)
	}
}

func TestUpdateMe(t *testing.T) {
	ctx := context.Background()
	svc, _, _ := newService(t)
	admin := mustSetup(t, svc)
	other, _ := svc.Login(ctx, "ana@example.com", anaPassword, phone)
	p := principalOf(admin)

	name := "Ana Maria"
	if u, err := svc.UpdateMe(ctx, p, auth.MeChanges{Name: &name}); err != nil || u.Name != "Ana Maria" {
		t.Errorf("rename: %+v, %v", u, err)
	}
	newPw, wrong, cur := "a much better passphrase", "nope", anaPassword
	if _, err := svc.UpdateMe(ctx, p, auth.MeChanges{NewPassword: &newPw}); codeOf(err) != "current_password_required" {
		t.Errorf("without the current password: %v", err)
	}
	if _, err := svc.UpdateMe(ctx, p, auth.MeChanges{CurrentPassword: &wrong, NewPassword: &newPw}); codeOf(err) != "wrong_password" || kindOf(err) != apperr.Invalid {
		t.Errorf("wrong current password: %v, want invalid wrong_password (a 401 would sign the app out)", err)
	}
	if _, err := svc.UpdateMe(ctx, p, auth.MeChanges{CurrentPassword: &cur, NewPassword: &newPw}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Authenticate(ctx, admin.AccessToken); err != nil {
		t.Errorf("the session that changed the password must stay: %v", err)
	}
	if _, err := svc.Authenticate(ctx, other.AccessToken); codeOf(err) != "session_ended" {
		t.Errorf("the other sessions must end: %v", err)
	}
	if _, err := svc.Login(ctx, "ana@example.com", anaPassword, phone); codeOf(err) != "invalid_credentials" {
		t.Errorf("old password: %v", err)
	}
	if _, err := svc.Login(ctx, "ana@example.com", newPw, phone); err != nil {
		t.Errorf("new password: %v", err)
	}
}

func TestSessionsListAndRevoke(t *testing.T) {
	ctx := context.Background()
	svc, _, clk := newService(t)
	a := mustSetup(t, svc)
	clk.now = t0.Add(time.Minute)
	b, _ := svc.Login(ctx, "ana@example.com", anaPassword, auth.Device{Name: "MacBook", Platform: "macos"})
	p := principalOf(a)

	list, err := svc.Sessions(ctx, p)
	if err != nil || len(list) != 2 || list[0].ID != b.Session.ID || list[1].ID != a.Session.ID {
		t.Fatalf("Sessions = %+v, %v; want the MacBook first", list, err)
	}
	if err := svc.RevokeSession(ctx, p, b.Session.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Authenticate(ctx, b.AccessToken); codeOf(err) != "session_ended" {
		t.Errorf("revoked session: %v", err)
	}
	if err := svc.RevokeSession(ctx, p, b.Session.ID); codeOf(err) != "session_not_found" {
		t.Errorf("revoking twice: %v", err)
	}
	bob, _ := svc.CreateUser(ctx, auth.NewUser{Email: "bob@example.com", Name: "Bob", Password: "12345678", Role: auth.RoleUser})
	bs, _ := svc.Login(ctx, "bob@example.com", "12345678", phone)
	if err := svc.RevokeSession(ctx, p, bs.Session.ID); codeOf(err) != "session_not_found" || kindOf(err) != apperr.NotFound {
		t.Errorf("another user's session: %v", err)
	}
	if list, _ := svc.Sessions(ctx, auth.Principal{UserID: bob.ID}); len(list) != 1 {
		t.Errorf("bob's sessions = %+v", list)
	}
}

func TestOnUserCreatedRunsInTheSameTransaction(t *testing.T) {
	ctx := context.Background()
	svc, st, _ := newService(t)
	var seen []string
	svc.OnUserCreated(func(ctx context.Context, tx pgx.Tx, u auth.User) error {
		seen = append(seen, u.Email)
		if u.Email == "fail@example.com" {
			return errors.New("hook failed")
		}
		return nil
	})
	mustSetup(t, svc)
	if _, err := svc.CreateUser(ctx, auth.NewUser{Email: "fail@example.com", Name: "F", Password: "12345678", Role: auth.RoleUser}); err == nil {
		t.Fatal("a failing hook must fail CreateUser")
	}
	if _, err := st.Queries().GetUserByEmail(ctx, "fail@example.com"); !errors.Is(err, pgx.ErrNoRows) {
		t.Errorf("the user must not exist after the hook failed: %v", err)
	}
	if strings.Join(seen, ",") != "ana@example.com,fail@example.com" {
		t.Errorf("hook saw %v", seen)
	}
}

func TestListUsersPages(t *testing.T) {
	ctx := context.Background()
	svc, _, _ := newService(t)
	mustSetup(t, svc)
	for _, e := range []string{"b@example.com", "c@example.com"} {
		if _, err := svc.CreateUser(ctx, auth.NewUser{Email: e, Name: e, Password: "12345678", Role: auth.RoleUser}); err != nil {
			t.Fatal(err)
		}
	}
	var emails []string
	cursor := ""
	for range 3 {
		page, next, err := svc.ListUsers(ctx, cursor, 2)
		if err != nil {
			t.Fatal(err)
		}
		for _, u := range page {
			emails = append(emails, u.Email)
		}
		if next == "" {
			break
		}
		cursor = next
	}
	if strings.Join(emails, " ") != "ana@example.com b@example.com c@example.com" {
		t.Errorf("users = %v, want the oldest first", emails)
	}
	if _, _, err := svc.ListUsers(ctx, "%%%", 2); codeOf(err) != "invalid_cursor" {
		t.Errorf("bad cursor: %v", err)
	}
}
