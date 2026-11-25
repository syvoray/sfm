// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package samples

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/syvoray/sfm/server/internal/toolrun"
)

// VideoOptions describe the clip Video renders.
type VideoOptions struct {
	Seconds       int    // default 2
	Width, Height int    // even; default 160x90
	Audio         bool   // add a 440 Hz tone
	Rotation      int    // display rotation, degrees counter-clockwise (ffmpeg -display_rotation)
	CreationTime  string // RFC 3339, written to the creation_time tag
	Location      string // ISO 6709, written to the location tag
}

// Video renders the quadrant picture as an MPEG-4 Part 2 clip (AAC audio) with ffmpeg into
// dir/name and returns the path. Callers call exttool.Require(t, "ffmpeg") first.
func Video(t testing.TB, dir, name string, o VideoOptions) string {
	t.Helper()
	if o.Seconds == 0 {
		o.Seconds = 2
	}
	if o.Width == 0 || o.Height == 0 {
		o.Width, o.Height = 160, 90
	}
	secs := strconv.Itoa(o.Seconds)
	picture := filepath.Join(dir, name+".quadrants.png")
	if err := os.WriteFile(picture, PNG(o.Width, o.Height), 0o600); err != nil {
		t.Fatalf("samples: write picture: %v", err)
	}
	out := filepath.Join(dir, name)
	var meta []string
	if o.CreationTime != "" {
		meta = append(meta, "-metadata", "creation_time="+o.CreationTime)
	}
	if o.Location != "" {
		meta = append(meta, "-metadata", "location="+o.Location)
	}
	encoded := out
	if o.Rotation != 0 {
		encoded = filepath.Join(dir, "unrotated."+name)
	}
	args := []string{"-nostdin", "-hide_banner", "-loglevel", "error", "-y", "-loop", "1", "-framerate", "10", "-i", picture}
	if o.Audio {
		args = append(args, "-f", "lavfi", "-i", "sine=frequency=440:duration="+secs)
	}
	args = append(args, "-t", secs, "-c:v", "mpeg4", "-q:v", "3", "-pix_fmt", "yuv420p")
	if o.Audio {
		args = append(args, "-c:a", "aac", "-shortest")
	}
	if o.Rotation == 0 {
		args = append(args, meta...) // the last pass carries the tags
	}
	ffmpeg(t, append(args, encoded))
	if o.Rotation != 0 {
		// The copy with -display_rotation drops the intermediate's creation_time: the tags go here.
		args = []string{"-nostdin", "-hide_banner", "-loglevel", "error", "-y",
			"-display_rotation", strconv.Itoa(o.Rotation), "-i", encoded, "-c", "copy"}
		ffmpeg(t, append(append(args, meta...), out))
	}
	return out
}

// Audio renders a 440 Hz tone of the given length into dir/name; the codec follows the
// extension: .wav pcm_s16le, .flac flac, .m4a aac, .mkv flac.
func Audio(t testing.TB, dir, name string, seconds int) string {
	t.Helper()
	codec := map[string]string{".wav": "pcm_s16le", ".flac": "flac", ".m4a": "aac", ".mkv": "flac", ".webm": "libopus"}[strings.ToLower(filepath.Ext(name))]
	if codec == "" {
		t.Fatalf("samples: no audio codec for %q", name)
	}
	out := filepath.Join(dir, name)
	ffmpeg(t, []string{"-nostdin", "-hide_banner", "-loglevel", "error", "-y",
		"-f", "lavfi", "-i", "sine=frequency=440:duration=" + strconv.Itoa(seconds), "-c:a", codec, out})
	return out
}

func ffmpeg(t testing.TB, args []string) {
	t.Helper()
	if _, err := toolrun.Run(context.Background(), "ffmpeg", args, toolrun.Options{Timeout: 60 * time.Second}); err != nil {
		var ee *toolrun.ExitError
		if errors.As(err, &ee) {
			t.Fatalf("samples: ffmpeg %s: %s", strings.Join(args, " "), ee.Stderr)
		}
		t.Fatalf("samples: ffmpeg: %v", err)
	}
}
