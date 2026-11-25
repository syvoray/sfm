// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package pipeline_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"slices"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/syvoray/sfm/server/internal/changes"
	"github.com/syvoray/sfm/server/internal/files"
	"github.com/syvoray/sfm/server/internal/pipeline"
	"github.com/syvoray/sfm/server/internal/store/db"
	"github.com/syvoray/sfm/server/internal/testutil/ingesttest"
)

func intp(v int) *int     { return &v }
func i64p(v int64) *int64 { return &v }

func TestChunkIDIsStable(t *testing.T) {
	scope := uuid.MustParse("018f3b5e-7c1a-7000-8000-000000000001")
	loc := pipeline.Locator{Page: intp(1)}
	got := pipeline.ChunkID(scope, pipeline.ChunkContent, loc, "Intro", "Hello world")
	if want := uuid.MustParse("6708be6f-017d-5d21-9977-6c7492d2d319"); got != want {
		t.Fatalf("ChunkID = %s, want %s", got, want)
	}
	others := []uuid.UUID{
		pipeline.ChunkID(scope, pipeline.ChunkContent, pipeline.Locator{Page: intp(2)}, "Intro", "Hello world"),
		pipeline.ChunkID(scope, pipeline.ChunkVisual, loc, "Intro", "Hello world"),
		pipeline.ChunkID(scope, pipeline.ChunkContent, loc, "", "Hello world"),
		pipeline.ChunkID(scope, pipeline.ChunkContent, loc, "Intro", "Hello world!"),
		pipeline.ChunkID(uuid.MustParse("018f3b5e-7c1a-7000-8000-000000000002"), pipeline.ChunkContent, loc, "Intro", "Hello world"),
	}
	for i, o := range others {
		if o == got {
			t.Errorf("variant %d has the same id", i)
		}
	}
}

func TestLocatorJSON(t *testing.T) {
	note := uuid.MustParse("018f3b5e-7c1a-7000-8000-0000000000aa")
	cases := []struct {
		loc  pipeline.Locator
		want string
	}{
		{pipeline.Locator{}, `{}`},
		{pipeline.Locator{Page: intp(1)}, `{"page":1}`},
		{pipeline.Locator{StartMS: i64p(1000), EndMS: i64p(2000)}, `{"start_ms":1000,"end_ms":2000}`},
		{pipeline.Locator{NoteID: &note}, `{"note_id":"018f3b5e-7c1a-7000-8000-0000000000aa"}`},
	}
	for _, tc := range cases {
		if b, _ := json.Marshal(tc.loc); string(b) != tc.want {
			t.Errorf("got %s, want %s", b, tc.want)
		}
	}
}

func passage(page int, heading, text string, ordinal int) pipeline.Chunk {
	return pipeline.Chunk{Kind: pipeline.ChunkContent, Ordinal: ordinal, Heading: heading, Text: text,
		Locator: pipeline.Locator{Page: intp(page)}}
}

