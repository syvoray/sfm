// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package pipeline_test

import (
	"context"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/syvoray/sfm/server/internal/pipeline"
)

func TestArtifactsRoundTrip(t *testing.T) {
	e := newEnv(t, true)
	ctx := context.Background()
	_, v := e.w.PutFile(t, ctx, e.w.Root.ID, "a.png", []byte("png"))
	c := rawConn(t, e.w.DSN)
	storage := func(kind string) (inline bool, size int64) {
		t.Helper()
		err := c.QueryRow(ctx, "SELECT doc IS NOT NULL AND body IS NULL, size FROM artifacts WHERE version_id = $1 AND kind = $2",
			v.ID, kind).Scan(&inline, &size)
		if err != nil {
			t.Fatal(err)
		}
		return inline, size
	}

	small := pipeline.Probe{MediaKind: "image", MIME: "image/png", Extension: "png", Width: ptr(10), Height: ptr(20),
		CapturedAt: ptr(time.Date(2024, 5, 6, 7, 8, 9, 0, time.UTC)), Extra: map[string]any{"camera_make": "Acme"}}
	if err := e.arts.Put(ctx, v.ID, pipeline.ArtifactProbe, small); err != nil {
		t.Fatal(err)
	}
	var got pipeline.Probe
	if found, err := e.arts.Get(ctx, v.ID, pipeline.ArtifactProbe, &got); err != nil || !found || !reflect.DeepEqual(got, small) {
		t.Errorf("Get = %v, %v, %+v", found, err, got)
	}
	if inline, _ := storage(pipeline.ArtifactProbe); !inline {
		t.Error("a small document must be stored as jsonb")
	}

	big := map[string]string{"text": strings.Repeat("x", 300_000)}
	if err := e.arts.Put(ctx, v.ID, "text", big); err != nil {
		t.Fatal(err)
	}
	var gotBig map[string]string
	if found, err := e.arts.Get(ctx, v.ID, "text", &gotBig); err != nil || !found || gotBig["text"] != big["text"] {
		t.Errorf("big document did not round-trip: %v, %v", found, err)
	}
	if inline, size := storage("text"); inline || size != int64(len(`{"text":""}`)+300_000) {
		t.Errorf("big document: inline=%v size=%d", inline, size)
	}

	nul := map[string]string{"text": "a\x00b"}
	if err := e.arts.Put(ctx, v.ID, "nul", nul); err != nil {
		t.Fatalf("a NUL character must not break Put: %v", err)
	}
	var gotNul map[string]string
	if _, err := e.arts.Get(ctx, v.ID, "nul", &gotNul); err != nil || gotNul["text"] != "a\x00b" {
		t.Errorf("NUL document = %q, %v", gotNul["text"], err)
	}

	if found, err := e.arts.Get(ctx, v.ID, "missing", &got); found || err != nil {
		t.Errorf("missing artifact: found=%v err=%v", found, err)
	}
	replacement := pipeline.Probe{MediaKind: "other"}
	if err := e.arts.Put(ctx, v.ID, pipeline.ArtifactProbe, replacement); err != nil {
		t.Fatal(err)
	}
	if _, _ = e.arts.Get(ctx, v.ID, pipeline.ArtifactProbe, &got); got.MediaKind != "other" {
		t.Errorf("Put did not replace the document: %+v", got)
	}
}

func TestProbeExtraKeepsItsTypesThroughTheArtifact(t *testing.T) {
	e := newEnv(t, true)
	ctx := context.Background()
	_, v := e.w.PutFile(t, ctx, e.w.Root.ID, "clip.mp4", []byte("not really"))
	want := pipeline.Probe{MediaKind: "video", Extra: map[string]any{
		"orientation": 6, "frames": 3, "sample_rate": 44100, "channels": 2, "rotation": 270, "bit_rate": int64(87492),
		"frame_rate": 29.97, "encrypted": false, "camera_make": "Acme", "probe_errors": []string{"ffprobe: timed out"},
	}}
	if err := e.arts.Put(ctx, v.ID, pipeline.ArtifactProbe, want); err != nil {
		t.Fatal(err)
	}
	var got pipeline.Probe
	if found, err := e.arts.Get(ctx, v.ID, pipeline.ArtifactProbe, &got); err != nil || !found || !reflect.DeepEqual(got, want) {
		t.Errorf("got %#v\nwant %#v", got.Extra, want.Extra)
	}
}
