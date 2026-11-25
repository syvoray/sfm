// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package files

import (
	"encoding/base64"
	"encoding/json"
	"time"

	"github.com/google/uuid"

	"github.com/syvoray/sfm/server/internal/apperr"
)

// Page sizes of every listing.
const (
	defaultPageLimit = 50
	maxPageLimit     = 200
)

// Page is one page of a listing; NextCursor is "" on the last page.
type Page[T any] struct {
	Items      []T
	NextCursor string
}

// cursor holds the keys of the last row of a page, and the order they belong to. Clients see
// it only as an opaque string.
type cursor struct {
	Order string     `json:"o"`
	Kind  int32      `json:"k,omitempty"`
	Text  string     `json:"t,omitempty"`
	Num   int64      `json:"n,omitempty"`
	At    *time.Time `json:"a,omitempty"`
	ID    uuid.UUID  `json:"i"`
}

func (c cursor) encode() string {
	b, err := json.Marshal(c)
	if err != nil {
		panic("files: marshal cursor: " + err.Error()) // strings, integers and a time always marshal
	}
	return base64.RawURLEncoding.EncodeToString(b)
}

// decodeCursor reads a cursor of the given order; "" is the first page (ok false).
func decodeCursor(s, order string) (c cursor, ok bool, err error) {
	if s == "" {
		return cursor{}, false, nil
	}
	raw, err := base64.RawURLEncoding.DecodeString(s)
	if err != nil || json.Unmarshal(raw, &c) != nil || c.Order != order {
		return cursor{}, false, apperr.New(apperr.Invalid, "invalid_cursor", "the cursor is not valid for this listing")
	}
	return c, true, nil
}

// pageLimit checks a page size: 0 means 50, anything outside 1 to 200 is invalid_limit.
func pageLimit(limit int) (int, error) {
	if limit == 0 {
		return defaultPageLimit, nil
	}
	if limit < 1 || limit > maxPageLimit {
		return 0, apperr.New(apperr.Invalid, "invalid_limit", "limit must be between 1 and 200")
	}
	return limit, nil
}
