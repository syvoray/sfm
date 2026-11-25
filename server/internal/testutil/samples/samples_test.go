// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package samples_test

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"strconv"
	"strings"
	"testing"

	"github.com/syvoray/sfm/server/internal/testutil/exttool"
	"github.com/syvoray/sfm/server/internal/testutil/samples"
	"github.com/syvoray/sfm/server/internal/toolrun"
)

func TestQuadrantPicturesDecode(t *testing.T) {
	quad := [4]string{"red", "green", "blue", "white"}
	for name, b := range map[string][]byte{
		"png":  samples.PNG(120, 80),
		"jpeg": samples.JPEG(120, 80),
		"exif": samples.JPEGWithEXIF(120, 80, samples.EXIF{Orientation: 6, Make: "Acme", HasGPS: true, Latitude: -23.5, Longitude: -46.6}),
	} {
		if w, h, c := samples.Corners(t, b); w != 120 || h != 80 || c != quad {
			t.Errorf("%s: %dx%d %v", name, w, h, c)
		}
	}
	w, h, c := samples.Corners(t, samples.TransparentPNG(120, 80))
	if w != 120 || h != 80 || c != [4]string{"red", "transparent", "transparent", "transparent"} {
		t.Errorf("transparent: %dx%d %v", w, h, c)
	}
}

func TestEXIFSegmentFollowsSOI(t *testing.T) {
	b := samples.JPEGWithEXIF(8, 8, samples.EXIF{Orientation: 3})
	if !bytes.Equal(b[:4], []byte{0xFF, 0xD8, 0xFF, 0xE1}) || string(b[6:12]) != "Exif\x00\x00" {
		t.Errorf("head = % x", b[:12])
	}
}

func TestPDFXrefPointsAtObjects(t *testing.T) {
	b := samples.PDF(3, "Sample title", "Sample author")
	if !bytes.HasPrefix(b, []byte("%PDF-1.4\n")) || !bytes.HasSuffix(b, []byte("%%EOF\n")) {
		t.Fatalf("not a PDF")
	}
	for _, want := range []string{"/Count 3", "(Page 3 of 3)", "/Title (Sample title)", "/Author (Sample author)"} {
		if !bytes.Contains(b, []byte(want)) {
			t.Errorf("missing %q", want)
		}
	}
	xref := bytes.Index(b, []byte("xref\n"))
	lines := strings.Split(string(b[xref:]), "\n")
	for i, line := range lines[3:] { // after "xref", "0 <n>" and the free entry
		if !strings.HasSuffix(line, " n ") {
			break
		}
		off, _ := strconv.Atoi(line[:10])
		if want := fmt.Sprintf("%d 0 obj", i+1); !bytes.HasPrefix(b[off:], []byte(want)) {
			t.Errorf("xref entry %d points at %q", i+1, b[off:off+10])
		}
	}
}

func TestVideoAndAudio(t *testing.T) {
	exttool.Require(t, "ffmpeg", "ffprobe")
	dir := t.TempDir()
	v := samples.Video(t, dir, "clip.mp4", samples.VideoOptions{Seconds: 2, Width: 160, Height: 90, Audio: true, Rotation: 90})
	out, err := toolrun.Run(context.Background(), "ffprobe",
		[]string{"-v", "error", "-print_format", "json", "-show_format", "-show_streams", v}, toolrun.Options{})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`"codec_name": "mpeg4"`, `"codec_name": "aac"`, `"width": 160`, `"rotation": 90`} {
		if !strings.Contains(string(out), want) {
			t.Errorf("ffprobe output lacks %s:\n%s", want, out)
		}
	}
	a := samples.Audio(t, dir, "tone.wav", 1)
	if fi, err := os.Stat(a); err != nil || fi.Size() < 40000 {
		t.Errorf("tone.wav: %v, %v", fi, err)
	}
}
