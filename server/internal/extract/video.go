// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package extract

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"strings"
	"time"

	"github.com/syvoray/sfm/server/internal/toolrun"
)

// MediaInfo is what ffprobe says about a media file.
type MediaInfo struct {
	DurationMS int64
	Format     string // ffprobe's format_name, e.g. "wav" or "mov,mp4,m4a,3gp,3g2,mj2"
	HasAudio   bool
	HasVideo   bool
}

// ProbeMedia runs ffprobe within Base's time limit (30 s by default); a file it cannot read gives
// ErrUnparseable.
func (t Tools) ProbeMedia(ctx context.Context, path string) (MediaInfo, error) {
	out, err := toolrun.Run(ctx, "ffprobe", []string{"-v", "error",
		"-show_entries", "format=duration,format_name:stream=codec_type", "-of", "json", path}, t.opts(toolOutput))
	if err != nil {
		return MediaInfo{}, toolErr(err)
	}
	var doc struct {
		Format struct {
			Duration   string `json:"duration"`
			FormatName string `json:"format_name"`
		} `json:"format"`
		Streams []struct {
			CodecType string `json:"codec_type"`
		} `json:"streams"`
	}
	if err := json.Unmarshal(out, &doc); err != nil {
		return MediaInfo{}, fmt.Errorf("%w: ffprobe printed no JSON: %w", ErrUnparseable, err)
	}
	info := MediaInfo{Format: doc.Format.FormatName}
	if ms, ok := seconds(doc.Format.Duration); ok { // "N/A" for a still image
		info.DurationMS = max(ms, 0)
	}
	for _, s := range doc.Streams {
		switch s.CodecType {
		case "audio":
			info.HasAudio = true
		case "video":
			info.HasVideo = true
		}
	}
	return info, nil
}

const (
	MaxImageEdge = 1568 // spec §10: images sent to vision
	MaxFrameEdge = 768  // spec §10: video frames
)

// ResizeImageJPEG writes the first frame of an image file as a JPEG whose longest side is at most
// maxEdge; smaller images are not enlarged. An image ffmpeg cannot decode gives ErrUnparseable.
func (t Tools) ResizeImageJPEG(ctx context.Context, src, dst string, maxEdge int) error {
	if err := freshOutput(dst, maxEdge); err != nil {
		return err
	}
	_, err := toolrun.Run(ctx, "ffmpeg", []string{"-nostdin", "-hide_banner", "-v", "error", "-y", "-i", src,
		"-frames:v", "1", "-vf", scaleFilter(maxEdge), "-q:v", "3", "-f", "image2", "-update", "1", dst}, t.opts(toolOutput))
	if err == nil && !written(dst) {
		return fmt.Errorf("%w: ffmpeg wrote no image", ErrUnparseable) // an ffmpeg that exits 0 without a frame
	}
	return toolErr(err)
}

// GrabFrameJPEG writes the video frame at atMS as a JPEG no larger than maxEdge. ok is false, with
// no error, when the video has no frame there.
func (t Tools) GrabFrameJPEG(ctx context.Context, src string, atMS int64, maxEdge int, dst string) (ok bool, err error) {
	if err := freshOutput(dst, maxEdge); err != nil {
		return false, err
	}
	_, err = toolrun.Run(ctx, "ffmpeg", []string{"-nostdin", "-hide_banner", "-v", "error", "-y",
		"-ss", secondsArg(time.Duration(max(atMS, 0)) * time.Millisecond), "-i", src, "-an", "-sn", "-dn",
		"-frames:v", "1", "-vf", scaleFilter(maxEdge), "-q:v", "3", "-f", "image2", "-update", "1", dst}, t.opts(toolOutput))
	if err == nil {
		return written(dst), nil // older ffmpeg exits 0 without a file when no frame is there
	}
	var ee *toolrun.ExitError
	if errors.As(err, &ee) && !ee.TimedOut && !written(dst) && strings.Contains(ee.Stderr, "received no packets") {
		return false, nil // ffmpeg 9 fails instead
	}
	return false, toolErr(err)
}

// freshOutput removes a file left at dst, so that only a file this call writes counts, and checks maxEdge.
func freshOutput(dst string, maxEdge int) error {
	if maxEdge <= 0 {
		return fmt.Errorf("extract: the longest side must be positive, not %d", maxEdge)
	}
	if err := os.Remove(dst); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}

// written reports whether a non-empty file exists at path.
func written(path string) bool {
	st, err := os.Stat(path)
	return err == nil && st.Mode().IsRegular() && st.Size() > 0
}

// scaleFilter shrinks a picture to fit a square of maxEdge, keeping its shape and never enlarging it.
func scaleFilter(maxEdge int) string {
	return fmt.Sprintf("scale=w='min(%d,iw)':h='min(%d,ih)':force_original_aspect_ratio=decrease", maxEdge, maxEdge)
}

// DetectScenes returns the scene changes (score above 0.3) in the first limit of a video, in order.
// The deadline is the larger of Base's and limit/5 + 1 min.
func (t Tools) DetectScenes(ctx context.Context, src string, limit time.Duration) ([]SceneChange, error) {
	if limit <= 0 {
		return nil, errors.New("extract: detect scenes: the limit must be positive")
	}
	out, err := toolrun.Run(ctx, "ffmpeg", []string{"-nostdin", "-hide_banner", "-nostats", "-v", "error",
		"-t", secondsArg(limit), "-i", src, "-an", "-sn", "-dn",
		"-vf", "scale=320:-2,select='gt(scene,0.3)',metadata=mode=print:file=-", "-f", "null", "-"}, t.mediaOpts(limit))
	if err != nil {
		return nil, toolErr(err)
	}
	return parseScenes(string(out)), nil
}
