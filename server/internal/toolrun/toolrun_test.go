// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package toolrun_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/syvoray/sfm/server/internal/toolrun"
)

func sh(script string) []string { return []string{"-c", script} }

func TestRunReturnsStdout(t *testing.T) {
	out, err := toolrun.Run(context.Background(), "sh", sh("printf hello; printf noise >&2"), toolrun.Options{})
	if err != nil || string(out) != "hello" {
		t.Fatalf("out = %q, err = %v", out, err)
	}
}

func TestAvailable(t *testing.T) {
	if !toolrun.Available("sh") || toolrun.Available("sfm-no-such-program") {
		t.Error("Available disagrees with PATH")
	}
}

func TestRunMissingProgram(t *testing.T) {
	_, err := toolrun.Run(context.Background(), "sfm-no-such-program", nil, toolrun.Options{})
	if !errors.Is(err, toolrun.ErrNotInstalled) {
		t.Fatalf("err = %v, want ErrNotInstalled", err)
	}
}

func TestRunNonZeroExitCarriesStderr(t *testing.T) {
	_, err := toolrun.Run(context.Background(), "sh", sh("echo boom >&2; exit 3"), toolrun.Options{})
	var ee *toolrun.ExitError
	if !errors.As(err, &ee) {
		t.Fatalf("err = %v, want *ExitError", err)
	}
	if ee.Code != 3 || ee.TimedOut || !strings.Contains(ee.Stderr, "boom") || ee.Program != "sh" {
		t.Errorf("ExitError = %+v", ee)
	}
}

func TestRunKillsWholeProcessGroupOnTimeout(t *testing.T) {
	start := time.Now()
	_, err := toolrun.Run(context.Background(), "sh", sh("sleep 30 & sleep 30"), toolrun.Options{Timeout: 300 * time.Millisecond})
	var ee *toolrun.ExitError
	if !errors.As(err, &ee) || !ee.TimedOut {
		t.Fatalf("err = %v, want a timed-out *ExitError", err)
	}
	if elapsed := time.Since(start); elapsed > 3*time.Second {
		t.Errorf("returned after %v: the background child kept the pipe open, so the group was not killed", elapsed)
	}
}

func TestRunCapsOutput(t *testing.T) {
	start := time.Now()
	_, err := toolrun.Run(context.Background(), "sh", sh("while :; do echo aaaaaaaaaaaaaaaa; done"),
		toolrun.Options{MaxOutput: 1024, Timeout: 20 * time.Second})
	if !errors.Is(err, toolrun.ErrOutputTooLarge) {
		t.Fatalf("err = %v, want ErrOutputTooLarge", err)
	}
	if time.Since(start) > 3*time.Second {
		t.Errorf("took %v to stop a program that floods stdout", time.Since(start))
	}
}

func TestRunDoesNotLeakEnvironment(t *testing.T) {
	t.Setenv("SFM_SECRET_KEY", "hunter2-master-key")
	t.Setenv("SFM_DATABASE_URL", "postgres://sfm:hunter2@db/sfm")
	out, err := toolrun.Run(context.Background(), "env", nil, toolrun.Options{})
	if err != nil {
		t.Fatal(err)
	}
	if s := string(out); strings.Contains(s, "SFM_") || strings.Contains(s, "hunter2") {
		t.Errorf("child environment leaks server configuration:\n%s", s)
	}
	if !strings.Contains(string(out), "PATH=") || !strings.Contains(string(out), "LC_ALL=C.UTF-8") {
		t.Errorf("child environment lacks PATH or LC_ALL:\n%s", out)
	}
}

func TestRunStdinIsEmpty(t *testing.T) {
	out, err := toolrun.Run(context.Background(), "cat", nil, toolrun.Options{Timeout: 5 * time.Second})
	if err != nil || len(out) != 0 {
		t.Fatalf("out = %q, err = %v", out, err)
	}
}

func TestRunStopsWhenCallerCancels(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	go func() { time.Sleep(200 * time.Millisecond); cancel() }()
	start := time.Now()
	_, err := toolrun.Run(ctx, "sleep", []string{"30"}, toolrun.Options{})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want context.Canceled", err)
	}
	if time.Since(start) > 3*time.Second {
		t.Errorf("took %v", time.Since(start))
	}
}

func TestRunEnforcesMemoryLimit(t *testing.T) {
	if !toolrun.MemoryLimitSupported() {
		t.Skip("prlimit(1) is not available on this system")
	}
	script := `x=$(head -c 200000000 /dev/zero | tr '\0' a); echo ${#x}`
	out, err := toolrun.Run(context.Background(), "sh", sh(script), toolrun.Options{MemoryMB: 1024})
	if err != nil || strings.TrimSpace(string(out)) != "200000000" {
		t.Fatalf("with room: out = %q, err = %v", out, err)
	}
	_, err = toolrun.Run(context.Background(), "sh", sh(script), toolrun.Options{MemoryMB: 64})
	var ee *toolrun.ExitError
	if !errors.As(err, &ee) {
		t.Fatalf("err = %v, want the program to fail under a 64 MiB limit", err)
	}
}

// The address-space limit counts what glibc reserves for each thread's malloc arena (64 MiB), not
// what a program uses: a multithreaded ffmpeg under 2 GiB failed to start threads. Capping the
// arenas keeps the limit about real use.
func TestRunCapsMallocArenas(t *testing.T) {
	out, err := toolrun.Run(context.Background(), "env", nil, toolrun.Options{})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(out), "MALLOC_ARENA_MAX=2") {
		t.Errorf("child environment lacks MALLOC_ARENA_MAX=2:\n%s", out)
	}
}
