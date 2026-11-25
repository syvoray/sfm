// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package pipeline_test

import (
	"context"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/syvoray/sfm/server/internal/pipeline"
	"github.com/syvoray/sfm/server/internal/testutil/exttool"
	"github.com/syvoray/sfm/server/internal/testutil/samples"
	"github.com/syvoray/sfm/server/internal/toolrun"
)

func inspect(t *testing.T, path, name string, tools toolrun.Options) pipeline.Inspection {
	t.Helper()
	ins, err := pipeline.Inspect(context.Background(), path, name, tools)
	if err != nil {
		t.Fatalf("Inspect(%s): %v", name, err)
	}
	return ins
}

func probeErrors(p pipeline.Probe) []string {
	errs, _ := p.Extra["probe_errors"].([]string)
	return errs
}

func near(p *float64, want float64) bool { return p != nil && math.Abs(*p-want) < 1e-4 }

func TestInspectTrustsContentOverExtension(t *testing.T) {
	ins := inspect(t, writeTemp(t, "holiday.mp4", samples.PNG(8, 6)), "Holiday.MP4", toolrun.Options{})
	p := ins.Probe
	if p.MediaKind != "image" || p.MIME != "image/png" || p.Extension != "mp4" || *p.Width != 8 || *p.Height != 6 ||
		ins.ThumbSource != "image" || len(probeErrors(p)) != 0 {
		t.Errorf("inspection = %+v, probe = %+v", ins, p)
	}
}

func TestInspectImageWithEXIF(t *testing.T) {
	jpg := samples.JPEGWithEXIF(120, 80, samples.EXIF{Orientation: 6, Make: "Acme", Model: "Cam 1",
		DateTimeOriginal: "2024:05:06 07:08:09", OffsetTimeOriginal: "-03:00", HasGPS: true, Latitude: -23.5505, Longitude: -46.6333})
	ins := inspect(t, writeTemp(t, "photo.jpg", jpg), "photo.jpg", toolrun.Options{})
	p := ins.Probe
	if p.MediaKind != "image" || p.MIME != "image/jpeg" || *p.Width != 80 || *p.Height != 120 || ins.Orientation != 6 {
		t.Errorf("probe = %+v, orientation %d", p, ins.Orientation)
	}
	if p.CapturedAt == nil || !p.CapturedAt.Equal(time.Date(2024, 5, 6, 10, 8, 9, 0, time.UTC)) {
		t.Errorf("captured at %v, want 2024-05-06T10:08:09Z", p.CapturedAt)
	}
	if !near(p.Latitude, -23.5505) || !near(p.Longitude, -46.6333) {
		t.Errorf("gps = %v, %v", p.Latitude, p.Longitude)
	}
	if p.Extra["camera_make"] != "Acme" || p.Extra["camera_model"] != "Cam 1" || p.Extra["orientation"] != 6 {
		t.Errorf("extra = %v", p.Extra)
	}
}

func TestInspectEXIFWithoutOffsetIsUTC(t *testing.T) {
	defer func(l *time.Location) { time.Local = l }(time.Local)
	time.Local = time.FixedZone("UTC-3", -3*3600) // a machine zone must not leak into the result
	jpg := samples.JPEGWithEXIF(16, 8, samples.EXIF{DateTimeOriginal: "2024:05:06 07:08:09"})
	p := inspect(t, writeTemp(t, "photo.jpg", jpg), "photo.jpg", toolrun.Options{}).Probe
	if p.CapturedAt == nil || !p.CapturedAt.Equal(time.Date(2024, 5, 6, 7, 8, 9, 0, time.UTC)) {
		t.Errorf("captured at %v, want 2024-05-06T07:08:09Z", p.CapturedAt)
	}
	if p.Latitude != nil || p.Longitude != nil {
		t.Errorf("a photo without GPS got %v, %v", *p.Latitude, *p.Longitude)
	}
}

func TestInspectReportsDisplayedSize(t *testing.T) {
	for orientation, want := range map[int][2]int{1: {120, 80}, 3: {120, 80}, 5: {80, 120}, 8: {80, 120}} {
		jpg := samples.JPEGWithEXIF(120, 80, samples.EXIF{Orientation: orientation})
		p := inspect(t, writeTemp(t, "o.jpg", jpg), "o.jpg", toolrun.Options{}).Probe
		if *p.Width != want[0] || *p.Height != want[1] {
			t.Errorf("orientation %d: %dx%d, want %dx%d", orientation, *p.Width, *p.Height, want[0], want[1])
		}
	}
}

