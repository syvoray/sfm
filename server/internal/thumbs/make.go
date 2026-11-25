// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package thumbs

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"github.com/syvoray/sfm/server/internal/toolrun"
)

// orientationFilters turn an image stored with an EXIF orientation upright (ffmpeg runs with
// -noautorotate, so the result never depends on whether a given ffmpeg rotates images itself).
var orientationFilters = map[int]string{
	2: "hflip", 3: "hflip,vflip", 4: "vflip", 5: "transpose=0", 6: "transpose=1", 7: "transpose=3", 8: "transpose=2",
}

// rotationFilters turn a video frame by its display rotation.
var rotationFilters = map[int]string{90: "transpose=2", 180: "hflip,vflip", 270: "transpose=1"}

// The source is brought down to the large size first, so that a 200-megapixel photo costs a
// 1024-pixel frame from then on; the small size comes from the large one. Neither ever enlarges,
// and both boxes are square, so turning the picture upright after scaling gives the same sizes.
const (
	toLarge = "scale=w='min(1024,iw)':h='min(1024,ih)':force_original_aspect_ratio=decrease:flags=lanczos"
	toSmall = "scale=w='min(256,iw)':h='min(256,ih)':force_original_aspect_ratio=decrease:flags=lanczos"
	outputs = "split=2[a][b];[a]" + toSmall + "[s];[b]null[l]"
)

// imageGraph scales, flattens transparency on white, applies o (a filter or "") and splits.
func imageGraph(o string) string {
	return "[0:v:0]" + toLarge + ",format=rgba,split=2[fg][x];[x]drawbox=c=white:t=fill:replace=1[bg];" +
		"[bg][fg]overlay=format=auto[flat];[flat]" + withComma(o) + outputs
}

// videoGraph scales, applies o (a filter or "") and splits.
func videoGraph(o string) string { return "[0:v:0]" + toLarge + "," + withComma(o) + outputs }

func withComma(o string) string {
	if o == "" {
		return ""
	}
	return o + ","
}

// Make renders both sizes as JPEG and publishes them together (one directory rename): either
// both appear or neither. It does nothing when Has is already true.
func (s *Store) Make(ctx context.Context, sha256 string, src Source) error {
	if !validKey(sha256) {
		return fmt.Errorf("thumbs: invalid blob key %q", sha256)
	}
	if s.Has(sha256) {
		return nil
	}
	parent := filepath.Join(s.root, sha256[:2])
	if err := os.MkdirAll(parent, 0o750); err != nil {
		return fmt.Errorf("thumbs: %w", err)
	}
	b := make([]byte, 8)
	if _, err := rand.Read(b); err != nil {
		return fmt.Errorf("thumbs: %w", err)
	}
	tmp := filepath.Join(parent, tmpPrefix+hex.EncodeToString(b))
	if err := os.Mkdir(tmp, 0o750); err != nil {
		return fmt.Errorf("thumbs: %w", err)
	}
	defer func() { _ = os.RemoveAll(tmp) }() // nothing left once it was renamed
	if err := s.render(ctx, src, tmp); err != nil {
		return err
	}
	return s.publish(sha256, tmp)
}

// publish renames tmp to the blob's directory. When that exists, another Make won: nothing to
// do, unless it lacks a size (never left by a Make), which is replaced.
func (s *Store) publish(sha256, tmp string) error {
	final := s.dir(sha256)
	err := os.Rename(tmp, final)
	if err == nil || s.Has(sha256) {
		return nil
	}
	if _, statErr := os.Stat(final); statErr == nil {
		if rmErr := os.RemoveAll(final); rmErr != nil {
			return fmt.Errorf("thumbs: replace an incomplete thumbnail directory: %w", rmErr)
		}
		if err = os.Rename(tmp, final); err == nil || s.Has(sha256) {
			return nil
		}
	}
	return fmt.Errorf("thumbs: publish: %w", err)
}

// render writes 256.jpg and 1024.jpg into dir.
func (s *Store) render(ctx context.Context, src Source, dir string) error {
	path, err := filepath.Abs(src.Path)
	if err != nil {
		return fmt.Errorf("thumbs: %w", err)
	}
	switch src.Kind {
	case FromImage:
		return s.ffmpeg(ctx, path, imageGraph(orientationFilters[src.Orientation]), 0, dir)
	case FromVideo:
		graph := videoGraph(rotationFilters[src.Rotation])
		if src.At > 0 {
			err := s.ffmpeg(ctx, path, graph, src.At, dir)
			if err == nil || ctx.Err() != nil {
				return err
			}
			// Past the end ffmpeg writes no frame: take the first one.
			for _, size := range Sizes {
				_ = os.Remove(filepath.Join(dir, strconv.Itoa(size)+".jpg"))
			}
		}
		return s.ffmpeg(ctx, path, graph, 0, dir)
	case FromPDF:
		root := filepath.Join(dir, "page")
		if _, err := toolrun.Run(ctx, "pdftoppm",
			[]string{"-png", "-f", "1", "-l", "1", "-singlefile", "-scale-to", "1024", path, root}, s.tools); err != nil {
			return fmt.Errorf("thumbs: pdftoppm: %w", err)
		}
		err := s.ffmpeg(ctx, root+".png", imageGraph(""), 0, dir)
		_ = os.Remove(root + ".png")
		return err
	}
	return fmt.Errorf("thumbs: unknown source kind %q", src.Kind)
}

// errNoFrame is a run of ffmpeg that succeeded without writing both sizes.
var errNoFrame = errors.New("thumbs: ffmpeg wrote no thumbnail")

// ffmpeg renders both sizes of the first frame at at (0: from the start) of path into dir.
func (s *Store) ffmpeg(ctx context.Context, path, graph string, at time.Duration, dir string) error {
	// One thread for the decoder, the filters and each encoder: ffmpeg otherwise starts threads per
	// core, and under the address-space limit of toolrun their reservations, not the pictures,
	// run out of memory first.
	args := []string{"-nostdin", "-hide_banner", "-loglevel", "error", "-y", "-filter_complex_threads", "1",
		"-noautorotate", "-threads", "1"}
	if at > 0 {
		args = append(args, "-ss", strconv.FormatFloat(at.Seconds(), 'f', 3, 64))
	}
	args = append(args, "-i", "file:"+path, "-filter_complex", graph)
	for _, out := range []struct{ label, size string }{{"[s]", "256"}, {"[l]", "1024"}} {
		args = append(args, "-map", out.label, "-frames:v", "1", "-q:v", "4", "-threads", "1", "-f", "image2",
			filepath.Join(dir, out.size+".jpg"))
	}
	if _, err := toolrun.Run(ctx, "ffmpeg", args, s.tools); err != nil {
		return fmt.Errorf("thumbs: ffmpeg: %w", err)
	}
	for _, size := range Sizes {
		if info, err := os.Stat(filepath.Join(dir, strconv.Itoa(size)+".jpg")); err != nil || info.Size() == 0 {
			return errNoFrame
		}
	}
	return nil
}
