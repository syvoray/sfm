// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

// Package toolrun runs external programs (ffmpeg, poppler) as separate, bounded processes: never
// through a shell, with a time limit, a cap on their output, a memory limit where the system
// offers one, a minimal environment and a process group of their own (spec §16).
package toolrun

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"sync"
	"time"
)

// Options bound one run of an external program (spec §16).
type Options struct {
	Timeout   time.Duration // default 30s
	MaxOutput int64         // bytes of stdout kept; default 4 MiB; more is an error
	MemoryMB  int           // address-space limit through prlimit(1) when it exists; default 2048; negative disables
	Dir       string        // working directory; default os.TempDir()
}

var (
	ErrNotInstalled   = errors.New("toolrun: program not installed")
	ErrOutputTooLarge = errors.New("toolrun: output too large")
)

const (
	defaultTimeout   = 30 * time.Second
	defaultMaxOutput = 4 << 20
	defaultMemoryMB  = 2048
	stderrTail       = 2 << 10
	// waitDelay is how long Wait waits for the pipes after the process group was killed.
	waitDelay = 5 * time.Second
)

// ExitError reports a program that failed or ran out of time. Stderr keeps the last 2 KiB.
type ExitError struct {
	Program  string
	Code     int // -1 when killed
	TimedOut bool
	Stderr   string
}

func (e *ExitError) Error() string {
	if e.TimedOut {
		return "toolrun: " + e.Program + " timed out"
	}
	return fmt.Sprintf("toolrun: %s exited with code %d: %s", e.Program, e.Code, e.Stderr)
}

// Available reports whether program is on PATH.
func Available(program string) bool {
	_, err := exec.LookPath(program)
	return err == nil
}

// MemoryLimitSupported reports whether Run can bound memory (prlimit(1) from util-linux).
func MemoryLimitSupported() bool { return Available("prlimit") }

// Run executes program with args, never through a shell, with an empty stdin, the environment
// reduced to PATH, HOME, TMPDIR, LANG=C.UTF-8, LC_ALL=C.UTF-8 and MALLOC_ARENA_MAX=2, and its own process group,
// which is killed as a whole on timeout or cancellation. It returns stdout. A cancelled ctx
// gives ctx.Err().
func Run(ctx context.Context, program string, args []string, opts Options) ([]byte, error) {
	if opts.Timeout <= 0 {
		opts.Timeout = defaultTimeout
	}
	if opts.MaxOutput <= 0 {
		opts.MaxOutput = defaultMaxOutput
	}
	if opts.MemoryMB == 0 {
		opts.MemoryMB = defaultMemoryMB
	}
	if opts.Dir == "" {
		opts.Dir = os.TempDir()
	}
	path, err := exec.LookPath(program)
	if err != nil {
		return nil, fmt.Errorf("%w: %s", ErrNotInstalled, program)
	}
	name, argv := path, args
	if opts.MemoryMB > 0 && MemoryLimitSupported() {
		prlimit, _ := exec.LookPath("prlimit")
		name = prlimit
		argv = append([]string{fmt.Sprintf("--as=%d", int64(opts.MemoryMB)<<20), "--", path}, args...)
	}

	// Too much output cancels the run with its own cause, told apart from the caller's cancel.
	outCtx, cancelOut := context.WithCancelCause(ctx)
	defer cancelOut(nil)
	runCtx, cancel := context.WithTimeout(outCtx, opts.Timeout)
	defer cancel()

	cmd := exec.CommandContext(runCtx, name, argv...)
	cmd.Dir = opts.Dir
	cmd.Env = minimalEnv()
	cmd.Stdin = nil // the null device
	stdout := &cappedBuffer{max: opts.MaxOutput, overflow: func() { cancelOut(ErrOutputTooLarge) }}
	stderr := &tailBuffer{max: stderrTail}
	cmd.Stdout, cmd.Stderr = stdout, stderr
	ownProcessGroup(cmd)
	cmd.WaitDelay = waitDelay
	err = cmd.Run()

	switch {
	case stdout.overflowed():
		return nil, ErrOutputTooLarge
	case ctx.Err() != nil:
		return nil, ctx.Err()
	case errors.Is(runCtx.Err(), context.DeadlineExceeded):
		return nil, &ExitError{Program: program, Code: -1, TimedOut: true, Stderr: stderr.String()}
	case err != nil:
		var ee *exec.ExitError
		if errors.As(err, &ee) {
			return nil, &ExitError{Program: program, Code: ee.ExitCode(), Stderr: stderr.String()}
		}
		return nil, fmt.Errorf("toolrun: %s: %w", program, err)
	}
	return stdout.bytes(), nil
}

// minimalEnv is all a child gets: no SFM_* configuration, no secrets. MALLOC_ARENA_MAX caps
// glibc's per-thread malloc arenas, each of which reserves 64 MiB of address space: under the
// prlimit --as limit, a multithreaded ffmpeg otherwise fails to start threads it would never
// fill. Other C libraries ignore it.
func minimalEnv() []string {
	env := []string{"LANG=C.UTF-8", "LC_ALL=C.UTF-8", "MALLOC_ARENA_MAX=2"}
	for _, k := range []string{"PATH", "HOME", "TMPDIR"} {
		if v, ok := os.LookupEnv(k); ok {
			env = append(env, k+"="+v)
		}
	}
	return env
}

// cappedBuffer keeps up to max bytes and calls overflow once when more arrive.
type cappedBuffer struct {
	mu       sync.Mutex
	buf      bytes.Buffer
	max      int64
	overflow func()
	over     bool
}

func (c *cappedBuffer) Write(p []byte) (int, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.over {
		return len(p), nil
	}
	if int64(c.buf.Len()+len(p)) > c.max {
		c.over = true
		c.overflow()
		return len(p), nil
	}
	return c.buf.Write(p)
}

func (c *cappedBuffer) overflowed() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.over
}

func (c *cappedBuffer) bytes() []byte {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.buf.Bytes()
}

// tailBuffer keeps the last max bytes written to it.
type tailBuffer struct {
	mu  sync.Mutex
	buf []byte
	max int
}

func (t *tailBuffer) Write(p []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.buf = append(t.buf, p...)
	if over := len(t.buf) - t.max; over > 0 {
		t.buf = append(t.buf[:0], t.buf[over:]...)
	}
	return len(p), nil
}

func (t *tailBuffer) String() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return string(t.buf)
}
