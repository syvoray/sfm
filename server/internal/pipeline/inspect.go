// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package pipeline

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"github.com/syvoray/sfm/server/internal/toolrun"
)

// Inspection is what Inspect learned: the probe document plus what the thumbnailer needs.
type Inspection struct {
	Probe       Probe
	Orientation int    // EXIF orientation 1..8 of an image; 0 when absent
	Rotation    int    // display rotation of a video, degrees counter-clockwise: 0, 90, 180 or 270
	ThumbSource string // "image", "video", "pdf", or "" when no thumbnail can be made
}

// maxProblem bounds the reason of one entry of probe_errors.
const maxProblem = 200

// Inspect learns what a local file is: its real type from its first bytes and its name, and its
// technical metadata from EXIF (images, read in Go), ffprobe (audio, video, and images Go cannot
// measure) and pdfinfo (PDF). A malformed file or a missing or failing tool never makes it fail:
// what could not be read stays empty and the reason goes to Probe.Extra["probe_errors"]
// ([]string, "<tool>: <reason>"). It fails only when path cannot be read or ctx is done.
func Inspect(ctx context.Context, path, name string, tools toolrun.Options) (Inspection, error) {
	if err := ctx.Err(); err != nil {
		return Inspection{}, err
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return Inspection{}, fmt.Errorf("pipeline: inspect: %w", err)
	}
	st, err := os.Stat(abs)
	if err != nil {
		return Inspection{}, fmt.Errorf("pipeline: inspect: %w", err)
	}
	ext := strings.ToLower(strings.TrimPrefix(filepath.Ext(name), "."))
	mimeType, err := DetectType(abs, ext, st.Size())
	if err != nil {
		return Inspection{}, err
	}
	in := &inspector{ctx: ctx, abs: abs, name: name, tools: tools}
	in.ins.Probe = Probe{MediaKind: MediaKind(mimeType, ext), MIME: mimeType, Extension: ext, Extra: map[string]any{}}
	switch {
	case mimeType == "image/svg+xml":
		// Nothing reads its size without rendering it, and no tool here renders it.
	case strings.HasPrefix(mimeType, "image/"):
		err = in.image()
	case strings.HasPrefix(mimeType, "video/"), strings.HasPrefix(mimeType, "audio/"):
		err = in.media()
	case mimeType == "application/pdf":
		err = in.pdf()
	}
	if err != nil {
		return Inspection{}, err
	}
	p := &in.ins.Probe
	if len(in.problems) > 0 {
		p.Extra["probe_errors"] = in.problems
	}
	if len(p.Extra) == 0 {
		p.Extra = nil
	}
	return in.ins, nil
}

// inspector carries one Inspect call.
type inspector struct {
	ctx      context.Context
	abs      string // the absolute path of the file, never written to the probe
	name     string
	tools    toolrun.Options
	ins      Inspection
	problems []string
}

func (in *inspector) image() error {
	p := &in.ins.Probe
	in.ins.ThumbSource = "image"
	info, read, err := readImage(in.abs, p.MIME)
	if err != nil {
		in.problem("exif", err)
	}
	if read {
		in.ins.Orientation = info.Orientation
		if info.Orientation != 0 {
			p.Extra["orientation"] = info.Orientation
		}
		if info.Make != "" {
			p.Extra["camera_make"] = info.Make
		}
		if info.Model != "" {
			p.Extra["camera_model"] = info.Model
		}
		if info.Frames > 1 {
			p.Extra["frames"] = info.Frames
		}
		p.CapturedAt, p.Latitude, p.Longitude = info.CapturedAt, info.Latitude, info.Longitude
		if info.Width > 0 && info.Height > 0 {
			w, h := info.Width, info.Height
			if info.Orientation >= 5 {
				w, h = h, w
			}
			p.Width, p.Height = &w, &h
			return nil
		}
	}
	// A type imagemeta does not measure (BMP and others): ffprobe, for the size only.
	m, err := in.ffprobe()
	if err != nil || m == nil {
		return err
	}
	p.Width, p.Height = m.Width, m.Height
	return nil
}

