// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package httpapi_test

import (
	"bytes"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"

	"github.com/syvoray/sfm/server/internal/httpapi"
	"github.com/syvoray/sfm/server/internal/httpapi/gen"
	"github.com/syvoray/sfm/server/internal/metrics"
)

func TestSetupFlow(t *testing.T) {
	e := newTestEnv(t)
	if st := decode[gen.SetupStatus](t, e.call("GET", "/v1/setup", "", nil), 200); !st.Needed {
		t.Fatal("a fresh server must require setup")
	}
	s := e.setup()
	if s.TokenType != "Bearer" || s.User.Role != gen.UserRoleAdmin || s.User.Email != "admin@example.com" ||
		s.User.Locale != "pt-BR" || !s.Session.Current || s.Session.Platform != gen.PlatformLinux ||
		s.ExpiresIn < 890 || s.ExpiresIn > 900 || !strings.HasPrefix(s.RefreshToken, "sfr_") {
		t.Errorf("session = %+v", s)
	}
	if st := decode[gen.SetupStatus](t, e.call("GET", "/v1/setup", "", nil), 200); st.Needed {
		t.Error("setup must not be required any more")
	}
	again := e.call("POST", "/v1/setup", "", map[string]any{
		"email": "x@example.com", "name": "X", "password": "12345678", "device_name": "t", "platform": "linux",
	})
	if code := problemCode(t, again, 409); code != "setup_done" {
		t.Errorf("second setup: code = %q", code)
	}
}

func TestLoginMeRefreshLogout(t *testing.T) {
	e := newTestEnv(t)
	e.setup()
	s := e.login(" ADMIN@example.com", adminPassword)
	if me := decode[gen.User](t, e.call("GET", "/v1/me", s.AccessToken, nil), 200); me.Email != "admin@example.com" {
		t.Errorf("me = %+v", me)
	}
	r := decode[gen.AuthSession](t, e.call("POST", "/v1/auth/refresh", "", map[string]any{"refresh_token": s.RefreshToken}), 200)
	if r.RefreshToken == s.RefreshToken || r.Session.Id != s.Session.Id || r.AccessToken == "" {
		t.Errorf("refresh = %+v", r)
	}
	if rec := e.call("POST", "/v1/auth/logout", r.AccessToken, nil); rec.Code != http.StatusNoContent {
		t.Fatalf("logout = %d", rec.Code)
	}
	rec := e.call("GET", "/v1/me", r.AccessToken, nil)
	if code := problemCode(t, rec, 401); code != "unauthenticated" || rec.Header().Get("WWW-Authenticate") != "Bearer" {
		t.Errorf("after logout: code %q, WWW-Authenticate %q", code, rec.Header().Get("WWW-Authenticate"))
	}
	bad := e.call("POST", "/v1/auth/login", "", map[string]any{"email": "admin@example.com", "password": "nope", "device_name": "t", "platform": "linux"})
	if code := problemCode(t, bad, 401); code != "invalid_credentials" {
		t.Errorf("wrong password: code %q", code)
	}
}

func TestProtectedRoutesNeedABearerToken(t *testing.T) {
	e := newTestEnv(t)
	e.setup()
	routes := []struct {
		method, path string
		body         any
	}{
		{"GET", "/v1/me", nil}, {"PATCH", "/v1/me", map[string]any{"name": "x"}}, {"GET", "/v1/me/sessions", nil},
		{"POST", "/v1/auth/logout", nil}, {"GET", "/v1/admin/users", nil},
	}
	for _, r := range routes {
		for _, token := range []string{"", "not-a-token"} {
			if code := problemCode(t, e.call(r.method, r.path, token, r.body), 401); code != "unauthenticated" {
				t.Errorf("%s %s with token %q: code %q", r.method, r.path, token, code)
			}
		}
	}
}

func TestDatabaseDownIs503NotLogout(t *testing.T) {
	var logs bytes.Buffer
	e := newTestEnv(t, func(d *httpapi.Deps) { d.Logger = slog.New(slog.NewJSONHandler(&logs, nil)) })
	s := e.setup()
	e.st.Close() // the database goes away while the user holds a valid token
	rec := e.call("GET", "/v1/me", s.AccessToken, nil)
	if code := problemCode(t, rec, 503); code != "unavailable" {
		t.Errorf("code = %q, want unavailable: a 401 would make the app throw the session away", code)
	}
	if rec.Header().Get("WWW-Authenticate") != "" {
		t.Error("a 503 must not ask for credentials")
	}
	if !strings.Contains(logs.String(), `"level":"ERROR"`) {
		t.Errorf("the cause of the 503 must reach Deps.Logger at Error level:\n%s", logs.String())
	}
}

