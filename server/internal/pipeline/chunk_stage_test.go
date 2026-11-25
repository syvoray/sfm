// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package pipeline_test

import (
	"bytes"
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/syvoray/sfm/server/internal/ai"
	"github.com/syvoray/sfm/server/internal/changes"
	"github.com/syvoray/sfm/server/internal/jobs"
	"github.com/syvoray/sfm/server/internal/pipeline"
	"github.com/syvoray/sfm/server/internal/testutil/exttool"
	"github.com/syvoray/sfm/server/internal/testutil/ingesttest"
)

func ops(log []changes.Entry) []changes.Op {
	var out []changes.Op
	for _, e := range log {
		out = append(out, e.Op)
	}
	return out
}

func TestChunkStageBuildsChunksFromArtifacts(t *testing.T) {
	ctx := context.Background()
	h := ingesttest.NewHarness(t, ingesttest.New(t))
	node, v := addProbed(t, h, "LEIAME.md", []byte("x"), pipeline.Probe{MediaKind: "document", MIME: "text/markdown", Extension: "md"})
	doc := pipeline.TextDoc{Pages: []pipeline.TextPage{{Page: 1, Text: "# Instalação\n\nRode o instalador.\n\n# Uso\n\nAbra o app."}}}
	if err := h.Env.Artifacts.Put(ctx, v.ID, pipeline.ArtifactText, doc); err != nil {
		t.Fatal(err)
	}
	head := h.Env.ChangeHead(t)
	if err := h.Chunk(ctx, ingesttest.Job(C, v)); err != nil {
		t.Fatal(err)
	}
	got, err := h.Chunks.ForNode(ctx, node.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].Heading != "Instalação" || got[0].Text != "Rode o instalador." || got[1].Heading != "Uso" ||
		got[0].VersionID == nil || *got[0].VersionID != v.ID || got[0].Locator.Page == nil || *got[0].Locator.Page != 1 {
		t.Errorf("chunks = %+v", got)
	}
	if s := runState(t, h, v, C); s.State != pipeline.Done {
		t.Errorf("chunk = %+v", s)
	}
	if got := ops(h.Env.ChangesSince(t, head)); !slices.Equal(got, []changes.Op{changes.ChunksChanged}) {
		t.Errorf("change log = %v", got)
	}
	if got := h.Queue.Kinds(); len(got) != 0 {
		t.Errorf("chunk must not enqueue anything: %v", got)
	}
}

func TestChunkStageDropsChunksOfPreviousVersion(t *testing.T) {
	ctx := context.Background()
	h := ingesttest.NewHarness(t, ingesttest.New(t))
	node, v1 := addProbed(t, h, "relatorio", []byte("texto"), pipeline.Probe{MediaKind: "document", MIME: "text/plain"})
	if err := h.Env.Artifacts.Put(ctx, v1.ID, pipeline.ArtifactText, pipeline.TextDoc{Pages: []pipeline.TextPage{{Page: 1, Text: "conteúdo antigo"}}}); err != nil {
		t.Fatal(err)
	}
	if err := h.Chunk(ctx, ingesttest.Job(C, v1)); err != nil {
		t.Fatal(err)
	}
	if got, _ := h.Chunks.ForNode(ctx, node.ID); len(got) != 1 {
		t.Fatalf("version 1 chunks = %+v", got)
	}

	_, v2 := addProbed(t, h, "relatorio", []byte("PK\x03\x04 zip"), pipeline.Probe{MediaKind: "archive", MIME: "application/zip"})
	head := h.Env.ChangeHead(t)
	if err := h.Chunk(ctx, ingesttest.Job(C, v2)); err != nil {
		t.Fatal(err)
	}
	if got, _ := h.Chunks.ForNode(ctx, node.ID); len(got) != 0 {
		t.Errorf("chunks of version 1 survived a version with no content: %+v", got)
	}
	if got := ops(h.Env.ChangesSince(t, head)); !slices.Equal(got, []changes.Op{changes.ChunksChanged}) {
		t.Errorf("change log = %v", got)
	}
	if err := h.Chunk(ctx, ingesttest.Job(C, v1)); err != nil {
		t.Fatal(err)
	}
	if got, _ := h.Chunks.ForNode(ctx, node.ID); len(got) != 0 {
		t.Errorf("a late job of version 1 brought its chunks back: %+v", got)
	}
}

