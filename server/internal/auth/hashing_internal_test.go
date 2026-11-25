// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package auth

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/syvoray/sfm/server/internal/apperr"
	"github.com/syvoray/sfm/server/internal/secrets"
	"github.com/syvoray/sfm/server/internal/store"
	"github.com/syvoray/sfm/server/internal/testutil/pgtest"
)

// takeAllHashSlots holds every argon2 slot until the test ends, and shortens the wait for one.
func takeAllHashSlots(t *testing.T) {
	t.Helper()
	oldWait := hashWait
	hashWait = 50 * time.Millisecond
	for range cap(hashSlots) {
		hashSlots <- struct{}{}
	}
	t.Cleanup(func() {
		for range cap(hashSlots) {
			<-hashSlots
		}
		hashWait = oldWait
	})
}

func kindOfErr(err error) apperr.Kind {
	var ae *apperr.Error
	if errors.As(err, &ae) {
		return ae.Kind
	}
	return ""
}

// Each argon2id hash takes 64 MiB: the hashes running at once are bounded, and a request that
// cannot get a slot in time answers 503 instead of piling up memory until the host runs out.
func TestPasswordHashesRunInBoundedSlots(t *testing.T) {
	hash, err := HashPassword("correct horse battery staple")
	if err != nil {
		t.Fatal(err)
	}
	takeAllHashSlots(t)
	if _, err := VerifyPassword(hash, "correct horse battery staple"); kindOfErr(err) != apperr.Unavailable {
		t.Errorf("VerifyPassword with every slot busy = %v, want unavailable", err)
	}
	if _, err := HashPassword("another password"); kindOfErr(err) != apperr.Unavailable {
		t.Errorf("HashPassword with every slot busy = %v, want unavailable", err)
	}
}

// A password no account can have (longer than any the server stores) is refused before it is
// hashed: hashing megabytes per request would be free work for an attacker.
func TestLoginRefusesOverlongPasswordsWithoutHashing(t *testing.T) {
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
	kr, err := secrets.New(make([]byte, 32))
	if err != nil {
		t.Fatal(err)
	}
	svc := NewService(st, NewTokens(kr, 15*time.Minute), time.Hour)
	if _, err := svc.CreateUser(ctx, NewUser{Email: "a@example.com", Name: "A", Password: "12345678", Role: RoleUser}); err != nil {
		t.Fatal(err)
	}
	takeAllHashSlots(t) // any hash now fails with unavailable
	_, err = svc.Login(ctx, "a@example.com", strings.Repeat("x", 5000), Device{Name: "t", Platform: "linux"})
	var ae *apperr.Error
	if !errors.As(err, &ae) || ae.Code != "invalid_credentials" {
		t.Errorf("Login with a 5000-byte password = %v, want invalid_credentials without hashing", err)
	}
}
