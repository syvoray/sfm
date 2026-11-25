// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package auth

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"golang.org/x/crypto/argon2"

	"github.com/syvoray/sfm/server/internal/apperr"
)

// The second recommendation of RFC 9106: about 25 ms per hash on a laptop.
const (
	argonMemoryKiB = 64 * 1024
	argonTime      = 3
	argonThreads   = 4
	argonSaltLen   = 16
	argonKeyLen    = 32
)

// Limits on the parameters VerifyPassword accepts from a stored hash.
const (
	maxArgonMemoryKiB = 1024 * 1024
	maxArgonTime      = 16
	minArgonSaltLen   = 8 // RFC 9106
	minArgonKeyLen    = 4 // RFC 9106
)

var errMalformedHash = errors.New("auth: malformed password hash")

// maxConcurrentHashes bounds the argon2id hashes running at once: each takes 64 MiB, and many
// simultaneous sign-ins must not run the host out of memory.
const maxConcurrentHashes = 4

var (
	hashSlots = make(chan struct{}, maxConcurrentHashes)
	// hashWait is how long a hash waits for a slot before the request gets a 503.
	hashWait = 5 * time.Second
)

// errBusy is what a password check answers when every slot stayed taken: try again soon.
var errBusy = apperr.New(apperr.Unavailable, "busy", "the server is busy checking passwords: try again in a moment")

// withHashSlot runs fn in one of the bounded slots.
func withHashSlot(fn func()) error {
	t := time.NewTimer(hashWait)
	defer t.Stop()
	select {
	case hashSlots <- struct{}{}:
	case <-t.C:
		return errBusy
	}
	defer func() { <-hashSlots }()
	fn()
	return nil
}

var b64 = base64.RawStdEncoding

// HashPassword returns an argon2id hash in PHC form: m=65536 KiB, t=3, p=4, 16-byte salt, 32-byte key.
func HashPassword(password string) (string, error) {
	salt := make([]byte, argonSaltLen)
	if _, err := rand.Read(salt); err != nil {
		return "", fmt.Errorf("auth: password salt: %w", err)
	}
	var key []byte
	if err := withHashSlot(func() {
		key = argon2.IDKey([]byte(password), salt, argonTime, argonMemoryKiB, argonThreads, argonKeyLen)
	}); err != nil {
		return "", err
	}
	return fmt.Sprintf("$argon2id$v=%d$m=%d,t=%d,p=%d$%s$%s",
		argon2.Version, argonMemoryKiB, argonTime, argonThreads, b64.EncodeToString(salt), b64.EncodeToString(key)), nil
}

// VerifyPassword checks password against a PHC argon2id hash with the parameters stored in it.
// A malformed hash is an error, not a mismatch.
func VerifyPassword(encoded, password string) (bool, error) {
	h, err := parseHash(encoded)
	if err != nil {
		return false, err
	}
	var got []byte
	if err := withHashSlot(func() {
		got = argon2.IDKey([]byte(password), h.salt, h.time, h.memory, h.threads, uint32(len(h.key)))
	}); err != nil {
		return false, err
	}
	return subtle.ConstantTimeCompare(got, h.key) == 1, nil
}

type argonHash struct {
	memory, time uint32
	threads      uint8
	salt, key    []byte
}

// parseHash reads "$argon2id$v=19$m=<m>,t=<t>,p=<p>$<salt>$<key>".
func parseHash(encoded string) (argonHash, error) {
	parts := strings.Split(encoded, "$")
	if len(parts) != 6 || parts[0] != "" || parts[1] != "argon2id" || parts[2] != "v="+strconv.Itoa(argon2.Version) {
		return argonHash{}, errMalformedHash
	}
	params := strings.Split(parts[3], ",")
	if len(params) != 3 {
		return argonHash{}, errMalformedHash
	}
	m, okM := param(params[0], "m=", 1, maxArgonMemoryKiB)
	t, okT := param(params[1], "t=", 1, maxArgonTime)
	p, okP := param(params[2], "p=", 1, 255)
	if !okM || !okT || !okP {
		return argonHash{}, errMalformedHash
	}
	salt, err := b64.DecodeString(parts[4])
	if err != nil || len(salt) < minArgonSaltLen {
		return argonHash{}, errMalformedHash
	}
	key, err := b64.DecodeString(parts[5])
	if err != nil || len(key) < minArgonKeyLen {
		return argonHash{}, errMalformedHash
	}
	return argonHash{memory: m, time: t, threads: uint8(p), salt: salt, key: key}, nil
}

func param(s, prefix string, lowest, highest uint64) (uint32, bool) {
	v, ok := strings.CutPrefix(s, prefix)
	if !ok {
		return 0, false
	}
	n, err := strconv.ParseUint(v, 10, 32)
	if err != nil || n < lowest || n > highest {
		return 0, false
	}
	return uint32(n), true
}