func TestChunkStageRespectsTheEmbeddingLimit(t *testing.T) {
	ctx := context.Background()
	h := ingesttest.NewHarness(t, ingesttest.New(t))
	h.AI.Limit = map[ai.Role]ai.Limits{ai.RoleEmbed: {EmbedMaxInputTokens: 64}}
	node, v := addProbed(t, h, "longo.txt", []byte("x"), pipeline.Probe{MediaKind: "document", MIME: "text/plain"})
	// Numbered sentences: pieces of one repeated sentence would all be the same passage at the same
	// place, which ReplaceVersion keeps once.
	var long strings.Builder
	for i := range 40 {
		fmt.Fprintf(&long, "Frase número %d de teste. ", i+1)
	}
	if err := h.Env.Artifacts.Put(ctx, v.ID, pipeline.ArtifactText, pipeline.TextDoc{Pages: []pipeline.TextPage{{Page: 1, Text: long.String()}}}); err != nil {
		t.Fatal(err)
	}
	if err := h.Chunk(ctx, ingesttest.Job(C, v)); err != nil {
		t.Fatal(err)
	}
	got, _ := h.Chunks.ForNode(ctx, node.ID)
	if len(got) < 2 {
		t.Fatalf("%d chunks", len(got))
	}
	for _, c := range got {
		if pipeline.EstimateTokens(c.Heading)+pipeline.EstimateTokens(c.Text) > 64-pipeline.EmbedMarginTokens {
			t.Errorf("chunk over the embedding limit: %q", c.Text)
		}
	}
}

// noteChunks lists the note chunks of a node.
func noteChunks(t *testing.T, h *ingesttest.Harness, nodeID uuid.UUID) []pipeline.Chunk {
	t.Helper()
	all, err := h.Chunks.ForNode(context.Background(), nodeID)
	if err != nil {
		t.Fatal(err)
	}
	var out []pipeline.Chunk
	for _, c := range all {
		if c.Kind == pipeline.ChunkNote {
			out = append(out, c)
		}
	}
	return out
}

func TestNoteChunksFollowTheNote(t *testing.T) {
	ctx := context.Background()
	h := ingesttest.NewHarness(t, ingesttest.New(t))
	node, _ := h.Env.AddFile(t, "contrato.pdf", []byte("%PDF"))
	head := h.Env.ChangeHead(t)
	n, err := h.Notes.CreateText(ctx, h.Env.Principal, node.ID, "Contrato da casa da praia.")
	if err != nil {
		t.Fatal(err)
	}
	got := noteChunks(t, h, node.ID)
	if len(got) != 1 || got[0].Text != "Contrato da casa da praia." || got[0].NoteID == nil || *got[0].NoteID != n.ID || got[0].VersionID != nil {
		t.Fatalf("note chunks = %+v", got)
	}
	if log := ops(h.Env.ChangesSince(t, head)); !slices.Contains(log, changes.ChunksChanged) || !slices.Contains(log, changes.NotesChanged) {
		t.Errorf("change log = %v", log)
	}
	if a, ok := h.Queue.Last(A); !ok || a.Priority != jobs.PriorityInteractive {
		t.Errorf("a new note must schedule analyze: %+v %v", a, ok)
	}
	if _, err := h.Notes.Update(ctx, h.Env.Principal, n.ID, "Contrato da casa da serra."); err != nil {
		t.Fatal(err)
	}
	if got := noteChunks(t, h, node.ID); len(got) != 1 || got[0].Text != "Contrato da casa da serra." {
		t.Errorf("after the edit: %+v", got)
	}
	if err := h.Notes.Delete(ctx, h.Env.Principal, n.ID); err != nil {
		t.Fatal(err)
	}
	if got := noteChunks(t, h, node.ID); len(got) != 0 {
		t.Errorf("after the delete: %+v", got)
	}
}

func TestVoiceNoteChunkAppearsWithTheTranscript(t *testing.T) {
	exttool.Require(t, "ffmpeg")
	ctx := context.Background()
	h := ingesttest.NewHarness(t, ingesttest.New(t))
	node, _ := h.Env.AddFile(t, "a.pdf", []byte("%PDF"))
	raw := recording(t, "memo.wav", 2)
	n, err := h.Notes.CreateVoice(ctx, h.Env.Principal, node.ID, bytes.NewReader(raw), "audio/wav", "")
	if err != nil {
		t.Fatal(err)
	}
	if got := noteChunks(t, h, node.ID); len(got) != 0 {
		t.Fatalf("a voice note waiting for its transcript has no chunk: %+v", got)
	}
	if _, err := h.Notes.SetTranscript(ctx, n.ID, "renegociar o reajuste", "pt"); err != nil {
		t.Fatal(err)
	}
	if got := noteChunks(t, h, node.ID); len(got) != 1 || got[0].Text != "renegociar o reajuste" {
		t.Errorf("after the transcript: %+v", got)
	}
}
