// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package pipeline

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/syvoray/sfm/server/internal/ai"
	"github.com/syvoray/sfm/server/internal/files"
	"github.com/syvoray/sfm/server/internal/jobs"
	"github.com/syvoray/sfm/server/internal/store/db"
)

// Chunk is the handler of chunk jobs: it builds the chunks of the current version from the artifacts
// that exist (Markdown when the probe has MIME text/markdown or extension md or markdown) and makes
// them the node's chunks with ReplaceVersion, in one transaction. It never enqueues anything.
func (in *Ingest) Chunk(ctx context.Context, job jobs.Job) error {
	var v VersionJob
	if err := json.Unmarshal(job.Payload, &v); err != nil {
		return fmt.Errorf("chunk: payload: %w", err)
	}
	node, ver, ok, err := in.current(ctx, v)
	if err != nil || !ok {
		return err
	}
	if err := in.d.Runs.SetStage(ctx, v.VersionID, StageChunk, Running, ""); err != nil {
		return err
	}
	err = in.chunk(ctx, node, ver)
	if errors.Is(err, errSuperseded) {
		return in.superseded(ctx, v, StageChunk)
	}
	return in.finish(ctx, job, v, StageChunk, "", err)
}

func (in *Ingest) chunk(ctx context.Context, node files.Node, ver files.Version) error {
	var p Probe
	if _, err := in.d.Artifacts.Get(ctx, ver.ID, ArtifactProbe, &p); err != nil {
		return err
	}
	mediaType := strings.ToLower(strings.TrimSpace(strings.SplitN(p.MIME, ";", 2)[0]))
	input := ChunkInput{
		Markdown:  mediaType == "text/markdown" || p.Extension == "md" || p.Extension == "markdown",
		MaxTokens: in.embedLimit(),
	}
	var text TextDoc
	var transcript Transcript
	var visual Visual
	for _, a := range []struct {
		kind string
		into any
		set  func()
	}{
		{ArtifactText, &text, func() { input.Text = &text }},
		{ArtifactTranscript, &transcript, func() { input.Transcript = &transcript }},
		{ArtifactVisual, &visual, func() { input.Visual = &visual }},
	} {
		found, err := in.d.Artifacts.Get(ctx, ver.ID, a.kind, a.into)
		if err != nil {
			return err
		}
		if found {
			a.set()
		}
	}
	chunks := BuildChunks(input)
	return in.d.Store.InTx(ctx, func(tx pgx.Tx, q *db.Queries) error {
		if err := currentIn(ctx, q, node.ID, ver.ID); err != nil {
			return err // a slow job of a replaced version must not bring its passages back
		}
		_, err := in.d.Chunks.ReplaceVersion(ctx, tx, node.SpaceID, node.ID, ver.ID, chunks)
		return err
	})
}

// embedLimit is the embedding model's input limit in tokens, 0 when unknown.
func (in *Ingest) embedLimit() int {
	if l, ok := in.d.AI.Limits(ai.RoleEmbed); ok {
		return l.EmbedMaxInputTokens
	}
	return 0
}
