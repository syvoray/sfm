// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package samples

import (
	"path/filepath"
	"testing"
)

// FFmpeg runs ffmpeg -nostdin -hide_banner -v error -y <args> and fails the test on error. Callers
// call exttool.Require(t, "ffmpeg") first.
func FFmpeg(t testing.TB, args ...string) {
	t.Helper()
	ffmpeg(t, append([]string{"-nostdin", "-hide_banner", "-v", "error", "-y"}, args...))
}

// SpeechLike writes speech.m4a: 50 s of a 440 Hz tone, stereo AAC, silent at 4–5 s, 12–12.6 s and 40–42 s.
func SpeechLike(t testing.TB, dir string) string {
	t.Helper()
	out := filepath.Join(dir, "speech.m4a")
	FFmpeg(t, "-f", "lavfi", "-i", "sine=frequency=440:sample_rate=44100:duration=50",
		"-af", "volume='if(between(t,4,5)+between(t,12,12.6)+between(t,40,42),0,1)':eval=frame",
		"-ac", "2", "-c:a", "aac", "-b:a", "96k", out)
	return out
}

// ScenesVideo writes scenes.mp4: 70 s of 640x360 H.264 at 10 fps, red until 7 s, blue until 15 s,
// SMPTE bars until 40 s, then green, with a 330 Hz AAC track.
func ScenesVideo(t testing.TB, dir string) string {
	t.Helper()
	out := filepath.Join(dir, "scenes.mp4")
	FFmpeg(t, "-f", "lavfi", "-i", "color=c=red:s=640x360:r=10:d=7",
		"-f", "lavfi", "-i", "color=c=blue:s=640x360:r=10:d=8",
		"-f", "lavfi", "-i", "smptebars=s=640x360:r=10:d=25",
		"-f", "lavfi", "-i", "color=c=green:s=640x360:r=10:d=30",
		"-f", "lavfi", "-i", "sine=frequency=330:sample_rate=44100:duration=70",
		"-filter_complex", "[0:v][1:v][2:v][3:v]concat=n=4:v=1:a=0[v]", "-map", "[v]", "-map", "4:a",
		"-c:v", "libx264", "-preset", "ultrafast", "-pix_fmt", "yuv420p", "-g", "20", "-c:a", "aac", "-b:a", "64k",
		"-shortest", out)
	return out
}
