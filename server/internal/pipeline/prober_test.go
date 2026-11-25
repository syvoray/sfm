// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package pipeline_test

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"

	"github.com/syvoray/sfm/server/internal/auth"
	"github.com/syvoray/sfm/server/internal/changes"
	"github.com/syvoray/sfm/server/internal/jobs"
	"github.com/syvoray/sfm/server/internal/pipeline"
	"github.com/syvoray/sfm/server/internal/testutil/exttool"
	"github.com/syvoray/sfm/server/internal/testutil/samples"
	"github.com/syvoray/sfm/server/internal/thumbs"
	"github.com/syvoray/sfm/server/internal/toolrun"
)

func newProbeEnv(t *testing.T) (*env, *pipeline.Prober, *thumbs.Store) {
	t.Helper()
	e := newEnv(t, true)
	th := thumbs.NewStore(filepath.Join(e.w.DataDir, "thumbs"), toolrun.Options{})
	p := pipeline.NewProber(pipeline.ProberDeps{Store: e.w.Store, Files: e.w.Files, Blobs: e.w.Blobs, Runs: e.runs,
		Artifacts: e.arts, Thumbs: th, Tools: toolrun.Options{}, Logger: e.log})
	p.Register(e.q, 2)
	return e, p, th
}

func startQueue(t *testing.T, q *jobs.Queue) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- q.Run(ctx) }()
	t.Cleanup(func() {
		cancel()
		if err := <-done; err != nil {
			t.Errorf("Run: %v", err)
		}
	})
}

func waitRun(t *testing.T, e *env, versionID uuid.UUID, status string) pipeline.Run {
	t.Helper()
	var run pipeline.Run
	waitFor(t, "run "+versionID.String()+" to be "+status, func() bool {
		r, ok, err := e.runs.Get(context.Background(), versionID)
		run = r
		return err == nil && ok && r.Status == status
	})
	return run
}

// mediaKindOf is the media kind the file view shows (what the listings filter on).
func mediaKindOf(t *testing.T, e *env, nodeID uuid.UUID) string {
	t.Helper()
	views, err := e.w.Files.Hydrate(context.Background(), auth.Principal{UserID: e.w.UserID, Role: auth.RoleUser}, []uuid.UUID{nodeID})
	if err != nil || len(views) != 1 {
		t.Fatalf("Hydrate = %v, %v", views, err)
	}
	if views[0].MediaKind == nil {
		return ""
	}
	return *views[0].MediaKind
}

func TestProbeImageEndToEnd(t *testing.T) {
	exttool.Require(t, "ffmpeg")
	e, _, th := newProbeEnv(t)
	ctx := context.Background()
	var mu sync.Mutex
	var seen []string
	e.runs.AfterProbe(func(ctx context.Context, _, versionID uuid.UUID, p pipeline.Probe) error {
		run, _, _ := e.runs.Get(ctx, versionID)
		mu.Lock()
		seen = append(seen, p.MediaKind+" "+string(run.Stages["probe"].State))
		mu.Unlock()
		return nil
	})
	startQueue(t, e.q)
	head, err := changes.Head(ctx, e.w.Store.Pool())
	if err != nil {
		t.Fatal(err)
	}
	jpg := samples.JPEGWithEXIF(120, 80, samples.EXIF{Orientation: 6, DateTimeOriginal: "2024:05:06 07:08:09"})
	n, v := e.w.PutFile(t, ctx, e.w.Root.ID, "photo.jpg", jpg)
	run := waitRun(t, e, v.ID, "ready")
	if run.Stages["probe"].State != pipeline.Done {
		t.Errorf("probe stage = %+v", run.Stages["probe"])
	}
	var p pipeline.Probe
	if found, err := e.arts.Get(ctx, v.ID, pipeline.ArtifactProbe, &p); err != nil || !found || p.MediaKind != "image" || *p.Width != 80 || *p.Height != 120 {
		t.Errorf("probe artifact = %+v (found %v, %v)", p, found, err)
	}
	if !th.Has(v.BlobSHA256) {
		t.Error("no thumbnail")
	}
	if k := mediaKindOf(t, e, n.ID); k != "image" {
		t.Errorf("media kind = %q, want image", k)
	}
	// The index (P06) follows only the change log: SetMediaKind's node_updated must be there.
	log, err := changes.ReadAfter(ctx, e.w.Store.Pool(), head, 100)
	if err != nil || !slices.ContainsFunc(log, func(c changes.Entry) bool { return c.Op == changes.NodeUpdated && c.NodeID == n.ID }) {
		t.Errorf("no node_updated for the probed file: %+v, %v", log, err)
	}
	mu.Lock()
	defer mu.Unlock()
	if !slices.Equal(seen, []string{"image running"}) {
		t.Errorf("AfterProbe saw %v, want one call while probe was still running", seen)
	}
}

