// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package pipeline

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/syvoray/sfm/server/internal/changes"
	"github.com/syvoray/sfm/server/internal/store"
	"github.com/syvoray/sfm/server/internal/store/db"
)

// ChunkKind is what a chunk was cut from.
type ChunkKind string

// The kinds of chunk.
const (
	ChunkContent    ChunkKind = "content"
	ChunkTranscript ChunkKind = "transcript"
	ChunkVisual     ChunkKind = "visual"
	ChunkNote       ChunkKind = "note"
)

// Locator is where in the file or note a chunk is.
type Locator struct {
	Page    *int       `json:"page,omitempty"`
	StartMS *int64     `json:"start_ms,omitempty"`
	EndMS   *int64     `json:"end_ms,omitempty"`
	NoteID  *uuid.UUID `json:"note_id,omitempty"`
}

// Chunk is one searchable passage. Its id is also the id of its point in the search index.
type Chunk struct {
	ID        uuid.UUID
	NodeID    uuid.UUID
	VersionID *uuid.UUID
	NoteID    *uuid.UUID
	Kind      ChunkKind
	Ordinal   int
	Heading   string // section title; embedded together with Text
	Text      string
	Locator   Locator
}

// Chunks stores the chunks of files and notes.
type Chunks struct{ st *store.Store }

// NewChunks returns the chunk store over st.
func NewChunks(st *store.Store) *Chunks { return &Chunks{st: st} }

// ChunkNamespace is the UUIDv5 namespace of chunk ids.
var ChunkNamespace = uuid.MustParse("3b8f6c2e-9d41-4f7a-8e25-0c6a1d7b5f94")

// ChunkID derives a chunk's id from its scope (the node for file chunks, the note for note chunks),
// kind, locator, heading and text: uuid.NewSHA1(ChunkNamespace, scope.String()+"\x00"+kind+"\x00"+
// json(locator)+"\x00"+heading+"\x00"+text). The same passage always gets the same id.
func ChunkID(scope uuid.UUID, kind ChunkKind, loc Locator, heading, text string) uuid.UUID {
	l, _ := json.Marshal(loc) // a Locator always marshals
	return uuid.NewSHA1(ChunkNamespace, []byte(scope.String()+"\x00"+string(kind)+"\x00"+string(l)+"\x00"+heading+"\x00"+text))
}

// ForNode is every chunk of a node, by kind, ordinal and id.
func (c *Chunks) ForNode(ctx context.Context, nodeID uuid.UUID) ([]Chunk, error) {
	rows, err := c.st.Queries().ListChunksByNode(ctx, nodeID)
	if err != nil {
		return nil, fmt.Errorf("pipeline: list chunks: %w", err)
	}
	return chunksFromDB(rows)
}

// ByIDs is the chunks with those ids, in id order; unknown ids are left out.
func (c *Chunks) ByIDs(ctx context.Context, ids []uuid.UUID) ([]Chunk, error) {
	rows, err := c.st.Queries().ListChunksByIDs(ctx, ids)
	if err != nil {
		return nil, fmt.Errorf("pipeline: chunks by id: %w", err)
	}
	return chunksFromDB(rows)
}

// Page iterates every chunk in id order, for index backfills.
func (c *Chunks) Page(ctx context.Context, afterID uuid.UUID, limit int) ([]Chunk, error) {
	rows, err := c.st.Queries().ListChunksAfter(ctx, db.ListChunksAfterParams{AfterID: afterID, PageSize: int32(limit)})
	if err != nil {
		return nil, fmt.Errorf("pipeline: chunk page: %w", err)
	}
	return chunksFromDB(rows)
}

// Count is the number of stored chunks.
func (c *Chunks) Count(ctx context.Context) (int64, error) {
	n, err := c.st.Queries().CountChunks(ctx)
	if err != nil {
		return 0, fmt.Errorf("pipeline: count chunks: %w", err)
	}
	return n, nil
}

// ReplaceVersion makes chunks (Kind, Ordinal, Heading, Text and Locator set by the caller) the
// complete set of content, transcript and visual chunks of nodeID, all from versionID. It fills
// ID, NodeID and VersionID; a passage that appears twice with the same id is kept once. Stored
// passages keep their id and only change version and ordinal. When anything was inserted, moved
// or deleted it appends changes.ChunksChanged in tx and returns true.
func (c *Chunks) ReplaceVersion(ctx context.Context, tx pgx.Tx, spaceID, nodeID, versionID uuid.UUID, chunks []Chunk) (changed bool, err error) {
	q := db.New(tx)
	existing, err := q.ListVersionChunkKeys(ctx, nodeID)
	if err != nil {
		return false, fmt.Errorf("pipeline: chunk keys: %w", err)
	}
	want := make([]Chunk, 0, len(chunks))
	seen := map[uuid.UUID]bool{}
	for _, ch := range chunks {
		ch.ID = ChunkID(nodeID, ch.Kind, ch.Locator, ch.Heading, ch.Text)
		if seen[ch.ID] {
			continue
		}
		seen[ch.ID] = true
		v := versionID
		ch.NodeID, ch.VersionID, ch.NoteID = nodeID, &v, nil
		want = append(want, ch)
	}
	return replace(ctx, q, tx, spaceID, nodeID, existing, want)
}