func TestFailedLoginsAreRateLimited(t *testing.T) {
	e := newTestEnv(t)
	e.setup()
	bad := map[string]any{"email": "admin@example.com", "password": "wrong", "device_name": "t", "platform": "linux"}
	for i := range 3 {
		if rec := e.call("POST", "/v1/auth/login", "", bad); rec.Code != 401 {
			t.Fatalf("attempt %d = %d, want 401", i+1, rec.Code)
		}
	}
	rec := e.call("POST", "/v1/auth/login", "", bad)
	if code := problemCode(t, rec, 429); code != "rate_limited" || rec.Header().Get("Retry-After") != "6" {
		t.Errorf("fourth attempt: code %q, Retry-After %q; want rate_limited and 6", code, rec.Header().Get("Retry-After"))
	}
	good := request("POST", "/v1/auth/login", "", map[string]any{"email": "admin@example.com", "password": adminPassword, "device_name": "t", "platform": "linux"})
	good.RemoteAddr = "198.51.100.7:4000"
	other := httptest.NewRecorder()
	e.h.ServeHTTP(other, good)
	if other.Code != 200 {
		t.Errorf("another address must not be limited: %d", other.Code)
	}
}

func TestRateLimitTrustsForwardedForOnlyBehindAProxy(t *testing.T) {
	bad := map[string]any{"email": "admin@example.com", "password": "wrong", "device_name": "t", "platform": "linux"}
	attempt := func(e *testEnv, forwardedFor string) int {
		req := request("POST", "/v1/auth/login", "", bad) // httptest requests come from 192.0.2.1
		req.Header.Set("X-Forwarded-For", forwardedFor)
		rec := httptest.NewRecorder()
		e.h.ServeHTTP(rec, req)
		return rec.Code
	}

	direct := newTestEnv(t)
	direct.setup()
	for _, ip := range []string{"198.51.100.1", "198.51.100.2", "198.51.100.3"} {
		attempt(direct, ip)
	}
	if code := attempt(direct, "198.51.100.4"); code != 429 {
		t.Errorf("without a trusted proxy, a forged X-Forwarded-For escaped the limit: %d", code)
	}

	proxied := newTestEnv(t, func(d *httpapi.Deps) { d.TrustedProxies = []netip.Prefix{netip.MustParsePrefix("192.0.2.0/24")} })
	proxied.setup()
	for range 3 {
		attempt(proxied, "198.51.100.1")
	}
	if code := attempt(proxied, "198.51.100.1"); code != 429 {
		t.Errorf("behind the proxy, the fourth failure of one client = %d, want 429", code)
	}
	if code := attempt(proxied, "198.51.100.2"); code != 401 {
		t.Errorf("behind the proxy, another client = %d, want 401", code)
	}
}

func TestAccessLogRecordsTheClientIP(t *testing.T) {
	var logs bytes.Buffer
	e := newTestEnv(t, func(d *httpapi.Deps) {
		d.Logger = slog.New(slog.NewJSONHandler(&logs, nil))
		d.TrustedProxies = []netip.Prefix{netip.MustParsePrefix("192.0.2.0/24")}
	})
	req := request("GET", "/v1/server-info", "", nil)
	req.Header.Set("X-Forwarded-For", "198.51.100.1")
	e.h.ServeHTTP(httptest.NewRecorder(), req)
	if !strings.Contains(logs.String(), `"client_ip":"198.51.100.1"`) {
		t.Errorf("the access log must carry ClientIP:\n%s", logs.String())
	}
}

func TestSuccessfulLoginsDoNotSpendTheBudget(t *testing.T) {
	e := newTestEnv(t)
	e.setup()
	for range 6 {
		e.login("admin@example.com", adminPassword)
	}
}

func TestAuthAttemptsAreCounted(t *testing.T) {
	reg := metrics.New()
	e := newTestEnv(t, func(d *httpapi.Deps) { d.Metrics = reg })
	e.setup()
	e.login("admin@example.com", adminPassword)
	bad := map[string]any{"email": "admin@example.com", "password": "wrong", "device_name": "t", "platform": "linux"}
	for range 4 {
		e.call("POST", "/v1/auth/login", "", bad)
	}
	rec := httptest.NewRecorder()
	reg.Handler().ServeHTTP(rec, httptest.NewRequest("GET", "/metrics", nil))
	for _, want := range []string{
		`sfm_auth_attempts_total{op="setup",result="ok"} 1`,
		`sfm_auth_attempts_total{op="login",result="ok"} 1`,
		`sfm_auth_attempts_total{op="login",result="rejected"} 3`,
		`sfm_auth_attempts_total{op="login",result="limited"} 1`,
	} {
		if !strings.Contains(rec.Body.String(), want) {
			t.Errorf("missing %s in:\n%s", want, rec.Body.String())
		}
	}
}

