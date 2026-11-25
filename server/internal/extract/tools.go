// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package extract

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/syvoray/sfm/server/internal/toolrun"
)

// Tools runs the external programs of this package (pdftotext, pdftoppm, ffmpeg, ffprobe) through
// toolrun: no shell, own process group, output cap and memory limit. Base carries the deployment's
// limits, the same toolrun.Options the probe of P02 part B gets (SFM_TOOL_TIMEOUT and
// SFM_TOOL_MEMORY_MB); the zero value uses toolrun's defaults. Each method sets its own MaxOutput
// and stretches Timeout for long media (see each method).
type Tools struct {
	Base toolrun.Options
}

// toolErr turns a toolrun failure into this package's errors: a *toolrun.ExitError that did not time
// out becomes ErrUnparseable (wrapped with the program and the last stderr line, never the command
// line, which holds paths), unless it failed writing to a full disk; toolrun.ErrOutputTooLarge
// becomes ErrTooLarge; anything else (timeout, toolrun.ErrNotInstalled, a cancelled ctx, a full
// disk) is returned as it is, so the job retries.
func toolErr(err error) error {
	if err == nil {
		return nil
	}
	var ee *toolrun.ExitError
	switch {
	case errors.Is(err, toolrun.ErrOutputTooLarge):
		return fmt.Errorf("%w: %w", ErrTooLarge, err)
	case errors.As(err, &ee) && !ee.TimedOut:
		if strings.Contains(ee.Stderr, "No space left on device") {
			return err // a full disk is not the file's fault: the job retries
		}
		if line := lastLine(ee.Stderr); line != "" {
			return fmt.Errorf("%w: %s: %s", ErrUnparseable, ee.Program, line)
		}
		return fmt.Errorf("%w: %s exited with %d", ErrUnparseable, ee.Program, ee.Code)
	}
	return err
}

// lastLine is the last non-empty line of s, trimmed.
func lastLine(s string) string {
	lines := strings.Split(strings.TrimSpace(s), "\n")
	return strings.TrimSpace(lines[len(lines)-1])
}

// opts is Base with this call's output cap.
func (t Tools) opts(maxOutput int64) toolrun.Options {
	o := t.Base
	o.MaxOutput = maxOutput
	return o
}

const (
	// toolOutput caps the stdout of the calls that write files (images, frames) or print little.
	toolOutput = 4 << 20
	// mediaOutput caps the silence and scene lines of one pass. A 4 h track can hold up to about
	// 48,000 silences of 0.3 s, around 180 bytes of lines each: 4 MiB is not always enough.
	mediaOutput = 16 << 20
)

// mediaOpts is Base for a pass over limit of media: mediaOutput, and a deadline of
// limit/5 + 1 min when that is longer than Base's.
func (t Tools) mediaOpts(limit time.Duration) toolrun.Options {
	o := t.opts(mediaOutput)
	o.Timeout = max(o.Timeout, limit/5+time.Minute)
	return o
}

// secondsArg writes d as seconds with three decimals, the way ffmpeg's -t and -ss take it.
func secondsArg(d time.Duration) string {
	ms := d.Milliseconds()
	return fmt.Sprintf("%d.%03d", ms/1000, ms%1000)
}
