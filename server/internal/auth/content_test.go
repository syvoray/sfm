// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package auth_test

import (
	"errors"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/syvoray/sfm/server/internal/apperr"
	"github.com/syvoray/sfm/server/internal/auth"
)

func TestContentToken(t *testing.T) {
	now := t0
	signer := auth.NewContentSigner(keyring(t, 1), 6*time.Hour)
	signer.Now = func() time.Time { return now }
	token := signer.Token(userID, nodeID, versionID)

	get := func(target string) (auth.Principal, uuid.UUID, error) {
		return signer.CallerForContent(httptest.NewRequest("GET", target, nil), nodeID)
	}
	p, v, err := get("/v1/files/x/content?t=" + token)
	if err != nil || p != (auth.Principal{UserID: userID, Role: auth.RoleUser}) || v != versionID {
		t.Fatalf("valid token: %+v, %v, %v", p, v, err)
	}

	otherNode := uuid.MustParse("018f3b5e-7c1a-7000-8000-0000000000ff")
	if _, _, err := signer.CallerForContent(httptest.NewRequest("GET", "/x?t="+token, nil), otherNode); kindOf(err) != apperr.Unauthenticated {
		t.Errorf("token used on another node: %v, want unauthenticated", err)
	}
	for name, target := range map[string]string{
		"no token": "/x", "garbage": "/x?t=abc", "tampered": "/x?t=" + token[:20] + "A" + token[21:],
	} {
		if _, _, err := get(target); kindOf(err) != apperr.Unauthenticated {
			t.Errorf("%s: %v, want unauthenticated", name, err)
		}
	}
	otherKey := auth.NewContentSigner(keyring(t, 2), 6*time.Hour)
	if _, _, err := get("/x?t=" + otherKey.Token(userID, nodeID, versionID)); kindOf(err) != apperr.Unauthenticated {
		t.Errorf("token from another key: %v", err)
	}

	now = t0.Add(6*time.Hour - time.Second)
	if _, _, err := get("/x?t=" + token); err != nil {
		t.Errorf("one second before expiry: %v", err)
	}
	now = t0.Add(6 * time.Hour)
	if _, _, err := get("/x?t=" + token); kindOf(err) != apperr.Unauthenticated {
		t.Errorf("at expiry: %v, want unauthenticated", err)
	}
}

func TestCallerForContentPrefersTheBearerPrincipal(t *testing.T) {
	signer := auth.NewContentSigner(keyring(t, 1), 6*time.Hour)
	bearer := auth.Principal{UserID: userID, SessionID: sessionID, Role: auth.RoleAdmin}
	req := httptest.NewRequest("GET", "/x?t=garbage", nil)
	p, v, err := signer.CallerForContent(req.WithContext(auth.WithPrincipal(req.Context(), bearer)), nodeID)
	if err != nil || p != bearer || v != uuid.Nil {
		t.Errorf("bearer principal: %+v, %v, %v; want the principal and uuid.Nil", p, v, err)
	}
	down := req.WithContext(auth.WithFailure(req.Context(), errors.New("db down")))
	if _, _, err := signer.CallerForContent(down, nodeID); kindOf(err) != apperr.Unavailable {
		t.Errorf("failed session check: %v, want unavailable", err)
	}
}
