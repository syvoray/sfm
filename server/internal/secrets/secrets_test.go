// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package secrets_test

import (
	"bytes"
	"encoding/hex"
	"testing"

	"github.com/syvoray/sfm/server/internal/secrets"
)

func master() []byte {
	m := make([]byte, 32)
	for i := range m {
		m[i] = byte(i)
	}
	return m
}

func TestNewRejectsShortMaster(t *testing.T) {
	if _, err := secrets.New(make([]byte, 31)); err == nil {
		t.Error("a 31-byte master key must be rejected")
	}
	if _, err := secrets.New(make([]byte, 32)); err != nil {
		t.Errorf("a 32-byte master key must be accepted: %v", err)
	}
}

func TestDeriveIsStableAndBoundToPurpose(t *testing.T) {
	k, _ := secrets.New(master())
	got := hex.EncodeToString(k.Derive("access-token", 32))
	// HKDF-SHA256, no salt, info "sfm:access-token". Changing this breaks every token and every sealed credential.
	if want := "56efd6724aa00c54f95caef2cb52603d4393699aed044e19a0470bb9e632934e"; got != want {
		t.Errorf("Derive(access-token) = %s, want %s", got, want)
	}
	if bytes.Equal(k.Derive("access-token", 32), k.Derive("refresh-token", 32)) {
		t.Error("different purposes must give different keys")
	}
	if n := len(k.Derive("content-url", 48)); n != 48 {
		t.Errorf("len = %d, want 48", n)
	}
	other, _ := secrets.New(bytes.Repeat([]byte{9}, 32))
	if bytes.Equal(k.Derive("access-token", 32), other.Derive("access-token", 32)) {
		t.Error("different master keys must give different keys")
	}
}

func TestSealOpen(t *testing.T) {
	k, _ := secrets.New(master())
	a, err := k.Seal("ai-credentials", []byte("sk-test"))
	if err != nil {
		t.Fatal(err)
	}
	b, _ := k.Seal("ai-credentials", []byte("sk-test"))
	if bytes.Equal(a, b) {
		t.Error("two seals of the same value must differ (random nonce)")
	}
	if bytes.Contains(a, []byte("sk-test")) {
		t.Error("sealed value contains the plaintext")
	}
	if len(a) != 12+len("sk-test")+16 {
		t.Errorf("sealed length = %d, want nonce(12) + plaintext + tag(16)", len(a))
	}
	if got, err := k.Open("ai-credentials", a); err != nil || string(got) != "sk-test" {
		t.Errorf("Open = %q, %v", got, err)
	}
	if _, err := k.Open("content-url", a); err == nil {
		t.Error("opening with another purpose must fail")
	}
	a[len(a)-1] ^= 1
	if _, err := k.Open("ai-credentials", a); err == nil {
		t.Error("a tampered value must not open")
	}
	if _, err := k.Open("ai-credentials", []byte("short")); err == nil {
		t.Error("a truncated value must not open")
	}
}
