// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package auth_test

import (
	"strings"
	"testing"

	"github.com/syvoray/sfm/server/internal/auth"
)

func TestHashAndVerifyPassword(t *testing.T) {
	hash, err := auth.HashPassword("correct horse battery staple")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(hash, "$argon2id$v=19$m=65536,t=3,p=4$") {
		t.Errorf("hash = %q, want the argon2id PHC format with m=65536,t=3,p=4", hash)
	}
	if again, _ := auth.HashPassword("correct horse battery staple"); again == hash {
		t.Error("two hashes of one password must differ (random salt)")
	}
	if ok, err := auth.VerifyPassword(hash, "correct horse battery staple"); err != nil || !ok {
		t.Errorf("right password: %v, %v", ok, err)
	}
	if ok, err := auth.VerifyPassword(hash, "Correct horse battery staple"); err != nil || ok {
		t.Errorf("wrong password: %v, %v", ok, err)
	}
}

func TestVerifyUsesTheParametersStoredInTheHash(t *testing.T) {
	// Produced with m=19456,t=2,p=1 and the salt "0123456789abcdef": older or future parameters keep working.
	const stored = "$argon2id$v=19$m=19456,t=2,p=1$MDEyMzQ1Njc4OWFiY2RlZg$gy5SuVm5Z7Vw7keB9se9p87QGcomaseB/S2U1OhTsM0"
	if ok, err := auth.VerifyPassword(stored, "correct horse battery staple"); err != nil || !ok {
		t.Errorf("VerifyPassword = %v, %v", ok, err)
	}
}

func TestVerifyRejectsMalformedHashes(t *testing.T) {
	for _, bad := range []string{"", "plaintext", "$argon2i$v=19$m=65536,t=3,p=4$c2FsdA$aGFzaA", "$argon2id$v=19$m=0,t=3,p=4$c2FsdA$aGFzaA", "$argon2id$v=19$m=65536,t=3,p=4$!!$aGFzaA"} {
		if ok, err := auth.VerifyPassword(bad, "x"); err == nil || ok {
			t.Errorf("VerifyPassword(%q) = %v, %v; want an error", bad, ok, err)
		}
	}
}
