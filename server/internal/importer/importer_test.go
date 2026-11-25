// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package importer_test

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/syvoray/sfm/server/internal/apperr"
	"github.com/syvoray/sfm/server/internal/importer"
	"github.com/syvoray/sfm/server/internal/jobs"
)

func TestStartValidates(t *testing.T) {
	e := newEnv(t, false)
	src := tree(t, map[string]string{"a.txt": "a"})
	cases := []struct {
		req  importer.Request
		kind apperr.Kind
		code string
	}{
		{importer.Request{SourceDir: filepath.Join(src, "missing"), UserEmail: e.w.Email}, apperr.Invalid, "source_not_found"},
		{importer.Request{SourceDir: filepath.Join(src, "a.txt"), UserEmail: e.w.Email}, apperr.Invalid, "source_not_directory"},
		{importer.Request{SourceDir: src, UserEmail: "nobody@example.test"}, apperr.Invalid, "user_not_found"},
		{importer.Request{SourceDir: src, UserEmail: e.w.Email, Into: "/a/../b"}, apperr.Invalid, "invalid_destination"},
	}
	for _, c := range cases {
		_, err := e.im.Start(context.Background(), c.req)
		if kind, code := codeOf(err); kind != c.kind || code != c.code {
			t.Errorf("%+v: got %s/%s (%v), want %s/%s", c.req, kind, code, err, c.kind, c.code)
		}
	}
}

func TestStartQueuesABackfillJob(t *testing.T) {
	e := newEnv(t, false)
	ctx := context.Background()
	src := tree(t, map[string]string{"a.txt": "a"})
	id, err := e.im.Start(ctx, importer.Request{SourceDir: src, UserEmail: strings.ToUpper(e.w.Email), Into: "Imported//2024/"})
	if err != nil {
		t.Fatal(err)
	}
	s, err := e.im.Status(ctx, id)
	if err != nil || s.State != "queued" || s.DestPath != "/Imported/2024" || s.SourceDir != src {
		t.Errorf("status = %+v, %v", s, err)
	}
	var prio int32
	var payload []byte
	c, _ := pgx.Connect(ctx, e.w.DSN)
	defer func() { _ = c.Close(ctx) }()
	if err := c.QueryRow(ctx, "SELECT priority, payload FROM jobs WHERE kind = 'import'").Scan(&prio, &payload); err != nil {
		t.Fatal(err)
	}
	var p struct {
		ImportID uuid.UUID `json:"import_id"`
	}
	if err := json.Unmarshal(payload, &p); err != nil || prio != jobs.PriorityBackfill || p.ImportID != id {
		t.Errorf("job priority %d, payload %s", prio, payload)
	}
}

func TestStartRefusesTheSameImportTwice(t *testing.T) {
	e := newEnv(t, false)
	src := tree(t, map[string]string{"a.txt": "a"})
	req := importer.Request{SourceDir: src, UserEmail: e.w.Email, Into: "/Imported"}
	if _, err := e.im.Start(context.Background(), req); err != nil {
		t.Fatal(err)
	}
	if _, code := codeOf(func() error { _, err := e.im.Start(context.Background(), req); return err }()); code != "import_in_progress" {
		t.Errorf("second Start: code %q", code)
	}
	req.Into = "/Elsewhere"
	if _, err := e.im.Start(context.Background(), req); err != nil {
		t.Errorf("another destination must be allowed: %v", err)
	}
}