func TestProbeOfCorruptFileIsDoneWithoutThumbnail(t *testing.T) {
	exttool.Require(t, "ffmpeg", "ffprobe")
	e, _, th := newProbeEnv(t)
	ctx := context.Background()
	full, err := os.ReadFile(samples.Video(t, t.TempDir(), "full.mp4", samples.VideoOptions{Seconds: 4}))
	if err != nil {
		t.Fatal(err)
	}
	startQueue(t, e.q)
	_, v := e.w.PutFile(t, ctx, e.w.Root.ID, "clip.mp4", full[:len(full)/2])
	if run := waitRun(t, e, v.ID, "ready"); run.Stages["probe"].State != pipeline.Done {
		t.Errorf("probe stage = %+v", run.Stages["probe"])
	}
	var p pipeline.Probe
	_, _ = e.arts.Get(ctx, v.ID, pipeline.ArtifactProbe, &p)
	if p.MediaKind != "video" || len(probeErrors(p)) == 0 || th.Has(v.BlobSHA256) {
		t.Errorf("probe = %+v, thumbnail %v", p, th.Has(v.BlobSHA256))
	}
}

func TestProbeSkipsSupersededVersion(t *testing.T) {
	e, _, _ := newProbeEnv(t)
	ctx := context.Background()
	_, v1 := e.w.PutFile(t, ctx, e.w.Root.ID, "a.txt", []byte("one"))
	_, v2 := e.w.PutFile(t, ctx, e.w.Root.ID, "a.txt", []byte("two"))
	startQueue(t, e.q)
	waitRun(t, e, v2.ID, "ready")
	run1 := waitRun(t, e, v1.ID, "ready")
	if st := run1.Stages["probe"]; st.State != pipeline.Skipped || st.Reason != "superseded" {
		t.Errorf("old version's probe = %+v", st)
	}
	var p pipeline.Probe
	if found, _ := e.arts.Get(ctx, v1.ID, pipeline.ArtifactProbe, &p); found {
		t.Error("a superseded version got a probe artifact")
	}
}

func TestProbeFailureMarksStageFailed(t *testing.T) {
	e, _, _ := newProbeEnv(t)
	ctx := context.Background()
	_, v := e.w.PutFile(t, ctx, e.w.Root.ID, "gone.txt", []byte("its blob will vanish"))
	if err := e.w.Blobs.Delete(ctx, v.BlobSHA256); err != nil {
		t.Fatal(err)
	}
	startQueue(t, e.q)
	run := waitRun(t, e, v.ID, "partial")
	if st := run.Stages["probe"]; st.State != pipeline.Failed || !strings.Contains(st.Reason, "blob "+v.BlobSHA256) {
		t.Errorf("probe stage = %+v", st)
	}
}

func TestProbeWorksWithoutTools(t *testing.T) {
	e, _, th := newProbeEnv(t)
	t.Setenv("PATH", t.TempDir())
	ctx := context.Background()
	startQueue(t, e.q)
	_, v := e.w.PutFile(t, ctx, e.w.Root.ID, "photo.png", samples.PNG(32, 32))
	waitRun(t, e, v.ID, "ready")
	var p pipeline.Probe
	_, _ = e.arts.Get(ctx, v.ID, pipeline.ArtifactProbe, &p)
	if p.MediaKind != "image" || *p.Width != 32 || !slices.Contains(probeErrors(p), "thumbnail: not installed") || th.Has(v.BlobSHA256) {
		t.Errorf("probe = %+v", p)
	}
}

func TestProbeIsIdempotent(t *testing.T) {
	e, p, _ := newProbeEnv(t)
	ctx := context.Background()
	n, v := e.w.PutFile(t, ctx, e.w.Root.ID, "notes.txt", []byte("hello"))
	payload, _ := json.Marshal(pipeline.ProbePayload{NodeID: n.ID, VersionID: v.ID})
	job := jobs.Job{ID: uuid.Must(uuid.NewV7()), Kind: pipeline.StageProbe, Payload: payload, Attempt: 1, NodeID: &n.ID}
	for i := range 2 {
		if err := p.Handle(ctx, job); err != nil {
			t.Fatalf("Handle #%d: %v", i+1, err)
		}
	}
	run, _, _ := e.runs.Get(ctx, v.ID)
	var doc pipeline.Probe
	if found, _ := e.arts.Get(ctx, v.ID, pipeline.ArtifactProbe, &doc); !found || doc.MediaKind != "document" || run.Status != "ready" {
		t.Errorf("after two runs: status %s, probe %+v", run.Status, doc)
	}
}

func TestProbeFailureReasonShowsNoServerPath(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root reads any file")
	}
	e, _, _ := newProbeEnv(t)
	ctx := context.Background()
	_, v := e.w.PutFile(t, ctx, e.w.Root.ID, "locked.txt", []byte("its blob cannot be read"))
	blobPath, cleanup, err := e.w.Blobs.LocalPath(ctx, v.BlobSHA256)
	if err != nil {
		t.Fatal(err)
	}
	defer cleanup()
	if err := os.Chmod(blobPath, 0o000); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(blobPath, 0o644) })
	startQueue(t, e.q)
	st := waitRun(t, e, v.ID, "partial").Stages["probe"]
	// The reason is cut at 200 characters, so a leaked path may be cut too: look for any absolute one.
	if st.State != pipeline.Failed || !strings.Contains(st.Reason, v.BlobSHA256) || strings.Contains(st.Reason, " /") {
		t.Errorf("probe stage = %+v: members of the space must not see where the server keeps files", st)
	}
}