func TestSessionsRoutes(t *testing.T) {
	e := newTestEnv(t)
	a := e.setup()
	b := e.login("admin@example.com", adminPassword)
	page := decode[gen.SessionPage](t, e.call("GET", "/v1/me/sessions", a.AccessToken, nil), 200)
	if len(page.Items) != 2 || page.NextCursor != nil {
		t.Fatalf("sessions = %+v", page)
	}
	for _, s := range page.Items {
		if s.Current != (s.Id == a.Session.Id) {
			t.Errorf("session %v: current = %v", s.Id, s.Current)
		}
	}
	if rec := e.call("DELETE", "/v1/me/sessions/"+b.Session.Id.String(), a.AccessToken, nil); rec.Code != http.StatusNoContent {
		t.Fatalf("revoke = %d", rec.Code)
	}
	if rec := e.call("GET", "/v1/me", b.AccessToken, nil); rec.Code != 401 {
		t.Errorf("revoked session still works: %d", rec.Code)
	}
	if code := problemCode(t, e.call("DELETE", "/v1/me/sessions/"+b.Session.Id.String(), a.AccessToken, nil), 404); code != "session_not_found" {
		t.Errorf("revoke twice: code %q", code)
	}
}

func TestUpdateMeRoute(t *testing.T) {
	e := newTestEnv(t)
	a := e.setup()
	u := decode[gen.User](t, e.call("PATCH", "/v1/me", a.AccessToken, map[string]any{"name": "Root", "locale": "en-us"}), 200)
	if u.Name != "Root" || u.Locale != "en-US" {
		t.Errorf("user = %+v", u)
	}
	rec := e.call("PATCH", "/v1/me", a.AccessToken, map[string]any{"current_password": "nope", "new_password": "another long password"})
	if code := problemCode(t, rec, 422); code != "wrong_password" {
		t.Errorf("wrong current password: code %q", code)
	}
}

// An IPv6 client usually holds a whole /64: rotating addresses inside it must not reset the limit.
func TestRateLimitGroupsAnIPv6ClientByItsSlash64(t *testing.T) {
	e := newTestEnv(t, func(d *httpapi.Deps) { d.TrustedProxies = []netip.Prefix{netip.MustParsePrefix("192.0.2.0/24")} })
	e.setup()
	bad := map[string]any{"email": "admin@example.com", "password": "wrong", "device_name": "t", "platform": "linux"}
	attempt := func(ip string) int {
		req := request("POST", "/v1/auth/login", "", bad)
		req.Header.Set("X-Forwarded-For", ip)
		rec := httptest.NewRecorder()
		e.h.ServeHTTP(rec, req)
		return rec.Code
	}
	for _, ip := range []string{"2001:db8:1:2::1", "2001:db8:1:2::2", "2001:db8:1:2:ffff::3"} {
		attempt(ip)
	}
	if code := attempt("2001:db8:1:2::4"); code != 429 {
		t.Errorf("fourth failure inside one /64 = %d, want 429", code)
	}
	if code := attempt("2001:db8:1:3::1"); code != 401 {
		t.Errorf("another /64 = %d, want 401", code)
	}
}

// JSON bodies are small: a huge one is refused before anything decodes or hashes it.
func TestOversizedJSONBodiesAreRefused(t *testing.T) {
	e := newTestEnv(t)
	huge := map[string]any{"email": "a@example.com", "password": strings.Repeat("x", 2<<20), "device_name": "t", "platform": "linux"}
	if code := problemCode(t, e.call("POST", "/v1/auth/login", "", huge), 413); code != "body_too_large" {
		t.Errorf("a 2 MiB login body: code %q, want body_too_large", code)
	}
}

// A stolen session must not become an unlimited oracle for the account's password.
func TestWrongCurrentPasswordsAreRateLimited(t *testing.T) {
	e := newTestEnv(t)
	a := e.setup()
	change := map[string]any{"current_password": "nope", "new_password": "another long password"}
	for i := range 3 {
		if code := problemCode(t, e.call("PATCH", "/v1/me", a.AccessToken, change), 422); code != "wrong_password" {
			t.Fatalf("attempt %d: code %q", i+1, code)
		}
	}
	if code := problemCode(t, e.call("PATCH", "/v1/me", a.AccessToken, change), 429); code != "rate_limited" {
		t.Errorf("fourth wrong current password: code %q, want rate_limited", code)
	}
}
