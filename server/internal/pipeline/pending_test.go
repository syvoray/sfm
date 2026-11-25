// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package pipeline_test

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/syvoray/sfm/server/internal/ai"
	"github.com/syvoray/sfm/server/internal/jobs"
	"github.com/syvoray/sfm/server/internal/pipeline"
	"github.com/syvoray/sfm/server/internal/testutil/ingesttest"
)

func TestEstimatePending(t *testing.T) {
	cfg := pipeline.IngestConfig{VisionMaxPDFPages: 50, MediaMaxAnalyzed: time.Hour}
	pending := []pipeline.PendingJob{
		{Kind: pipeline.StageAnalyze, MediaKind: "document"},
		{Kind: pipeline.StageDescribe, MediaKind: "document", Pages: 3},
		{Kind: pipeline.StageDescribe, MediaKind: "video", DurationMS: 129_000}, // windows of 60, 60 and 9 s
		{Kind: pipeline.StageDescribe, MediaKind: "video"},                      // no duration: still one call
		{Kind: pipeline.StageTranscribe, MediaKind: "audio", DurationMS: 70_000},
		{Kind: pipeline.StageTranscribe, MediaKind: "video", DurationMS: 7_200_000}, // only the first hour
		{Kind: pipeline.JobNoteTranscribe, DurationMS: 9_000},
		{Kind: pipeline.StageChunk, MediaKind: "document"}, // calls no model
	}
	cases := []struct {
		role  ai.Role
		calls int64
		units float64
	}{
		{ai.RoleChat, 1, pipeline.PendingAnalyzeTokens},
		{ai.RoleVision, 3 + 3 + 1, (3 + (8 + 8 + 4) + 1) * pipeline.PendingImageTokens},
		{ai.RoleASR, 3 + 120 + 1, 70 + 3600 + 9},
		{ai.RoleEmbed, 0, 0},
		{ai.RoleRerank, 0, 0},
	}
	for _, tc := range cases {
		if calls, units := pipeline.EstimatePending(tc.role, pending, cfg); calls != tc.calls || units != tc.units {
			t.Errorf("%s: calls %d, units %v; want %d, %v", tc.role, calls, units, tc.calls, tc.units)
		}
	}
	if calls, units := pipeline.EstimatePending(ai.RoleChat, nil, cfg); calls != 0 || units != 0 {
		t.Errorf("no jobs: %d, %v", calls, units)
	}
}

func TestPendingWorkCountsQueuedAndParkedJobs(t *testing.T) {
	ctx := context.Background()
	h := ingesttest.NewHarness(t, ingesttest.New(t), func(d *pipeline.IngestDeps) {
		d.Config.VisionMaxPDFPages, d.Config.MediaMaxAnalyzed = 50, time.Hour
	})
	env := h.Env
	enqueue := func(kind string, payload any, key string) uuid.UUID {
		t.Helper()
		id, err := env.Jobs.Enqueue(ctx, jobs.EnqueueParams{Kind: kind, Payload: payload, UniqueKey: key})
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := env.Store.Pool().Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	probed := func(name string, p pipeline.Probe) pipeline.VersionJob {
		t.Helper()
		n, v := env.AddFile(t, name, []byte(name))
		env.Probed(t, v, p)
		return pipeline.VersionJob{NodeID: n.ID, VersionID: v.ID}
	}
	scan := probed("scan.pdf", pipeline.Probe{MediaKind: "document", MIME: "application/pdf", Pages: intp(80)})
	photo := probed("photo.jpg", pipeline.Probe{MediaKind: "image", MIME: "image/jpeg"})
	song := probed("song.mp3", pipeline.Probe{MediaKind: "audio", MIME: "audio/mpeg", DurationMS: i64p(95_000), HasAudio: true})

	enqueue(pipeline.StageAnalyze, scan, scan.VersionID.String())
	parked := enqueue(pipeline.StageAnalyze, photo, photo.VersionID.String())
	exec(`UPDATE jobs SET state = 'parked', park_reason = 'nomodel:chat' WHERE id = $1`, parked)
	finished := enqueue(pipeline.StageAnalyze, song, song.VersionID.String())
	exec(`UPDATE jobs SET state = 'done', finished_at = now() WHERE id = $1`, finished)
	enqueue(pipeline.StageDescribe, scan, scan.VersionID.String())
	enqueue(pipeline.StageDescribe, photo, photo.VersionID.String())
	enqueue(pipeline.StageTranscribe, song, song.VersionID.String())
	enqueue(pipeline.StageChunk, song, song.VersionID.String()) // calls no model; the probe jobs of AddFile neither

	node, _ := env.AddFile(t, "ata.txt", []byte("ata"))
	noteID := uuid.Must(uuid.NewV7())
	exec(`INSERT INTO notes (id, node_id, author_id, kind, audio_sha256, duration_ms, transcript_status)
		VALUES ($1, $2, $3, 'voice', 'abc', 45000, 'no_model')`, noteID, node.ID, env.UserID)
	parkedNote := enqueue(pipeline.JobNoteTranscribe, pipeline.NoteJob{NoteID: noteID}, noteID.String())
	exec(`UPDATE jobs SET state = 'parked', park_reason = 'nomodel:asr' WHERE id = $1`, parkedNote)

	cases := []struct {
		role  ai.Role
		calls int64
		units float64
	}{
		{ai.RoleChat, 2, 2 * pipeline.PendingAnalyzeTokens},
		{ai.RoleVision, 50 + 1, (50 + 1) * pipeline.PendingImageTokens},
		{ai.RoleASR, 4 + 2, 95 + 45},
		{ai.RoleEmbed, 0, 0},
		{ai.RoleRerank, 0, 0},
	}
	for _, tc := range cases {
		calls, units, err := h.PendingWork(ctx, tc.role)
		if err != nil || calls != tc.calls || units != tc.units {
			t.Errorf("%s: calls %d, units %v, err %v; want %d, %v", tc.role, calls, units, err, tc.calls, tc.units)
		}
	}
	var _ ai.PendingWork = h.PendingWork // what Task 20 passes to ai.Service.SetPendingWork
}
