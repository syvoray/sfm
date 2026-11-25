// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package search

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/syvoray/sfm/server/internal/apperr"
	"github.com/syvoray/sfm/server/internal/auth"
)

// pool is what the pages after a first page need: the grouped files that page did not reach (their
// matches cut by group), with what those pages repeat. A cursor's offset counts from its first file.
type pool struct {
	user     uuid.UUID
	applied  Filters
	inferred Filters
	degraded []Degraded
	hits     []Hit
}

// cursor is what a NextCursor holds.
type cursor struct {
	Pool   string `json:"p"`
	Offset int    `json:"o"`
}

// maxCursorLength is the contract's bound on a cursor (SearchRequest.cursor maxLength); the cursors
// of encodeCursor are far shorter.
const maxCursorLength = 512

// encodeCursor is the unpadded base64url of {"p":<pool>,"o":<offset>}.
func encodeCursor(pool string, offset int) string {
	raw, _ := json.Marshal(cursor{Pool: pool, Offset: offset})
	return base64.RawURLEncoding.EncodeToString(raw)
}

// decodeCursor reads a cursor; anything else, or anything longer than the contract allows, is an
// error.
func decodeCursor(s string) (pool string, offset int, err error) {
	if len(s) > maxCursorLength {
		return "", 0, errors.New("search: a cursor longer than the contract allows")
	}
	raw, err := base64.RawURLEncoding.DecodeString(s)
	if err != nil {
		return "", 0, err
	}
	var c cursor
	if err := json.Unmarshal(raw, &c); err != nil {
		return "", 0, err
	}
	if c.Pool == "" || c.Offset < 0 {
		return "", 0, errors.New("search: a cursor without a pool or with a negative offset")
	}
	return c.Pool, c.Offset, nil
}

func cursorInvalid() error {
	return apperr.New(apperr.Invalid, "cursor_invalid", "the cursor is not valid any more; search again")
}

// newPoolID is 16 random bytes in hexadecimal.
func newPoolID() (string, error) {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("search: pool id: %w", err)
	}
	return hex.EncodeToString(b), nil
}

// nextPage serves a page after the first from the pool its cursor names: no embedding, retrieval
// or rerank runs again.
func (s *Service) nextPage(ctx context.Context, p auth.Principal, req Request, start time.Time) (Result, error) {
	id, offset, err := decodeCursor(req.Cursor)
	if err != nil {
		return Result{}, cursorInvalid()
	}
	pl, ok := s.pools.Get(id)
	if !ok || pl.user != p.UserID || offset > len(pl.hits) {
		return Result{}, cursorInvalid()
	}
	res := Result{Applied: pl.applied, Inferred: pl.inferred, Degraded: pl.degraded, Timings: map[string]time.Duration{}}
	var next int
	if res.Hits, next, err = s.page(ctx, p, pl.hits, offset, req.Limit, res.Timings); err != nil {
		return Result{}, err
	}
	if next < len(pl.hits) {
		res.NextCursor = encodeCursor(id, next)
	}
	res.Timings["total"] = s.o.Now().Sub(start)
	return res, nil
}

// page hydrates hits from offset until it has limit visible files or the hits end; next is where
// the page after it starts, len(hits) when nothing is left.
func (s *Service) page(ctx context.Context, p auth.Principal, hits []Hit, offset, limit int, timings map[string]time.Duration) (visible []Hit, next int, err error) {
	if limit <= 0 {
		limit = defaultLimit
	}
	limit = min(limit, maxLimit)
	at := s.o.Now()
	next = offset
	for len(visible) < limit && next < len(hits) {
		n := min(limit-len(visible), len(hits)-next)
		found, err := s.hydrate(ctx, p, hits[next:next+n])
		if err != nil {
			return nil, 0, err
		}
		visible = append(visible, found...)
		next += n
	}
	timings["hydrate"] = s.o.Now().Sub(at)
	return visible, next, nil
}

// hydrate returns, in a new slice, the hits whose file Hydrate returns, each with its view; a hit
// that Hydrate does not return (gone, or no longer readable) is left out. This is the one place
// that reads a files.FileView.
func (s *Service) hydrate(ctx context.Context, p auth.Principal, hits []Hit) ([]Hit, error) {
	if len(hits) == 0 {
		return nil, nil
	}
	ids := make([]uuid.UUID, len(hits))
	for i, h := range hits {
		ids[i] = h.NodeID
	}
	views, err := s.d.Files.Hydrate(ctx, p, ids)
	if err != nil {
		return nil, fmt.Errorf("search: hydrate the results: %w", err)
	}
	byID := make(map[uuid.UUID]int, len(views))
	for i, v := range views {
		byID[v.ID] = i
	}
	out := make([]Hit, 0, len(hits))
	for _, h := range hits {
		if i, ok := byID[h.NodeID]; ok {
			h.File = views[i]
			out = append(out, h)
		}
	}
	return out, nil
}