func TestInspectEmptyFile(t *testing.T) {
	p := inspect(t, writeTemp(t, "notes.txt", nil), "notes.txt", toolrun.Options{}).Probe
	if p.MediaKind != "document" || p.MIME != "text/plain" || len(probeErrors(p)) != 0 {
		t.Errorf("probe = %+v", p)
	}
}

func TestInspectVideo(t *testing.T) {
	exttool.Require(t, "ffmpeg", "ffprobe")
	v := samples.Video(t, t.TempDir(), "clip.mp4", samples.VideoOptions{Seconds: 2, Width: 160, Height: 90, Audio: true,
		CreationTime: "2024-05-06T07:08:09Z", Location: "+37.3349-122.0090/"})
	ins := inspect(t, v, "Clip.MP4", toolrun.Options{})
	p := ins.Probe
	if p.MediaKind != "video" || p.MIME != "video/mp4" || p.Extension != "mp4" || !p.HasVideo || !p.HasAudio ||
		*p.Width != 160 || *p.Height != 90 || ins.Rotation != 0 || ins.ThumbSource != "video" {
		t.Errorf("inspection = %+v, probe = %+v", ins, p)
	}
	if p.DurationMS == nil || *p.DurationMS < 1900 || *p.DurationMS > 2100 {
		t.Errorf("duration = %v", p.DurationMS)
	}
	if p.CapturedAt == nil || !p.CapturedAt.Equal(time.Date(2024, 5, 6, 7, 8, 9, 0, time.UTC)) {
		t.Errorf("captured at %v", p.CapturedAt)
	}
	if !near(p.Latitude, 37.3349) || !near(p.Longitude, -122.009) {
		t.Errorf("gps = %v, %v", p.Latitude, p.Longitude)
	}
	if p.Extra["video_codec"] != "mpeg4" || p.Extra["audio_codec"] != "aac" {
		t.Errorf("extra = %v", p.Extra)
	}
}

func TestInspectRotatedVideoReportsDisplayedSize(t *testing.T) {
	exttool.Require(t, "ffmpeg", "ffprobe")
	dir := t.TempDir()
	for _, r := range []int{90, 270} {
		v := samples.Video(t, dir, fmt.Sprintf("r%d.mp4", r), samples.VideoOptions{Seconds: 1, Width: 160, Height: 90, Rotation: r})
		ins := inspect(t, v, "r.mp4", toolrun.Options{})
		if ins.Rotation != r || *ins.Probe.Width != 90 || *ins.Probe.Height != 160 || ins.Probe.Extra["rotation"] != r {
			t.Errorf("rotation %d: inspection %+v, size %dx%d", r, ins, *ins.Probe.Width, *ins.Probe.Height)
		}
	}
}

func TestInspectAudio(t *testing.T) {
	exttool.Require(t, "ffmpeg", "ffprobe")
	dir := t.TempDir()
	p := inspect(t, samples.Audio(t, dir, "tone.wav", 2), "tone.wav", toolrun.Options{}).Probe
	if p.MediaKind != "audio" || p.MIME != "audio/wav" || !p.HasAudio || p.HasVideo || p.Width != nil ||
		p.DurationMS == nil || *p.DurationMS != 2000 {
		t.Errorf("wav probe = %+v", p)
	}
	mkv := inspect(t, samples.Audio(t, dir, "song.mkv", 1), "song.mkv", toolrun.Options{})
	if mkv.Probe.MediaKind != "audio" || mkv.ThumbSource != "" {
		t.Errorf("audio-only Matroska = %+v (its bytes say video/matroska; the streams say audio)", mkv)
	}
}

