// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package auth_test

import (
	"encoding/base64"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/syvoray/sfm/server/internal/auth"
)

func tokensAt(t *testing.T, fill byte, now *time.Time) *auth.Tokens {
	tk := auth.NewTokens(keyring(t, fill), 15*time.Minute)
	tk.Now = func() time.Time { return *now }
	return tk
}

func TestAccessTokenRoundTrip(t *testing.T) {
	now := t0
	tk := tokensAt(t, 1, &now)
	token, exp := tk.Access(userID, sessionID)
	if !exp.Equal(t0.Add(15 * time.Minute)) {
		t.Errorf("expires at %v, want %v", exp, t0.Add(15*time.Minute))
	}
	if !strings.HasPrefix(token, "eyJhbGciOiJIUzI1NiIsInR5cCI6IkpXVCJ9.") || strings.Count(token, ".") != 2 {
		t.Errorf("token = %q, want a compact HS256 JWT", token)
	}
	claims, err := tk.ParseAccess(token)
	if err != nil || claims.UserID != userID || claims.SessionID != sessionID || !claims.ExpiresAt.Equal(exp) {
		t.Errorf("claims = %+v, %v", claims, err)
	}

	now = t0.Add(15*time.Minute - time.Second)
	if _, err := tk.ParseAccess(token); err != nil {
		t.Errorf("one second before expiry: %v", err)
	}
	now = t0.Add(15 * time.Minute)
	if _, err := tk.ParseAccess(token); !errors.Is(err, auth.ErrInvalidToken) {
		t.Errorf("at expiry: %v, want ErrInvalidToken", err)
	}
}

func TestAccessTokenRejectsForgeries(t *testing.T) {
	now := t0
	tk := tokensAt(t, 1, &now)
	token, _ := tk.Access(userID, sessionID)
	parts := strings.Split(token, ".")
	enc := base64.RawURLEncoding

	otherKey, _ := tokensAt(t, 2, &now).Access(userID, sessionID)
	swapped := parts[0] + "." + enc.EncodeToString([]byte(`{"sub":"`+uuid.NewString()+`","sid":"`+sessionID.String()+`","iat":1,"exp":9999999999}`)) + "." + parts[2]
	algNone := enc.EncodeToString([]byte(`{"alg":"none","typ":"JWT"}`)) + "." + parts[1] + "."
	otherHeader := enc.EncodeToString([]byte(`{"typ":"JWT","alg":"HS256"}`)) + "." + parts[1] + "." + parts[2]

	for name, forged := range map[string]string{
		"empty": "", "garbage": "abc", "two parts": parts[0] + "." + parts[1],
		"signed with another key": otherKey, "payload swapped": swapped,
		"alg none": algNone, "reordered header": otherHeader,
		"a refresh token": tk.Refresh(sessionID, 1),
	} {
		if _, err := tk.ParseAccess(forged); !errors.Is(err, auth.ErrInvalidToken) {
			t.Errorf("%s: err = %v, want ErrInvalidToken", name, err)
		}
	}
}

func TestRefreshTokenIsDerivedFromSessionAndGeneration(t *testing.T) {
	now := t0
	tk := tokensAt(t, 1, &now)
	first := tk.Refresh(sessionID, 1)
	if !strings.HasPrefix(first, "sfr_") {
		t.Errorf("token = %q, want the sfr_ prefix", first)
	}
	if tk.Refresh(sessionID, 1) != first {
		t.Error("the same session and generation must give the same token")
	}
	if tk.Refresh(sessionID, 2) == first || tk.Refresh(userID, 1) == first {
		t.Error("another generation or session must give another token")
	}
	id, gen, err := tk.ParseRefresh(tk.Refresh(sessionID, 7))
	if err != nil || id != sessionID || gen != 7 {
		t.Errorf("ParseRefresh = %v, %d, %v", id, gen, err)
	}
	for name, bad := range map[string]string{
		"empty": "", "no prefix": strings.TrimPrefix(first, "sfr_"), "truncated": first[:len(first)-2],
		"other key": tokensAt(t, 2, &now).Refresh(sessionID, 1), "flipped": first[:10] + "A" + first[11:],
	} {
		if _, _, err := tk.ParseRefresh(bad); !errors.Is(err, auth.ErrInvalidToken) {
			t.Errorf("%s: err = %v, want ErrInvalidToken", name, err)
		}
	}
}
