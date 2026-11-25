// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package search

import (
	"context"
	"errors"
	"net"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/qdrant/go-client/qdrant"

	"github.com/syvoray/sfm/server/internal/ai"
	"github.com/syvoray/sfm/server/internal/apperr"
	"github.com/syvoray/sfm/server/internal/auth"
	"github.com/syvoray/sfm/server/internal/files"
	"github.com/syvoray/sfm/server/internal/index"
)

// silentQdrant is a Qdrant client whose server accepts connections and never answers: gRPC waits
// for the handshake until its own connection timeout (20 s), as with a host that drops packets.
func silentQdrant(t *testing.T) *qdrant.Client {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	var conns []net.Conn
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			mu.Lock()
			conns = append(conns, c)
			mu.Unlock()
		}
	}()
	c, err := qdrant.NewClient(&qdrant.Config{Host: "127.0.0.1", Port: l.Addr().(*net.TCPAddr).Port, SkipCompatibilityCheck: true})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = c.Close()
		_ = l.Close()
		mu.Lock()
		defer mu.Unlock()
		for _, conn := range conns {
			_ = conn.Close()
		}
	})
	return c
}

// sparseView is an index with a sparse-only active target: no query is embedded.
type sparseView struct{}

func (sparseView) View(context.Context, bool) (index.View, error) {
	return index.View{Ready: true, FilesAlias: "t_files", ChunksAlias: "t_chunks"}, nil
}

// quietAI has no query understanding and no reranker limit; nothing else is called before Qdrant.
type quietAI struct{ AI }

func (quietAI) QueryUnderstandingEnabled() bool   { return false }
func (quietAI) Limits(ai.Role) (ai.Limits, bool)  { return ai.Limits{}, false }
func (quietAI) Status(role ai.Role) ai.RoleStatus { return ai.RoleStatus{Role: role} }
func (quietAI) Embed(context.Context, uuid.UUID, ai.EmbedKind, []string, bool) ([][]float32, error) {
	return nil, errors.New("not bound")
}

// oneSpace lets every user read one space and every file in it.
type oneSpace struct{ Files }

func (oneSpace) AccessibleSpaces(context.Context, uuid.UUID) ([]uuid.UUID, error) {
	return []uuid.UUID{uuid.New()}, nil
}

func (oneSpace) Authorize(_ context.Context, _ auth.Principal, id uuid.UUID, _ files.Access) (files.Node, error) {
	return files.Node{ID: id, Kind: files.KindFile}, nil
}

// A Qdrant that does not answer makes search and similar files answer 503 index_unavailable once
// the Qdrant deadline passes, not after gRPC's own connection timeout; a request whose context ends
// sooner ends sooner.
func TestQdrantCallsHaveADeadline(t *testing.T) {
	s := New(Deps{Qdrant: silentQdrant(t), Index: sparseView{}, AI: quietAI{}, Files: oneSpace{}}, Options{})
	s.qdrantTimeout = 200 * time.Millisecond
	user := auth.Principal{UserID: uuid.New(), Role: auth.RoleUser}
	calls := map[string]func(context.Context) error{
		"search": func(ctx context.Context) error {
			_, err := s.Search(ctx, user, Request{Query: "contrato de aluguel"})
			return err
		},
		"similar": func(ctx context.Context) error {
			_, err := s.Similar(ctx, user, uuid.New(), 10)
			return err
		},
	}
	for name, call := range calls {
		start := time.Now()
		err := call(context.Background())
		var ae *apperr.Error
		if took := time.Since(start); !errors.As(err, &ae) || ae.Code != "index_unavailable" || took > 5*time.Second {
			t.Errorf("%s: %v after %v; want 503 index_unavailable once the 200 ms deadline passes", name, err, took)
		}
	}
	s.qdrantTimeout = time.Minute
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	start := time.Now()
	if err := calls["search"](ctx); err == nil || time.Since(start) > 5*time.Second {
		t.Errorf("search with a 200 ms request: %v after %v; the request's own deadline must win", err, time.Since(start))
	}
}