// ReplaceNote does the same for the chunks of one note (scope noteID); nil deletes them.
func (c *Chunks) ReplaceNote(ctx context.Context, tx pgx.Tx, spaceID, nodeID, noteID uuid.UUID, chunks []Chunk) (changed bool, err error) {
	q := db.New(tx)
	rows, err := q.ListNoteChunkKeys(ctx, &noteID)
	if err != nil {
		return false, fmt.Errorf("pipeline: note chunk keys: %w", err)
	}
	existing := make([]db.ListVersionChunkKeysRow, len(rows))
	for i, r := range rows {
		existing[i] = db.ListVersionChunkKeysRow(r)
	}
	want := make([]Chunk, 0, len(chunks))
	seen := map[uuid.UUID]bool{}
	for _, ch := range chunks {
		ch.ID = ChunkID(noteID, ch.Kind, ch.Locator, ch.Heading, ch.Text)
		if seen[ch.ID] {
			continue
		}
		seen[ch.ID] = true
		n := noteID
		ch.NodeID, ch.VersionID, ch.NoteID = nodeID, nil, &n
		want = append(want, ch)
	}
	return replace(ctx, q, tx, spaceID, nodeID, existing, want)
}

// replace makes want the stored set for one scope. existing comes from ListVersionChunkKeys or
// ListNoteChunkKeys; want already carries ids, node, version or note and ordinals.
func replace(ctx context.Context, q *db.Queries, tx pgx.Tx, spaceID, nodeID uuid.UUID, existing []db.ListVersionChunkKeysRow, want []Chunk) (bool, error) {
	type key struct {
		version uuid.UUID // the zero UUID for a note's chunk
		ordinal int
	}
	have := map[uuid.UUID]key{}
	for _, e := range existing {
		var v uuid.UUID
		if e.VersionID != nil {
			v = *e.VersionID
		}
		have[e.ID] = key{v, int(e.Ordinal)}
	}
	keep := map[uuid.UUID]bool{}
	for _, w := range want {
		keep[w.ID] = true
	}
	var stale []uuid.UUID
	for id := range have {
		if !keep[id] {
			stale = append(stale, id)
		}
	}
	changed := len(stale) > 0
	for _, w := range want {
		var v uuid.UUID
		if w.VersionID != nil {
			v = *w.VersionID
		}
		if k, ok := have[w.ID]; !ok || k != (key{v, w.Ordinal}) {
			changed = true
		}
	}
	if !changed {
		return false, nil
	}
	if len(stale) > 0 {
		if _, err := q.DeleteChunksByIDs(ctx, stale); err != nil {
			return false, fmt.Errorf("pipeline: delete chunks: %w", err)
		}
	}
	for _, w := range want {
		loc, err := json.Marshal(w.Locator)
		if err != nil {
			return false, fmt.Errorf("pipeline: chunk locator: %w", err)
		}
		if err := q.UpsertChunk(ctx, db.UpsertChunkParams{
			ID: w.ID, NodeID: w.NodeID, VersionID: w.VersionID, NoteID: w.NoteID, Kind: string(w.Kind),
			Ordinal: int32(w.Ordinal), Heading: w.Heading, Text: w.Text, Locator: loc,
		}); err != nil {
			return false, fmt.Errorf("pipeline: store chunk: %w", err)
		}
	}
	if _, err := changes.Append(ctx, tx, spaceID, nodeID, changes.ChunksChanged); err != nil {
		return false, err
	}
	return true, nil
}

// chunksFromDB turns rows into chunks.
func chunksFromDB(rows []db.Chunk) ([]Chunk, error) {
	out := make([]Chunk, 0, len(rows))
	for _, r := range rows {
		ch := Chunk{ID: r.ID, NodeID: r.NodeID, VersionID: r.VersionID, NoteID: r.NoteID, Kind: ChunkKind(r.Kind),
			Ordinal: int(r.Ordinal), Heading: r.Heading, Text: r.Text}
		if len(r.Locator) > 0 {
			if err := json.Unmarshal(r.Locator, &ch.Locator); err != nil {
				return nil, fmt.Errorf("pipeline: chunk %s: locator: %w", r.ID, err)
			}
		}
		out = append(out, ch)
	}
	return out, nil
}
