// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package auth

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"math"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/syvoray/sfm/server/internal/secrets"
)

// ErrInvalidToken is returned for every token that is malformed, forged or expired.
var ErrInvalidToken = errors.New("auth: invalid token")

// jwtHeader is base64url({"alg":"HS256","typ":"JWT"}). It is the only header ParseAccess accepts:
// there is no algorithm negotiation.
const jwtHeader = "eyJhbGciOiJIUzI1NiIsInR5cCI6IkpXVCJ9"

// refreshPrefix starts every refresh token, so that one is never mistaken for an access token.
const refreshPrefix = "sfr_"

var b64url = base64.RawURLEncoding.Strict()

// Tokens issues and checks access tokens (HS256 JWT) and refresh tokens.
type Tokens struct {
	Now func() time.Time // the clock; time.Now unless a test replaces it

	accessKey  []byte
	refreshKey []byte
	accessTTL  time.Duration
}

// NewTokens derives the token keys from k (purposes "access-token" and "refresh-token").
func NewTokens(k *secrets.Keyring, accessTTL time.Duration) *Tokens {
	return &Tokens{
		Now:        time.Now,
		accessKey:  k.Derive("access-token", 32),
		refreshKey: k.Derive("refresh-token", 32),
		accessTTL:  accessTTL,
	}
}

// AccessClaims is what a valid access token says.
type AccessClaims struct {
	UserID    uuid.UUID
	SessionID uuid.UUID
	ExpiresAt time.Time
}

type accessPayload struct {
	Sub string `json:"sub"`
	Sid string `json:"sid"`
	Iat int64  `json:"iat"`
	Exp int64  `json:"exp"`
}

// Access returns a JWT for the session, valid for the access TTL (expiry truncated to the second).
func (t *Tokens) Access(userID, sessionID uuid.UUID) (token string, expiresAt time.Time) {
	now := t.Now()
	expiresAt = now.Add(t.accessTTL).Truncate(time.Second)
	payload, err := json.Marshal(accessPayload{
		Sub: userID.String(), Sid: sessionID.String(), Iat: now.Unix(), Exp: expiresAt.Unix(),
	})
	if err != nil {
		panic("auth: marshal access claims: " + err.Error()) // strings and integers always marshal
	}
	signed := jwtHeader + "." + b64url.EncodeToString(payload)
	return signed + "." + b64url.EncodeToString(sign(t.accessKey, []byte(signed))), expiresAt
}

// ParseAccess checks an access token. ErrInvalidToken for anything wrong or expired.
func (t *Tokens) ParseAccess(token string) (AccessClaims, error) {
	header, rest, ok := strings.Cut(token, ".")
	if !ok || header != jwtHeader {
		return AccessClaims{}, ErrInvalidToken
	}
	body, sig, ok := strings.Cut(rest, ".")
	if !ok || strings.Contains(sig, ".") {
		return AccessClaims{}, ErrInvalidToken
	}
	mac, err := b64url.DecodeString(sig)
	if err != nil || !hmac.Equal(mac, sign(t.accessKey, []byte(header+"."+body))) {
		return AccessClaims{}, ErrInvalidToken
	}
	raw, err := b64url.DecodeString(body)
	if err != nil {
		return AccessClaims{}, ErrInvalidToken
	}
	var p accessPayload
	if err := json.Unmarshal(raw, &p); err != nil {
		return AccessClaims{}, ErrInvalidToken
	}
	userID, errU := uuid.Parse(p.Sub)
	sessionID, errS := uuid.Parse(p.Sid)
	if errU != nil || errS != nil || userID == uuid.Nil || sessionID == uuid.Nil {
		return AccessClaims{}, ErrInvalidToken
	}
	expiresAt := time.Unix(p.Exp, 0).UTC()
	if !t.Now().Before(expiresAt) {
		return AccessClaims{}, ErrInvalidToken
	}
	return AccessClaims{UserID: userID, SessionID: sessionID, ExpiresAt: expiresAt}, nil
}

// refreshLen is session id (16) + generation (4) + MAC (32).
const refreshLen = 16 + 4 + sha256.Size

// Refresh derives the refresh token of a session generation; nothing about it is stored.
func (t *Tokens) Refresh(sessionID uuid.UUID, generation int32) string {
	raw := make([]byte, 0, refreshLen)
	raw = append(raw, sessionID[:]...)
	raw = binary.BigEndian.AppendUint32(raw, uint32(generation))
	raw = append(raw, t.refreshMAC(raw)...)
	return refreshPrefix + b64url.EncodeToString(raw)
}

// ParseRefresh checks a refresh token and returns its session and generation.
func (t *Tokens) ParseRefresh(token string) (sessionID uuid.UUID, generation int32, err error) {
	enc, ok := strings.CutPrefix(token, refreshPrefix)
	if !ok {
		return uuid.Nil, 0, ErrInvalidToken
	}
	raw, err := b64url.DecodeString(enc)
	if err != nil || len(raw) != refreshLen {
		return uuid.Nil, 0, ErrInvalidToken
	}
	body, mac := raw[:16+4], raw[16+4:]
	if !hmac.Equal(mac, t.refreshMAC(body)) {
		return uuid.Nil, 0, ErrInvalidToken
	}
	gen := binary.BigEndian.Uint32(body[16:])
	if gen < 1 || gen > math.MaxInt32 {
		return uuid.Nil, 0, ErrInvalidToken
	}
	return uuid.UUID(body[:16]), int32(gen), nil
}

// refreshMAC signs "refresh\x00" || session || generation.
func (t *Tokens) refreshMAC(body []byte) []byte {
	return sign(t.refreshKey, []byte("refresh\x00"), body)
}

func sign(key []byte, parts ...[]byte) []byte {
	m := hmac.New(sha256.New, key)
	for _, p := range parts {
		m.Write(p)
	}
	return m.Sum(nil)
}
