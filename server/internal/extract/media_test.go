// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package extract_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"image/jpeg"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/syvoray/sfm/server/internal/extract"
	"github.com/syvoray/sfm/server/internal/testutil/exttool"
	"github.com/syvoray/sfm/server/internal/testutil/samples"
)

func near(got, want, slack int64) bool { return got >= want-slack && got <= want+slack }

func sha(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}

func jpegSize(t *testing.T, path string) (int, int) {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	cfg, err := jpeg.DecodeConfig(f)
	if err != nil {
		t.Fatal(err)
	}
	return cfg.Width, cfg.Height
}

func TestDecodeAudioFindsSilences(t *testing.T) {
	exttool.Require(t, "ffmpeg", "ffprobe")
	dir := t.TempDir()
	a, err := tools.DecodeAudio(context.Background(), samples.SpeechLike(t, dir), filepath.Join(dir, "a.wav"), 4*time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if !near(a.DurationMS, 50000, 100) {
		t.Errorf("duration = %d ms, want about 50000", a.DurationMS)
	}
	if len(a.Silences) != 3 {
		t.Fatalf("silences = %v, want 3", a.Silences)
	}
	for i, want := range []extract.Interval{{4000, 5000}, {12000, 12600}, {40000, 42000}} {
		if !near(a.Silences[i].StartMS, want.StartMS, 100) || !near(a.Silences[i].EndMS, want.EndMS, 100) {
			t.Errorf("silence %d = %v, want about %v", i, a.Silences[i], want)
		}
	}
	info, err := tools.ProbeMedia(context.Background(), a.WAVPath)
	if err != nil || !info.HasAudio || info.HasVideo || info.Format != "wav" {
		t.Errorf("probe of the WAV = %+v, %v", info, err)
	}
}

func TestDecodeAudioIsDeterministicAndHonoursLimit(t *testing.T) {
	exttool.Require(t, "ffmpeg")
	dir := t.TempDir()
	src := samples.SpeechLike(t, dir)
	for _, name := range []string{"1.wav", "2.wav"} {
		if _, err := tools.DecodeAudio(context.Background(), src, filepath.Join(dir, name), 4*time.Hour); err != nil {
			t.Fatal(err)
		}
	}
	if sha(t, filepath.Join(dir, "1.wav")) != sha(t, filepath.Join(dir, "2.wav")) {
		t.Error("two decodings of the same file differ")
	}
	short, err := tools.DecodeAudio(context.Background(), src, filepath.Join(dir, "3.wav"), 10*time.Second)
	if err != nil || short.DurationMS != 10000 {
		t.Errorf("limited decoding: %d ms, %v; want 10000", short.DurationMS, err)
	}
}

func TestDecodeAudioTrailingSilenceRunsToTheEnd(t *testing.T) {
	exttool.Require(t, "ffmpeg")
	dir := t.TempDir()
	src := filepath.Join(dir, "edges.wav")
	samples.FFmpeg(t, "-f", "lavfi", "-i", "sine=frequency=440:sample_rate=16000:duration=10",
		"-af", "volume='if(lt(t,2)+gt(t,8),0,1)':eval=frame", "-ac", "1", "-c:a", "pcm_s16le", src)
	a, err := tools.DecodeAudio(context.Background(), src, filepath.Join(dir, "a.wav"), time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if len(a.Silences) != 2 || a.Silences[0].StartMS != 0 || !near(a.Silences[0].EndMS, 2000, 100) ||
		!near(a.Silences[1].StartMS, 8000, 100) || a.Silences[1].EndMS != a.DurationMS {
		t.Errorf("silences = %v (duration %d)", a.Silences, a.DurationMS)
	}
}

func TestDecodeAudioWithoutAudioStream(t *testing.T) {
	exttool.Require(t, "ffmpeg")
	dir := t.TempDir()
	if _, err := tools.DecodeAudio(context.Background(), samples.Video(t, dir, "silent.mp4", samples.VideoOptions{Seconds: 2}), filepath.Join(dir, "a.wav"), time.Hour); !errors.Is(err, extract.ErrNoAudio) {
		t.Errorf("err = %v, want ErrNoAudio", err)
	}
}

func TestDecodeAudioRejectsGarbage(t *testing.T) {
	exttool.Require(t, "ffmpeg", "ffprobe")
	dir := t.TempDir()
	src := filepath.Join(dir, "garbage.mp3")
	if err := os.WriteFile(src, []byte("this is not audio at all, just text pretending"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := tools.DecodeAudio(context.Background(), src, filepath.Join(dir, "a.wav"), time.Hour); !errors.Is(err, extract.ErrUnparseable) {
		t.Errorf("err = %v, want ErrUnparseable", err)
	}
	if _, err := tools.ProbeMedia(context.Background(), src); !errors.Is(err, extract.ErrUnparseable) {
		t.Errorf("probe err = %v, want ErrUnparseable", err)
	}
}

func TestCutWAV(t *testing.T) {
	exttool.Require(t, "ffmpeg", "ffprobe")
	dir := t.TempDir()
	a, err := tools.DecodeAudio(context.Background(), samples.SpeechLike(t, dir), filepath.Join(dir, "a.wav"), time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	w1, w2 := filepath.Join(dir, "w1.wav"), filepath.Join(dir, "w2.wav")
	for _, dst := range []string{w1, w2} {
		if err := extract.CutWAV(a.WAVPath, dst, extract.Interval{StartMS: 12306, EndMS: 41006}); err != nil {
			t.Fatal(err)
		}
	}
	if st, _ := os.Stat(w1); st.Size() != 44+28700*32 {
		t.Errorf("size = %d, want %d (44-byte header + 28.7 s of 16 kHz 16-bit mono)", st.Size(), 44+28700*32)
	}
	if sha(t, w1) != sha(t, w2) {
		t.Error("two cuts of the same window differ")
	}
	if info, err := tools.ProbeMedia(context.Background(), w1); err != nil || info.DurationMS != 28700 || !info.HasAudio {
		t.Errorf("probe = %+v, %v", info, err)
	}
	if err := extract.CutWAV(a.WAVPath, w2, extract.Interval{StartMS: 49000, EndMS: 90000}); err != nil {
		t.Errorf("clipped window: %v", err)
	}
	if err := extract.CutWAV(a.WAVPath, w2, extract.Interval{StartMS: 90000, EndMS: 95000}); err == nil {
		t.Error("a window past the end must fail")
	}
}

func TestDetectScenes(t *testing.T) {
	exttool.Require(t, "ffmpeg")
	dir := t.TempDir()
	src := samples.ScenesVideo(t, dir)
	got, err := tools.DetectScenes(context.Background(), src, 4*time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	var at []int64
	for _, s := range got {
		if s.Score <= 0.3 || s.Score > 1 {
			t.Errorf("score %v out of range", s.Score)
		}
		at = append(at, s.AtMS)
	}
	if want := []int64{7000, 15000, 40000}; !reflect.DeepEqual(at, want) {
		t.Errorf("scene changes at %v, want %v", at, want)
	}
	if limited, err := tools.DetectScenes(context.Background(), src, 10*time.Second); err != nil || len(limited) != 1 {
		t.Errorf("first 10 s: %v, %v; want only the change at 7 s", limited, err)
	}
}

func TestGrabFrameJPEG(t *testing.T) {
	exttool.Require(t, "ffmpeg")
	dir := t.TempDir()
	src := samples.ScenesVideo(t, dir)
	dst := filepath.Join(dir, "f.jpg")
	if ok, err := tools.GrabFrameJPEG(context.Background(), src, 41000, extract.MaxFrameEdge, dst); err != nil || !ok {
		t.Fatalf("grab at 41 s: ok=%v err=%v", ok, err)
	}
	if w, h := jpegSize(t, dst); w != 640 || h != 360 {
		t.Errorf("frame is %dx%d, want 640x360 (never enlarged)", w, h)
	}
	if ok, err := tools.GrabFrameJPEG(context.Background(), src, 41000, 320, dst); err != nil || !ok {
		t.Fatalf("grab small: ok=%v err=%v", ok, err)
	}
	if w, h := jpegSize(t, dst); w != 320 || h != 180 {
		t.Errorf("frame is %dx%d, want 320x180", w, h)
	}
	if ok, err := tools.GrabFrameJPEG(context.Background(), src, 500000, extract.MaxFrameEdge, dst); err != nil || ok {
		t.Errorf("grab past the end: ok=%v err=%v, want false and no error", ok, err)
	}
}

func TestResizeImageJPEG(t *testing.T) {
	exttool.Require(t, "ffmpeg")
	dir := t.TempDir()
	for _, tc := range []struct{ w, h, wantW, wantH int }{{4000, 3000, 1568, 1176}, {1080, 1920, 882, 1568}, {200, 100, 200, 100}} {
		src := filepath.Join(dir, fmt.Sprintf("%dx%d.png", tc.w, tc.h))
		if err := os.WriteFile(src, samples.PNG(tc.w, tc.h), 0o600); err != nil {
			t.Fatal(err)
		}
		dst := filepath.Join(dir, fmt.Sprintf("%dx%d.jpg", tc.w, tc.h))
		if err := tools.ResizeImageJPEG(context.Background(), src, dst, extract.MaxImageEdge); err != nil {
			t.Fatalf("%dx%d: %v", tc.w, tc.h, err)
		}
		if w, h := jpegSize(t, dst); w != tc.wantW || h != tc.wantH {
			t.Errorf("%dx%d resized to %dx%d, want %dx%d", tc.w, tc.h, w, h, tc.wantW, tc.wantH)
		}
	}
	bad := filepath.Join(dir, "bad.png")
	if err := os.WriteFile(bad, []byte("not an image"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := tools.ResizeImageJPEG(context.Background(), bad, filepath.Join(dir, "bad.jpg"), extract.MaxImageEdge); !errors.Is(err, extract.ErrUnparseable) {
		t.Errorf("err = %v, want ErrUnparseable", err)
	}
}

func TestDecodeAudioUnwritableOutputIsNotNoAudio(t *testing.T) {
	exttool.Require(t, "ffmpeg")
	dir := t.TempDir()
	src := samples.Audio(t, dir, "tone.wav", 1)
	// ffmpeg says "Error opening output" here too, as it does after a -map that matches nothing.
	if _, err := tools.DecodeAudio(context.Background(), src, filepath.Join(dir, "missing", "a.wav"), time.Hour); err == nil || errors.Is(err, extract.ErrNoAudio) {
		t.Errorf("err = %v, want a failure that is not ErrNoAudio", err)
	}
}

func TestCutWAVRejectsOtherWAVsAndEmptyWindows(t *testing.T) {
	exttool.Require(t, "ffmpeg")
	dir := t.TempDir()
	src := samples.Audio(t, dir, "tone.wav", 2) // 44.1 kHz: not what DecodeAudio writes
	if err := extract.CutWAV(src, filepath.Join(dir, "w.wav"), extract.Interval{StartMS: 0, EndMS: 1000}); err == nil {
		t.Error("cutting a 44.1 kHz WAV must fail")
	}
	a, err := tools.DecodeAudio(context.Background(), src, filepath.Join(dir, "a.wav"), time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if err := extract.CutWAV(a.WAVPath, filepath.Join(dir, "w.wav"), extract.Interval{StartMS: 500, EndMS: 500}); err == nil {
		t.Error("an empty window must fail")
	}
}
