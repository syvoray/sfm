// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package auth

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/binary"
	"math"
	"net/http"
	"time"

	"github.com/google/uuid"

	"github.com/syvoray/sfm/server/internal/apperr"
	"github.com/syvoray/sfm/server/internal/secrets"
)

// contentLen is user (16) + version (16) + expiry (8) + MAC (32).
const contentLen = 16 + 16 + 8 + sha256.Size

// ContentSigner issues and checks the `t` query token of content and thumbnail URLs.
// It is built from secrets.Keyring (purpose "content-url") and SFM_CONTENT_URL_TTL.
type ContentSigner struct {
	Now func() time.Time

	key []byte
	ttl time.Duration
}

// NewContentSigner derives the content-URL key from k.
func NewContentSigner(k *secrets.Keyring, ttl time.Duration) *ContentSigner {
	return &ContentSigner{Now: time.Now, key: k.Derive("content-url", 32), ttl: ttl}
}

// Token authorizes one user to read one version of one node until the TTL passes.
// The node is not in the token: it comes from the route, so a token used on another node fails.
func (c *ContentSigner) Token(userID, nodeID, versionID uuid.UUID) string {
	expiry := c.Now().Add(c.ttl).Unix()
	raw := make([]byte, 0, contentLen)
	raw = append(raw, userID[:]...)
	raw = append(raw, versionID[:]...)
	raw = binary.BigEndian.AppendUint64(raw, uint64(expiry))
	raw = append(raw, c.mac(nodeID, raw)...)
	return b64url.EncodeToString(raw)
}

// CallerForContent resolves who is asking for a node's content or thumbnail: the bearer principal
// when there is one; otherwise the user of a valid `t` token issued for that node. versionID is the
// version the token was issued for, or uuid.Nil with a bearer principal. apperr.Unauthenticated otherwise.
// The version slot is opaque: nothing here looks the id up, so each caller checks it against what
// it serves (the content and thumbnail routes require a version of nodeID; the voice-note audio
// route of P05, which signs a note id in this slot, requires that note's id).
func (c *ContentSigner) CallerForContent(r *http.Request, nodeID uuid.UUID) (p Principal, versionID uuid.UUID, err error) {
	v := valueOf(r.Context())
	if v.failure != nil {
		return Principal{}, uuid.Nil, unavailable(v.failure)
	}
	if v.ok {
		return v.principal, uuid.Nil, nil
	}
	denied := apperr.New(apperr.Unauthenticated, "", "the link is invalid or has expired")
	raw, err := b64url.DecodeString(r.URL.Query().Get("t"))
	if err != nil || len(raw) != contentLen {
		return Principal{}, uuid.Nil, denied
	}
	body, mac := raw[:16+16+8], raw[16+16+8:]
	if !hmac.Equal(mac, c.mac(nodeID, body)) {
		return Principal{}, uuid.Nil, denied
	}
	expiry := binary.BigEndian.Uint64(body[32:])
	if expiry > math.MaxInt64 || !c.Now().Before(time.Unix(int64(expiry), 0)) {
		return Principal{}, uuid.Nil, denied
	}
	return Principal{UserID: uuid.UUID(body[:16]), Role: RoleUser}, uuid.UUID(body[16:32]), nil
}

// mac signs "content\x00" || node || user || version || expiry.
func (c *ContentSigner) mac(nodeID uuid.UUID, body []byte) []byte {
	return sign(c.key, []byte("content\x00"), nodeID[:], body)
}
