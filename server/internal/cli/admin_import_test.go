// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package cli

import (
	"context"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/syvoray/sfm/server/internal/testutil/filestest"
)

func TestAdminImportDetachPrintsTheID(t *testing.T) {
	w := filestest.New(t)
	env := worldEnv(t, w)
	src := t.TempDir()
	code, out, errs := run(t, context.Background(), env, "admin", "import", "--user", w.Email, "--detach", src)
	if code != 0 || !regexp.MustCompile(`^would import 0 files, 0 bytes\nimport [0-9a-f-]{36} queued: `+regexp.QuoteMeta(src)+` -> /\n$`).MatchString(out) {
		t.Errorf("code %d, stdout %q, stderr %q", code, out, errs)
	}
}

func TestAdminImportErrors(t *testing.T) {
	w := filestest.New(t)
	env := worldEnv(t, w)
	src := t.TempDir()
	missing := filepath.Join(src, "missing")
	cases := []struct {
		args   []string
		code   int
		stderr string
	}{
		{[]string{"admin", "import"}, 2, "Usage: sfm admin import <dir> --user <email>"},
		{[]string{"admin", "import", src}, 2, "Usage: sfm admin import <dir> --user <email>"},
		{[]string{"admin", "import", src, "--user", "nobody@example.test"}, 1, "sfm: user_not_found: no user with e-mail nobody@example.test\n"},
		{[]string{"admin", "import", missing, "--user", w.Email}, 1, "sfm: source_not_found: source directory " + missing + " does not exist\n"},
		{[]string{"admin", "import", missing, "--user", w.Email, "--dry-run"}, 1, "sfm: source_not_found: source directory " + missing + " does not exist\n"},
	}
	for _, c := range cases {
		code, _, errs := run(t, context.Background(), env, c.args...)
		if code != c.code || !strings.Contains(errs, c.stderr) {
			t.Errorf("%v: code %d, stderr %q", c.args, code, errs)
		}
	}
}

func TestAdminImportDryRunPrintsTheSummaryAndWritesNothing(t *testing.T) {
	w := filestest.New(t)
	env := worldEnv(t, w)
	src := t.TempDir()
	for name, body := range map[string]string{"notes.txt": "hello", "pic.png": "png", ".DS_Store": "x"} {
		if err := os.WriteFile(filepath.Join(src, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	code, out, errs := run(t, context.Background(), env, "admin", "import", src, "--user", w.Email, "--into", "/Imported", "--dry-run")
	if code != 0 || out != "would import 2 files, 8 bytes (document: 1, image: 1)\n" {
		t.Errorf("code %d, stdout %q, stderr %q", code, out, errs)
	}
	if n := scalar(t, w.DSN, "SELECT count(*) FROM imports"); n != 0 {
		t.Errorf("imports = %d; --dry-run must record nothing", n)
	}
	if n := scalar(t, w.DSN, "SELECT count(*) FROM nodes WHERE name = 'Imported'"); n != 0 {
		t.Error("--dry-run created the destination folder")
	}
}
