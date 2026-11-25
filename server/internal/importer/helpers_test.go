// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package importer_test

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/syvoray/sfm/server/internal/apperr"
	"github.com/syvoray/sfm/server/internal/blob"
	"github.com/syvoray/sfm/server/internal/files"
	"github.com/syvoray/sfm/server/internal/importer"
	"github.com/syvoray/sfm/server/internal/jobs"
	"github.com/syvoray/sfm/server/internal/testutil/filestest"
)

type created struct {
	node     files.Node
	version  files.Version
	priority int
}

type env struct {
	w            *filestest.World
	q            *jobs.Queue
	im           *importer.Importer
	mu           sync.Mutex
	versions     []created
	afterVersion func(n int) // called with the number of versions created so far
}

// newEnv builds an importer over a files world; with running, a queue runs import jobs.
func newEnv(t *testing.T, running bool) *env {
	t.Helper()
	w := filestest.New(t)
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	q := jobs.New(w.Store, w.DSN, jobs.Options{PollInterval: 50 * time.Millisecond, BackoffBase: time.Millisecond,
		BackoffMax: 10 * time.Millisecond, Logger: log})
	e := &env{w: w, q: q, im: importer.New(w.Store, w.Files, w.Blobs, q, log)}
	w.Files.OnVersionCreated(func(ctx context.Context, _ pgx.Tx, n files.Node, v files.Version) error {
		e.mu.Lock()
		e.versions = append(e.versions, created{node: n, version: v, priority: jobs.PriorityFrom(ctx, -1)})
		count, after := len(e.versions), e.afterVersion
		e.mu.Unlock()
		if after != nil {
			after(count)
		}
		return nil
	})
	if running {
		e.im.Register(q)
		ctx, cancel := context.WithCancel(context.Background())
		done := make(chan error, 1)
		go func() { done <- q.Run(ctx) }()
		t.Cleanup(func() {
			cancel()
			if err := <-done; err != nil {
				t.Errorf("Run: %v", err)
			}
		})
	}
	return e
}

// tree writes the given files (slash-separated paths) under a new temporary directory.
func tree(t *testing.T, contents map[string]string) string {
	t.Helper()
	root := t.TempDir()
	for rel, body := range contents {
		p := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

// run starts an import and waits until the running queue finishes it.
func (e *env) run(t *testing.T, req importer.Request) importer.Status {
	t.Helper()
	id, err := e.im.Start(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	var s importer.Status
	deadline := time.Now().Add(30 * time.Second)
	for {
		if s, err = e.im.Status(context.Background(), id); err == nil && (s.State == "done" || s.State == "failed") {
			return s
		}
		if time.Now().After(deadline) {
			t.Fatalf("import did not finish: %+v, %v", s, err)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// paths returns the display path of every node the imports created, and how many distinct nodes.
// A version whose transaction was rolled back (an interrupted PutFile) was seen by the hook but
// left no node; it is skipped.
func (e *env) paths(t *testing.T) (map[string]bool, int) {
	t.Helper()
	e.mu.Lock()
	defer e.mu.Unlock()
	out, nodes := map[string]bool{}, map[uuid.UUID]bool{}
	for _, c := range e.versions {
		p, _, err := e.w.Files.Location(context.Background(), c.node.ID)
		if kind, _ := codeOf(err); kind == apperr.NotFound {
			continue
		}
		if err != nil {
			t.Fatal(err)
		}
		out[p], nodes[c.node.ID] = true, true
	}
	return out, len(nodes)
}

func codeOf(err error) (apperr.Kind, string) {
	var ae *apperr.Error
	if errors.As(err, &ae) {
		return ae.Kind, ae.Code
	}
	return "", ""
}

// renamed reports a path with the free name the "rename" policy gives ("a (2).txt").
func renamed(paths map[string]bool) bool {
	for p := range paths {
		if regexp.MustCompile(` \(\d+\)(\.[^/]*)?$`).MatchString(p) {
			return true
		}
	}
	return false
}

// losingStore loses the content of its first Put, as when a purge releases the same content
// between the importer's Put and its PutFile.
type losingStore struct {
	blob.Store
	lost atomic.Bool
}

func (s *losingStore) Put(ctx context.Context, r io.Reader) (string, int64, error) {
	sha, size, err := s.Store.Put(ctx, r)
	if err == nil && s.lost.CompareAndSwap(false, true) {
		err = s.Delete(ctx, sha)
	}
	return sha, size, err
}