func (in *inspector) media() error {
	m, err := in.ffprobe()
	if err != nil || m == nil {
		return err
	}
	p := &in.ins.Probe
	p.DurationMS, p.Width, p.Height = m.DurationMS, m.Width, m.Height
	p.HasAudio, p.HasVideo = m.HasAudio, m.HasVideo
	p.CapturedAt, p.Latitude, p.Longitude = m.CapturedAt, m.Latitude, m.Longitude
	for k, v := range m.Extra {
		p.Extra[k] = v
	}
	in.ins.Rotation = m.Rotation
	switch {
	case m.HasVideo:
		p.MediaKind = "video"
		in.ins.ThumbSource = "video"
	case m.HasAudio:
		p.MediaKind = "audio"
	}
	return nil
}

func (in *inspector) pdf() error {
	out, err := toolrun.Run(in.ctx, "pdfinfo", []string{"-isodates", in.abs}, in.tools)
	if err != nil {
		return in.toolFailed("pdfinfo", err)
	}
	info := parsePDFInfo(string(out))
	p := &in.ins.Probe
	p.Extra["encrypted"] = info.Encrypted
	for key, v := range map[string]string{"pdf_title": info.Title, "pdf_author": info.Author,
		"pdf_creator": info.Creator, "pdf_producer": info.Producer, "pdf_created": info.Created} {
		if v != "" {
			p.Extra[key] = v
		}
	}
	if info.Pages <= 0 {
		in.problems = append(in.problems, "pdfinfo: no pages")
		return nil
	}
	pages := info.Pages
	p.Pages = &pages
	in.ins.ThumbSource = "pdf"
	return nil
}

// ffprobe runs ffprobe on the file; nil when it could not tell anything (the reason is recorded).
func (in *inspector) ffprobe() (*mediaInfo, error) {
	out, err := toolrun.Run(in.ctx, "ffprobe",
		[]string{"-v", "error", "-print_format", "json", "-show_format", "-show_streams", "file:" + in.abs}, in.tools)
	if err != nil {
		return nil, in.toolFailed("ffprobe", err)
	}
	m, err := parseFFprobe(out)
	if err != nil {
		in.problem("ffprobe", fmt.Errorf("unreadable output: %w", err))
		return nil, nil
	}
	return &m, nil
}

// toolFailed records why a tool failed and returns nil, unless ctx is done.
func (in *inspector) toolFailed(tool string, err error) error {
	if ctxErr := in.ctx.Err(); ctxErr != nil {
		return ctxErr
	}
	in.problem(tool, err)
	return nil
}

// problem records "<tool>: <reason>", with the file's path replaced by its name.
func (in *inspector) problem(tool string, err error) {
	in.problems = append(in.problems, tool+": "+toolReason(err, in.abs, in.name))
}

// toolReason is the short reason of a tool's failure: "not installed", "timed out", else the
// last line of its standard error, with path (and file:path) replaced by name, so that where
// the blob lives never reaches the probe document.
func toolReason(err error, path, name string) string {
	var reason string
	var ee *toolrun.ExitError
	switch {
	case errors.Is(err, toolrun.ErrNotInstalled):
		reason = "not installed"
	case errors.Is(err, toolrun.ErrOutputTooLarge):
		reason = "output too large"
	case errors.As(err, &ee) && ee.TimedOut:
		reason = "timed out"
	case errors.As(err, &ee):
		reason = lastLine(ee.Stderr)
		if reason == "" {
			reason = fmt.Sprintf("exited with code %d", ee.Code)
		}
	default:
		reason = err.Error()
	}
	reason = strings.ReplaceAll(reason, "file:"+path, name)
	reason = strings.ReplaceAll(reason, path, name)
	return cut(reason, maxProblem)
}

func lastLine(s string) string {
	lines := strings.Split(strings.TrimSpace(s), "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		if l := strings.TrimSpace(lines[i]); l != "" {
			return l
		}
	}
	return ""
}

// cut keeps at most n characters of s.
func cut(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	return string([]rune(s)[:n])
}
