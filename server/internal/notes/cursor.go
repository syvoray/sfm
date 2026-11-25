// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package notes

import (
	"encoding/base64"
	"encoding/json"
	"time"

	"github.com/google/uuid"

	"github.com/syvoray/sfm/server/internal/apperr"
	"github.com/syvoray/sfm/server/internal/store/db"
)

// cursor is where a page of notes ended: the creation time and the id of its last note. On the
// wire it is base64.RawURLEncoding of its JSON.
type cursor struct {
	T string    `json:"t"` // created_at, RFC 3339 with nanoseconds
	I uuid.UUID `json:"i"`
}

func encodeCursor(last db.Note) string {
	b, err := json.Marshal(cursor{T: last.CreatedAt.UTC().Format(time.RFC3339Nano), I: last.ID})
	if err != nil {
		panic(err) // a string and a UUID always encode
	}
	return base64.RawURLEncoding.EncodeToString(b)
}

// decodeCursor reads a cursor; "" is the start, the zero time and the nil UUID.
func decodeCursor(s string) (time.Time, uuid.UUID, error) {
	if s == "" {
		return time.Time{}, uuid.Nil, nil
	}
	invalid := apperr.New(apperr.Invalid, "invalid_cursor", "the cursor is not one this server gave")
	raw, err := base64.RawURLEncoding.DecodeString(s)
	if err != nil {
		return time.Time{}, uuid.Nil, invalid
	}
	var c cursor
	if err := json.Unmarshal(raw, &c); err != nil || c.I == uuid.Nil {
		return time.Time{}, uuid.Nil, invalid
	}
	t, err := time.Parse(time.RFC3339Nano, c.T)
	if err != nil {
		return time.Time{}, uuid.Nil, invalid
	}
	return t, c.I, nil
}
