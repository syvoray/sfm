// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

// Package secrets derives purpose-specific keys from the master key (SFM_SECRET_KEY) and seals
// small values with them.
package secrets

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"fmt"
)

// MinMasterLen is the shortest master key New accepts.
const MinMasterLen = 32

const (
	nonceLen = 12
	tagLen   = 16
)

// Keyring derives purpose-specific keys from SFM_SECRET_KEY with HKDF-SHA256.
type Keyring struct {
	master []byte
}

// New returns a Keyring over a copy of master. It fails when master is shorter than 32 bytes.
func New(master []byte) (*Keyring, error) {
	if len(master) < MinMasterLen {
		return nil, fmt.Errorf("secrets: the master key has %d bytes, want at least %d", len(master), MinMasterLen)
	}
	return &Keyring{master: append([]byte(nil), master...)}, nil
}

// Derive is HKDF-SHA256 with no salt and info "sfm:"+purpose. n is at most 8160; a larger n is a
// programming error and panics.
func (k *Keyring) Derive(purpose string, n int) []byte {
	key, err := hkdf.Key(sha256.New, k.master, nil, "sfm:"+purpose, n)
	if err != nil {
		panic(fmt.Sprintf("secrets: derive %d bytes for %q: %v", n, purpose, err))
	}
	return key
}

// Seal encrypts plaintext with AES-256-GCM under the key of purpose and returns
// nonce || ciphertext || tag, with a random 12-byte nonce.
func (k *Keyring) Seal(purpose string, plaintext []byte) ([]byte, error) {
	aead, err := k.aead(purpose)
	if err != nil {
		return nil, err
	}
	nonce := make([]byte, nonceLen, nonceLen+len(plaintext)+tagLen)
	if _, err := rand.Read(nonce); err != nil {
		return nil, fmt.Errorf("secrets: nonce: %w", err)
	}
	return aead.Seal(nonce, nonce, plaintext, nil), nil
}

// ErrOpen is returned when a sealed value is truncated, was tampered with, or was sealed under
// another key or purpose.
var ErrOpen = errors.New("secrets: the sealed value cannot be opened")

// Open reverses Seal for the same purpose.
func (k *Keyring) Open(purpose string, sealed []byte) ([]byte, error) {
	if len(sealed) < nonceLen+tagLen {
		return nil, ErrOpen
	}
	aead, err := k.aead(purpose)
	if err != nil {
		return nil, err
	}
	plaintext, err := aead.Open(nil, sealed[:nonceLen], sealed[nonceLen:], nil)
	if err != nil {
		return nil, ErrOpen
	}
	return plaintext, nil
}

func (k *Keyring) aead(purpose string) (cipher.AEAD, error) {
	block, err := aes.NewCipher(k.Derive(purpose, 32))
	if err != nil {
		return nil, fmt.Errorf("secrets: cipher: %w", err)
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, fmt.Errorf("secrets: gcm: %w", err)
	}
	return aead, nil
}
