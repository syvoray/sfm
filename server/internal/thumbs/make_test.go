// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package thumbs_test

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/syvoray/sfm/server/internal/testutil/exttool"
	"github.com/syvoray/sfm/server/internal/testutil/samples"
	"github.com/syvoray/sfm/server/internal/thumbs"
	"github.com/syvoray/sfm/server/internal/toolrun"
)

func newStore(t *testing.T) *thumbs.Store { return thumbs.NewStore(t.TempDir(), toolrun.Options{}) }

func key(i int) string { return fmt.Sprintf("%064x", i) }

func srcFile(t *testing.T, name string, b []byte) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(p, b, 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func corners(t *testing.T, s *thumbs.Store, sha string, size int) (int, int, [4]string) {
	t.Helper()
	b, err := os.ReadFile(s.Path(sha, size))
	if err != nil {
		t.Fatal(err)
	}
	return samples.Corners(t, b)
}

var quad = [4]string{"red", "green", "blue", "white"}

func TestImageThumbnailSizesNeverEnlarge(t *testing.T) {
	exttool.Require(t, "ffmpeg")
	cases := []struct{ w, h, sw, sh, lw, lh int }{
		{3000, 2000, 256, 171, 1024, 683},
		{1023, 577, 256, 144, 1023, 577},
		{40, 20, 40, 20, 40, 20},
	}
	s := newStore(t)
	for i, c := range cases {
		k := key(i + 1)
		if err := s.Make(context.Background(), k, thumbs.Source{Path: srcFile(t, "p.png", samples.PNG(c.w, c.h)), Kind: thumbs.FromImage}); err != nil {
			t.Fatal(err)
		}
		if w, h, col := corners(t, s, k, thumbs.Small); w != c.sw || h != c.sh || col != quad {
			t.Errorf("%dx%d small: %dx%d %v", c.w, c.h, w, h, col)
		}
		if w, h, col := corners(t, s, k, thumbs.Large); w != c.lw || h != c.lh || col != quad {
			t.Errorf("%dx%d large: %dx%d %v", c.w, c.h, w, h, col)
		}
	}
}

// What a viewer shows for each EXIF orientation of the stored quadrant picture.
var orientationCorners = map[int][4]string{
	1: {"red", "green", "blue", "white"}, 2: {"green", "red", "white", "blue"},
	3: {"white", "blue", "green", "red"}, 4: {"blue", "white", "red", "green"},
	5: {"red", "blue", "green", "white"}, 6: {"blue", "red", "white", "green"},
	7: {"white", "green", "blue", "red"}, 8: {"green", "white", "red", "blue"},
}

func TestImageThumbnailHonoursEXIFOrientation(t *testing.T) {
	exttool.Require(t, "ffmpeg")
	s := newStore(t)
	for o := 1; o <= 8; o++ {
		jpg := samples.JPEGWithEXIF(120, 80, samples.EXIF{Orientation: o})
		if err := s.Make(context.Background(), key(o), thumbs.Source{Path: srcFile(t, "o.jpg", jpg), Kind: thumbs.FromImage, Orientation: o}); err != nil {
			t.Fatal(err)
		}
		w, h, col := corners(t, s, key(o), thumbs.Small)
		wantW, wantH := 120, 80
		if o >= 5 {
			wantW, wantH = 80, 120
		}
		if col != orientationCorners[o] || w != wantW || h != wantH {
			t.Errorf("orientation %d: %dx%d %v, want %dx%d %v", o, w, h, col, wantW, wantH, orientationCorners[o])
		}
	}
}

func TestTransparentImageIsFlattenedOnWhite(t *testing.T) {
	exttool.Require(t, "ffmpeg")
	s := newStore(t)
	if err := s.Make(context.Background(), key(1), thumbs.Source{Path: srcFile(t, "a.png", samples.TransparentPNG(120, 80)), Kind: thumbs.FromImage}); err != nil {
		t.Fatal(err)
	}
	if _, _, col := corners(t, s, key(1), thumbs.Small); col != [4]string{"red", "white", "white", "white"} {
		t.Errorf("corners = %v", col)
	}
}

func TestVideoThumbnailHonoursRotation(t *testing.T) {
	exttool.Require(t, "ffmpeg")
	want := map[int][4]string{
		0: {"red", "green", "blue", "white"}, 90: {"green", "white", "red", "blue"},
		180: {"white", "blue", "green", "red"}, 270: {"blue", "red", "white", "green"},
	}
	s, dir := newStore(t), t.TempDir()
	for r, wantCorners := range want {
		v := samples.Video(t, dir, fmt.Sprintf("r%d.mp4", r), samples.VideoOptions{Seconds: 2, Width: 160, Height: 90, Rotation: r})
		if err := s.Make(context.Background(), key(r+1), thumbs.Source{Path: v, Kind: thumbs.FromVideo, Rotation: r, At: 500 * time.Millisecond}); err != nil {
			t.Fatal(err)
		}
		w, h, col := corners(t, s, key(r+1), thumbs.Small)
		wantW, wantH := 160, 90
		if r == 90 || r == 270 {
			wantW, wantH = 90, 160
		}
		if col != wantCorners || w != wantW || h != wantH {
			t.Errorf("rotation %d: %dx%d %v", r, w, h, col)
		}
	}
}

func TestVideoThumbnailFallsBackToTheFirstFrame(t *testing.T) {
	exttool.Require(t, "ffmpeg")
	s := newStore(t)
	v := samples.Video(t, t.TempDir(), "short.mp4", samples.VideoOptions{Seconds: 1})
	if err := s.Make(context.Background(), key(1), thumbs.Source{Path: v, Kind: thumbs.FromVideo, At: 10 * time.Second}); err != nil {
		t.Fatalf("a position past the end must fall back to the first frame: %v", err)
	}
	if !s.Has(key(1)) {
		t.Error("no thumbnail")
	}
}

func TestPDFThumbnailRendersAPage(t *testing.T) {
	exttool.Require(t, "ffmpeg", "pdftoppm")
	s := newStore(t)
	if err := s.Make(context.Background(), key(1), thumbs.Source{Path: srcFile(t, "doc.pdf", samples.PDF(3, "t", "a")), Kind: thumbs.FromPDF}); err != nil {
		t.Fatal(err)
	}
	white := [4]string{"white", "white", "white", "white"}
	if w, h, col := corners(t, s, key(1), thumbs.Large); h != 1024 || w < 790 || w > 792 || col != white {
		t.Errorf("large: %dx%d %v (US Letter scaled to 1024 high)", w, h, col)
	}
	if w, h, _ := corners(t, s, key(1), thumbs.Small); h != 256 || w < 197 || w > 199 {
		t.Errorf("small: %dx%d", w, h)
	}
}

func TestLargePhotoThumbnailFitsTheMemoryLimit(t *testing.T) {
	exttool.Require(t, "ffmpeg", "prlimit")
	dir := t.TempDir()
	photo := filepath.Join(dir, "large.jpg")
	// 64 megapixels, what phones shoot in their high-resolution mode.
	if _, err := toolrun.Run(context.Background(), "ffmpeg", []string{"-nostdin", "-hide_banner", "-loglevel", "error", "-y",
		"-f", "lavfi", "-i", "testsrc2=s=9248x6936", "-frames:v", "1", "-pix_fmt", "yuvj420p", "-q:v", "3", photo},
		toolrun.Options{MemoryMB: -1, Timeout: time.Minute}); err != nil {
		t.Fatal(err)
	}
	s := thumbs.NewStore(filepath.Join(dir, "thumbs"), toolrun.Options{MemoryMB: 1024, Timeout: time.Minute})
	if err := s.Make(context.Background(), key(1), thumbs.Source{Path: photo, Kind: thumbs.FromImage}); err != nil {
		t.Fatalf("a 64-megapixel photo under a 1 GiB limit: %v", err)
	}
	if w, h, _ := corners(t, s, key(1), thumbs.Large); w != 1024 || h != 768 {
		t.Errorf("large: %dx%d, want 1024x768", w, h)
	}
	if w, h, _ := corners(t, s, key(1), thumbs.Small); w != 256 || h != 192 {
		t.Errorf("small: %dx%d, want 256x192", w, h)
	}
}