// replaceVersion runs ReplaceVersion in its own transaction.
func replaceVersion(t *testing.T, env *ingesttest.Env, c *pipeline.Chunks, node files.Node, v files.Version, set ...pipeline.Chunk) bool {
	t.Helper()
	var changed bool
	err := env.Store.InTx(context.Background(), func(tx pgx.Tx, _ *db.Queries) error {
		var err error
		changed, err = c.ReplaceVersion(context.Background(), tx, env.SpaceID, node.ID, v.ID, set)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return changed
}

func idsByText(t *testing.T, c *pipeline.Chunks, nodeID uuid.UUID) map[string]pipeline.Chunk {
	t.Helper()
	all, err := c.ForNode(context.Background(), nodeID)
	if err != nil {
		t.Fatal(err)
	}
	m := map[string]pipeline.Chunk{}
	for _, ch := range all {
		m[ch.Text] = ch
	}
	return m
}

func TestReplaceVersionStoresReplacesAndLogs(t *testing.T) {
	env := ingesttest.New(t)
	node, v := env.AddFile(t, "doc.txt", []byte("x"))
	c := pipeline.NewChunks(env.Store)

	head := env.ChangeHead(t)
	if !replaceVersion(t, env, c, node, v, passage(1, "Intro", "alpha", 0), passage(1, "Intro", "beta", 1), passage(2, "Terms", "gamma", 2)) {
		t.Fatal("the first replace must report a change")
	}
	first := idsByText(t, c, node.ID)
	if len(first) != 3 {
		t.Fatalf("stored %d chunks, want 3", len(first))
	}
	a := first["alpha"]
	if a.NodeID != node.ID || a.VersionID == nil || *a.VersionID != v.ID || a.NoteID != nil ||
		a.ID != pipeline.ChunkID(node.ID, pipeline.ChunkContent, pipeline.Locator{Page: intp(1)}, "Intro", "alpha") {
		t.Errorf("alpha = %+v", a)
	}
	if log := env.ChangesSince(t, head); len(log) != 1 || log[0].Op != changes.ChunksChanged || log[0].NodeID != node.ID {
		t.Errorf("change log = %+v, want one chunks_changed for the node", log)
	}

	head = env.ChangeHead(t)
	if replaceVersion(t, env, c, node, v, passage(1, "Intro", "alpha", 0), passage(1, "Intro", "beta", 1), passage(2, "Terms", "gamma", 2)) {
		t.Error("the same set must not count as a change")
	}
	if log := env.ChangesSince(t, head); len(log) != 0 {
		t.Errorf("no change expected, got %+v", log)
	}

	replaceVersion(t, env, c, node, v, passage(1, "Intro", "alpha", 0), passage(2, "Terms", "gamma", 1), passage(2, "Terms", "delta", 2))
	now := idsByText(t, c, node.ID)
	if _, ok := now["beta"]; ok || len(now) != 3 {
		t.Errorf("beta must be gone: %v", now)
	}
	if now["alpha"].ID != first["alpha"].ID || now["gamma"].ID != first["gamma"].ID || now["gamma"].Ordinal != 1 {
		t.Errorf("kept passages must keep their ids and take the new ordinal: %+v", now)
	}
}

func TestReplaceVersionMovesPassagesToTheNewVersion(t *testing.T) {
	env := ingesttest.New(t)
	node, v1 := env.AddFile(t, "doc.txt", []byte("one"))
	_, v2 := env.AddFile(t, "doc.txt", []byte("two"))
	c := pipeline.NewChunks(env.Store)
	replaceVersion(t, env, c, node, v1, passage(1, "", "same text", 0))
	before := idsByText(t, c, node.ID)["same text"]
	if !replaceVersion(t, env, c, node, v2, passage(1, "", "same text", 0)) {
		t.Error("moving to another version is a change")
	}
	after := idsByText(t, c, node.ID)["same text"]
	if after.ID != before.ID || after.VersionID == nil || *after.VersionID != v2.ID {
		t.Errorf("before %+v after %+v", before, after)
	}
}

func TestReplaceNoteLeavesVersionChunksAlone(t *testing.T) {
	ctx := context.Background()
	env := ingesttest.New(t)
	node, v := env.AddFile(t, "doc.txt", []byte("x"))
	c := pipeline.NewChunks(env.Store)
	replaceVersion(t, env, c, node, v, passage(1, "", "file text", 0))

	noteID, _ := uuid.NewV7()
	err := env.Store.InTx(ctx, func(tx pgx.Tx, q *db.Queries) error {
		_, err := q.InsertNote(ctx, db.InsertNoteParams{ID: noteID, NodeID: node.ID, AuthorID: env.UserID, Kind: "text", Text: "my note"})
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	replaceNote := func(set []pipeline.Chunk) bool {
		var changed bool
		if err := env.Store.InTx(ctx, func(tx pgx.Tx, _ *db.Queries) error {
			var err error
			changed, err = c.ReplaceNote(ctx, tx, env.SpaceID, node.ID, noteID, set)
			return err
		}); err != nil {
			t.Fatal(err)
		}
		return changed
	}
	head := env.ChangeHead(t)
	if !replaceNote([]pipeline.Chunk{{Kind: pipeline.ChunkNote, Text: "my note", Locator: pipeline.Locator{NoteID: &noteID}}}) {
		t.Fatal("adding note chunks is a change")
	}
	all := idsByText(t, c, node.ID)
	if n := all["my note"]; n.NoteID == nil || *n.NoteID != noteID || n.VersionID != nil || len(all) != 2 {
		t.Errorf("chunks = %+v", all)
	}
	if !replaceNote(nil) {
		t.Fatal("deleting note chunks is a change")
	}
	if all := idsByText(t, c, node.ID); len(all) != 1 || all["file text"].Text == "" {
		t.Errorf("only the file chunk must remain: %+v", all)
	}
	if log := env.ChangesSince(t, head); len(log) != 2 {
		t.Errorf("want two chunks_changed entries, got %+v", log)
	}
}

func TestReplaceVersionRollsBackWithTheTransaction(t *testing.T) {
	ctx := context.Background()
	env := ingesttest.New(t)
	node, v := env.AddFile(t, "doc.txt", []byte("x"))
	c := pipeline.NewChunks(env.Store)
	head := env.ChangeHead(t)
	err := env.Store.InTx(ctx, func(tx pgx.Tx, _ *db.Queries) error {
		if _, err := c.ReplaceVersion(ctx, tx, env.SpaceID, node.ID, v.ID, []pipeline.Chunk{passage(1, "", "lost", 0)}); err != nil {
			return err
		}
		return errors.New("boom")
	})
	if err == nil {
		t.Fatal("want the transaction error")
	}
	if all, _ := c.ForNode(ctx, node.ID); len(all) != 0 {
		t.Errorf("chunks survived a rolled back transaction: %+v", all)
	}
	if log := env.ChangesSince(t, head); len(log) != 0 {
		t.Errorf("change survived a rolled back transaction: %+v", log)
	}
}

func TestPageCountAndByIDs(t *testing.T) {
	ctx := context.Background()
	env := ingesttest.New(t)
	node, v := env.AddFile(t, "doc.txt", []byte("x"))
	c := pipeline.NewChunks(env.Store)
	replaceVersion(t, env, c, node, v, passage(1, "", "a", 0), passage(1, "", "b", 1), passage(1, "", "c", 2), passage(1, "", "d", 3), passage(1, "", "e", 4))
	if n, err := c.Count(ctx); err != nil || n != 5 {
		t.Fatalf("Count = %d, %v", n, err)
	}
	var seen []uuid.UUID
	for after := uuid.Nil; ; {
		page, err := c.Page(ctx, after, 2)
		if err != nil {
			t.Fatal(err)
		}
		if len(page) == 0 {
			break
		}
		for _, ch := range page {
			seen = append(seen, ch.ID)
		}
		after = page[len(page)-1].ID
	}
	if len(seen) != 5 || !slices.IsSortedFunc(seen, func(a, b uuid.UUID) int { return bytes.Compare(a[:], b[:]) }) {
		t.Errorf("pages gave %v, want 5 ids in order", seen)
	}
	got, err := c.ByIDs(ctx, []uuid.UUID{seen[3], seen[0]})
	if err != nil || len(got) != 2 || got[0].ID != seen[0] || got[1].ID != seen[3] {
		t.Errorf("ByIDs = %+v, %v", got, err)
	}
}
