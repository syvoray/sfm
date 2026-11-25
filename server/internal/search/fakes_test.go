// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package search_test

import (
	"context"
	"io"
	"log/slog"
	"net"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/google/uuid"
	"github.com/qdrant/go-client/qdrant"
	"google.golang.org/grpc"

	"github.com/syvoray/sfm/server/internal/ai"
	"github.com/syvoray/sfm/server/internal/apperr"
	"github.com/syvoray/sfm/server/internal/auth"
	"github.com/syvoray/sfm/server/internal/files"
	"github.com/syvoray/sfm/server/internal/index"
	"github.com/syvoray/sfm/server/internal/index/indextest"
	"github.com/syvoray/sfm/server/internal/search"
	"github.com/syvoray/sfm/server/internal/testutil/qdranttest"
)

// fakeFiles grants each user some spaces; Hydrate returns a view per readable, visible node.
type fakeFiles struct {
	mu     sync.Mutex
	spaces map[uuid.UUID][]uuid.UUID // user -> spaces
	nodes  map[uuid.UUID]uuid.UUID   // node -> space
	hidden map[uuid.UUID]bool        // nodes Hydrate drops (gone, or no longer readable)
	tags   []string
	open   bool // Hydrate returns every known node, readable or not: only the index's filter guards
}

func (f *fakeFiles) AccessibleSpaces(_ context.Context, user uuid.UUID) ([]uuid.UUID, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.spaces[user], nil
}

func (f *fakeFiles) Authorize(_ context.Context, p auth.Principal, id uuid.UUID, _ files.Access) (files.Node, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if sp, ok := f.nodes[id]; ok && slices.Contains(f.spaces[p.UserID], sp) && !f.hidden[id] {
		return files.Node{ID: id, SpaceID: sp, Kind: files.KindFile}, nil
	}
	return files.Node{}, apperr.New(apperr.NotFound, "not_found", "no such file")
}

func (f *fakeFiles) TopTags(context.Context, uuid.UUID, int) ([]string, error) { return f.tags, nil }

func (f *fakeFiles) Hydrate(_ context.Context, p auth.Principal, ids []uuid.UUID) ([]files.FileView, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []files.FileView
	for _, id := range ids {
		if sp, ok := f.nodes[id]; ok && (f.open || slices.Contains(f.spaces[p.UserID], sp)) && !f.hidden[id] {
			out = append(out, files.FileView{ID: id})
		}
	}
	return out, nil
}

// world is a corpus, the search service over it and one user who reads the corpus's first space.
type world struct {
	*indextest.Corpus
	files *fakeFiles
	user  auth.Principal
	svc   *search.Service
}

func newWorld(t *testing.T, opts search.Options) *world {
	t.Helper()
	c := indextest.NewCorpus(t)
	user := auth.Principal{UserID: uuid.New(), Role: auth.RoleUser}
	ff := &fakeFiles{spaces: map[uuid.UUID][]uuid.UUID{user.UserID: {c.Space}}, nodes: map[uuid.UUID]uuid.UUID{}, hidden: map[uuid.UUID]bool{}}
	w := &world{Corpus: c, files: ff, user: user}
	w.svc = w.service(opts, c.Qdrant)
	return w
}

func (w *world) service(opts search.Options, qc *qdrant.Client) *search.Service {
	return search.New(search.Deps{Qdrant: qc, Index: index.NewCatalog(w.Store.Queries(), w.Prefix, nil), AI: w.AI,
		Files: w.files, Queries: w.Store.Queries(), Logger: slog.New(slog.NewTextHandler(io.Discard, nil))}, opts)
}

func (w *world) add(t *testing.T, f indextest.CorpusFile) uuid.UUID {
	t.Helper()
	d := w.Add(t, f)
	w.files.mu.Lock()
	w.files.nodes[d.NodeID] = d.SpaceID
	w.files.mu.Unlock()
	return d.NodeID
}

func ids(hits []search.Hit) []uuid.UUID {
	var out []uuid.UUID
	for _, h := range hits {
		out = append(out, h.NodeID)
	}
	return out
}

func hasCode(ds []search.Degraded, code string) bool {
	return slices.ContainsFunc(ds, func(d search.Degraded) bool { return d.Code == code })
}

// embedRecorder is the AI layer recording every text the search embeds.
type embedRecorder struct {
	search.AI
	mu    sync.Mutex
	texts []string
}

func (r *embedRecorder) Embed(ctx context.Context, model uuid.UUID, kind ai.EmbedKind, texts []string, background bool) ([][]float32, error) {
	r.mu.Lock()
	r.texts = append(r.texts, texts...)
	r.mu.Unlock()
	return r.AI.Embed(ctx, model, kind, texts, background)
}

// embedded is what was embedded so far.
func (r *embedRecorder) embedded() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Clone(r.texts)
}

// countingQdrant is a client of the test Qdrant that counts the Query calls made through it.
func countingQdrant(t *testing.T) (*qdrant.Client, *atomic.Int32) {
	t.Helper()
	host, portText, err := net.SplitHostPort(qdranttest.Addr(t))
	if err != nil {
		t.Fatal(err)
	}
	port, err := strconv.Atoi(portText)
	if err != nil {
		t.Fatal(err)
	}
	var queries atomic.Int32
	count := func(ctx context.Context, method string, req, reply any, cc *grpc.ClientConn, invoker grpc.UnaryInvoker, opts ...grpc.CallOption) error {
		if strings.HasSuffix(method, "/Query") {
			queries.Add(1)
		}
		return invoker(ctx, method, req, reply, cc, opts...)
	}
	c, err := qdrant.NewClient(&qdrant.Config{Host: host, Port: port, SkipCompatibilityCheck: true,
		GrpcOptions: []grpc.DialOption{grpc.WithChainUnaryInterceptor(count)}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Close() })
	return c, &queries
}