func TestInspectPDF(t *testing.T) {
	exttool.Require(t, "pdfinfo")
	ins := inspect(t, writeTemp(t, "doc.pdf", samples.PDF(3, "Sample title", "Sample author")), "doc.pdf", toolrun.Options{})
	p := ins.Probe
	if p.MediaKind != "document" || p.MIME != "application/pdf" || p.Pages == nil || *p.Pages != 3 || ins.ThumbSource != "pdf" {
		t.Errorf("inspection = %+v, probe = %+v", ins, p)
	}
	if p.Extra["pdf_title"] != "Sample title" || p.Extra["pdf_author"] != "Sample author" || p.Extra["encrypted"] != false {
		t.Errorf("extra = %v", p.Extra)
	}
}

func TestInspectCorruptMediaIsBestEffort(t *testing.T) {
	exttool.Require(t, "ffmpeg", "ffprobe", "pdfinfo")
	dir := t.TempDir()
	full, err := os.ReadFile(samples.Video(t, dir, "full.mp4", samples.VideoOptions{Seconds: 4}))
	if err != nil {
		t.Fatal(err)
	}
	ins := inspect(t, writeTemp(t, "clip.mp4", full[:len(full)/2]), "clip.mp4", toolrun.Options{})
	if p := ins.Probe; p.MediaKind != "video" || p.MIME != "video/mp4" || p.DurationMS != nil || ins.ThumbSource != "" ||
		len(probeErrors(p)) != 1 || !strings.HasPrefix(probeErrors(p)[0], "ffprobe: ") {
		t.Errorf("truncated video: %+v", ins)
	}
	ins = inspect(t, writeTemp(t, "broken.pdf", []byte("%PDF-1.4\nthis is not a real PDF\n")), "broken.pdf", toolrun.Options{})
	if p := ins.Probe; p.MediaKind != "document" || p.Pages != nil || ins.ThumbSource != "" ||
		len(probeErrors(p)) != 1 || !strings.HasPrefix(probeErrors(p)[0], "pdfinfo: ") {
		t.Errorf("broken PDF: %+v", ins)
	}
}

func TestInspectWithoutTools(t *testing.T) {
	exttool.Require(t, "ffmpeg")
	v := samples.Video(t, t.TempDir(), "clip.mp4", samples.VideoOptions{Seconds: 1})
	t.Setenv("PATH", t.TempDir())
	ins := inspect(t, v, "clip.mp4", toolrun.Options{})
	if errs := probeErrors(ins.Probe); ins.Probe.MediaKind != "video" || ins.ThumbSource != "" ||
		!slices.Equal(errs, []string{"ffprobe: not installed"}) {
		t.Errorf("inspection = %+v, errors %q", ins, errs)
	}
}

func TestInspectSurvivesToolTimeout(t *testing.T) {
	bin := t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, "ffprobe"), []byte("#!/bin/sh\nsleep 30\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	mp4 := writeTemp(t, "clip.mp4", append([]byte("\x00\x00\x00\x18ftypisom\x00\x00\x02\x00isomiso2mp41"), make([]byte, 64)...))
	start := time.Now()
	ins := inspect(t, mp4, "clip.mp4", toolrun.Options{Timeout: 300 * time.Millisecond})
	if time.Since(start) > 3*time.Second {
		t.Errorf("Inspect took %v with a hanging ffprobe", time.Since(start))
	}
	if errs := probeErrors(ins.Probe); !slices.Equal(errs, []string{"ffprobe: timed out"}) {
		t.Errorf("errors = %q", errs)
	}
}

func TestProbeErrorsNameTheFileNotItsPath(t *testing.T) {
	exttool.Require(t, "ffmpeg", "ffprobe")
	dir := t.TempDir()
	full, err := os.ReadFile(samples.Video(t, dir, "full.mp4", samples.VideoOptions{Seconds: 2}))
	if err != nil {
		t.Fatal(err)
	}
	blob := filepath.Join(dir, "ab", "abcdef0123456789")
	if err := os.MkdirAll(filepath.Dir(blob), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(blob, full[:len(full)/2], 0o644); err != nil {
		t.Fatal(err)
	}
	errs := probeErrors(inspect(t, blob, "Holiday clip.mp4", toolrun.Options{}).Probe)
	if len(errs) != 1 {
		t.Fatalf("errors = %q, want one", errs)
	}
	if strings.Contains(errs[0], dir) || strings.Contains(errs[0], "abcdef0123456789") {
		t.Errorf("the probe error shows where the blob is: %q", errs[0])
	}
}
