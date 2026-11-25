// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package auth_test

import (
	"bytes"
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/syvoray/sfm/server/internal/apperr"
	"github.com/syvoray/sfm/server/internal/auth"
	"github.com/syvoray/sfm/server/internal/secrets"
)

func keyring(t *testing.T, fill byte) *secrets.Keyring {
	t.Helper()
	k, err := secrets.New(bytes.Repeat([]byte{fill}, 32))
	if err != nil {
		t.Fatal(err)
	}
	return k
}

func kindOf(err error) apperr.Kind {
	var ae *apperr.Error
	if errors.As(err, &ae) {
		return ae.Kind
	}
	return ""
}

var (
	userID    = uuid.MustParse("018f3b5e-7c1a-7000-8000-0000000000a1")
	sessionID = uuid.MustParse("018f3b5e-7c1a-7000-8000-0000000000b2")
	nodeID    = uuid.MustParse("018f3b5e-7c1a-7000-8000-0000000000c3")
	versionID = uuid.MustParse("018f3b5e-7c1a-7000-8000-0000000000d4")
	t0        = time.Date(2026, 11, 22, 12, 0, 0, 0, time.UTC)
)

func TestPrincipalInContext(t *testing.T) {
	ctx := context.Background()
	if _, ok := auth.From(ctx); ok {
		t.Error("From on an empty context must report false")
	}
	if _, err := auth.Require(ctx); kindOf(err) != apperr.Unauthenticated {
		t.Errorf("Require without a principal = %v, want unauthenticated", err)
	}
	if _, err := auth.RequireAdmin(ctx); kindOf(err) != apperr.Unauthenticated {
		t.Errorf("RequireAdmin without a principal = %v, want unauthenticated", err)
	}
	user := auth.Principal{UserID: userID, SessionID: sessionID, Role: auth.RoleUser}
	ctx = auth.WithPrincipal(ctx, user)
	if got, ok := auth.From(ctx); !ok || got != user {
		t.Errorf("From = %+v, %v", got, ok)
	}
	if got, err := auth.Require(ctx); err != nil || got != user {
		t.Errorf("Require = %+v, %v", got, err)
	}
	if _, err := auth.RequireAdmin(ctx); kindOf(err) != apperr.Forbidden {
		t.Errorf("RequireAdmin for a plain user = %v, want forbidden", err)
	}
	admin := auth.Principal{UserID: userID, SessionID: sessionID, Role: auth.RoleAdmin}
	if got, err := auth.RequireAdmin(auth.WithPrincipal(ctx, admin)); err != nil || got != admin {
		t.Errorf("RequireAdmin for an admin = %+v, %v", got, err)
	}
}

func TestRequireReportsUnavailableWhenCheckFailed(t *testing.T) {
	cause := errors.New("dial tcp: connection refused")
	ctx := auth.WithFailure(context.Background(), cause)
	if _, ok := auth.From(ctx); ok {
		t.Error("From must report false when the check failed")
	}
	_, err := auth.Require(ctx)
	if kindOf(err) != apperr.Unavailable {
		t.Fatalf("Require = %v, want unavailable (a 401 here would log the user out)", err)
	}
	if !errors.Is(err, cause) {
		t.Error("the cause must be kept for the log")
	}
	if _, err := auth.RequireAdmin(ctx); kindOf(err) != apperr.Unavailable {
		t.Errorf("RequireAdmin = %v, want unavailable", err)
	}
}
