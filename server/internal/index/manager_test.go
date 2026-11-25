// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package index_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"maps"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/qdrant/go-client/qdrant"

	"github.com/syvoray/sfm/server/internal/ai"
	"github.com/syvoray/sfm/server/internal/config"
	"github.com/syvoray/sfm/server/internal/events"
	"github.com/syvoray/sfm/server/internal/fakeai"
	"github.com/syvoray/sfm/server/internal/index"
	"github.com/syvoray/sfm/server/internal/index/indextest"
	"github.com/syvoray/sfm/server/internal/jobs"
)

// swapAI wraps the fake AI service. It can report another embedding model (or none) and negate the
// vectors it returns, which is what a different model behind the same name looks like. It counts the
// texts it embeds.
type swapAI struct {
	index.AI
	mu      sync.Mutex
	model   *ai.EmbedModel
	noModel bool
	negate  bool
	texts   int
	subs    []func(ai.RoleStatus)
}

func (s *swapAI) EmbedModel(ctx context.Context) (ai.EmbedModel, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.noModel {
		return ai.EmbedModel{}, false
	}
	if s.model != nil {
		return *s.model, true
	}
	return s.AI.EmbedModel(ctx)
}

func (s *swapAI) Embed(ctx context.Context, _ uuid.UUID, kind ai.EmbedKind, texts []string, bg bool) ([][]float32, error) {
	inner, _ := s.AI.EmbedModel(ctx) // the fake knows only its own model id
	vs, err := s.AI.Embed(ctx, inner.ID, kind, texts, bg)
	s.mu.Lock()
	negate := s.negate
	s.texts += len(texts)
	s.mu.Unlock()
	for _, v := range vs {
		for i := range v {
			if negate {
				v[i] = -v[i]
			}
		}
	}
	return vs, err
}

func (s *swapAI) Subscribe(fn func(ai.RoleStatus)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.subs = append(s.subs, fn)
}

func (s *swapAI) embedded() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.texts
}

func (s *swapAI) set(f func(*swapAI)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	f(s)
}

type recorder struct {
	mu     sync.Mutex
	events []events.Event
}

func (r *recorder) Publish(e events.Event) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.events = append(r.events, e)
}

type fakeQueue struct {
	mu       sync.Mutex
	kinds    []string
	loops    map[string]time.Duration
	enqueued []jobs.EnqueueParams
}

func (q *fakeQueue) Register(kind string, _ jobs.Handler, _ jobs.KindOptions) {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.kinds = append(q.kinds, kind)
}
func (q *fakeQueue) Enqueue(_ context.Context, p jobs.EnqueueParams) (uuid.UUID, error) {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.enqueued = append(q.enqueued, p)
	return uuid.New(), nil
}
func (q *fakeQueue) Every(name string, interval time.Duration, _ func(context.Context) error) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.loops == nil {
		q.loops = map[string]time.Duration{}
	}
	q.loops[name] = interval
}

func newManager(t *testing.T) (*indextest.Env, *swapAI, *index.Manager) {
	t.Helper()
	e := indextest.NewEnv(t)
	svc, _ := fakeai.NewService(t, e.Store)
	sa := &swapAI{AI: svc}
	m := index.NewManager(index.Deps{Store: e.Store, Qdrant: e.Qdrant, AI: sa, Source: e.Source, Changes: e.Changes,
		Events: &recorder{}, Logger: slog.New(slog.NewTextHandler(io.Discard, nil))}, index.Config{Prefix: e.Prefix})
	return e, sa, m
}

func TestEnsureActiveCreatesTheFirstTarget(t *testing.T) {
	ctx := context.Background()
	e, sa, m := newManager(t)
	tg, err := m.EnsureActive(ctx)
	if err != nil {
		t.Fatal(err)
	}
	em, _ := sa.EmbedModel(ctx)
	if tg.State != index.StateActive || tg.Model != index.ModelOf(em) || tg.Filled || tg.Fingerprint != index.Fingerprint(index.ModelOf(em)) {
		t.Errorf("first target = %+v", tg)
	}
	files, chunks := index.Aliases(e.Prefix)
	aliases, _ := e.Qdrant.ListAliases(ctx)
	got := map[string]string{}
	for _, a := range aliases {
		got[a.GetAliasName()] = a.GetCollectionName()
	}
	if got[files] != tg.FilesCollection || got[chunks] != tg.ChunksCollection {
		t.Errorf("aliases = %v", got)
	}
	raw, _ := e.Store.Queries().GetIndexTargetCanary(ctx, tg.ID)
	var canary [][]float32
	if err := json.Unmarshal(raw, &canary); err != nil || len(canary) != len(index.CanaryPhrases) || len(canary[0]) != em.Dimension {
		t.Errorf("canary = %d vectors, %v", len(canary), err)
	}
	if again, err := m.EnsureActive(ctx); err != nil || again.ID != tg.ID {
		t.Errorf("second EnsureActive = %v, %v; want the same target", again.ID, err)
	}
	if n := sa.embedded(); n != len(index.CanaryPhrases) {
		t.Errorf("%d texts embedded; the first target embeds the canary phrases once", n)
	}
}

func TestEnsureActiveWithoutModelIsSparseOnly(t *testing.T) {
	_, sa, m := newManager(t)
	sa.set(func(s *swapAI) { s.noModel = true })
	tg, err := m.EnsureActive(context.Background())
	if err != nil || tg.HasModel() || tg.Fingerprint != index.Fingerprint(index.Model{}) {
		t.Errorf("target without a model = %+v, %v", tg, err)
	}
}

func TestCanaryAdoptsTheSameModelOnAnotherRuntime(t *testing.T) {
	ctx := context.Background()
	_, sa, m := newManager(t)
	tg, _ := m.EnsureActive(ctx)
	moved, _ := sa.EmbedModel(ctx)
	moved.ID = uuid.New() // same family, dimension and format: another runtime
	sa.set(func(s *swapAI) { s.model = &moved })
	if err := m.CheckCanary(ctx); err != nil {
		t.Fatal(err)
	}
	ts, _ := m.Catalog().List(ctx)
	if ts[0].ID != tg.ID || ts[0].Model.ID != moved.ID || ts[0].DenseBlocked {
		t.Errorf("after the move: %+v", ts[0])
	}
}

func TestCanaryMismatchBlocksDenseWrites(t *testing.T) {
	ctx := context.Background()
	_, sa, m := newManager(t)
	tg, _ := m.EnsureActive(ctx)
	impostor, _ := sa.EmbedModel(ctx)
	impostor.ID = uuid.New()
	sa.set(func(s *swapAI) { s.model, s.negate = &impostor, true })
	if err := m.CheckCanary(ctx); err != nil {
		t.Fatal(err)
	}
	ts, _ := m.Catalog().List(ctx)
	if !ts[0].DenseBlocked || ts[0].Model.ID != tg.Model.ID {
		t.Errorf("a different model behind the same name must block dense writes and keep the old id: %+v", ts[0])
	}
}

func TestCanaryMatches(t *testing.T) {
	a := [][]float32{{1, 0, 0}, {0, 1, 0}}
	near := [][]float32{{0.999, 0.03, 0}, {0.02, 1, 0.01}}
	if !index.CanaryMatches(a, a) || !index.CanaryMatches(a, near) {
		t.Error("identical or nearly identical vectors must match")
	}
	for name, got := range map[string][][]float32{
		"orthogonal": {{0, 0, 1}, {0, 1, 0}},
		"fewer":      {{1, 0, 0}},
		"other size": {{1, 0}, {0, 1}},
	} {
		if index.CanaryMatches(a, got) {
			t.Errorf("%s vectors must not match", name)
		}
	}
}

func TestStartRegistersJobsAndLoops(t *testing.T) {
	ctx := context.Background()
	_, sa, m := newManager(t)
	q := &fakeQueue{}
	if err := m.Start(ctx, q); err != nil {
		t.Fatal(err)
	}
	slices.Sort(q.kinds)
	if !slices.Equal(q.kinds, []string{index.JobBackfill, index.JobReindex}) { // "index_backfill" < "reindex"
		t.Errorf("job kinds = %v", q.kinds)
	}
	want := map[string]time.Duration{"index_sync": time.Second, "index_maintain": 10 * time.Second, "index_verify": 10 * time.Minute}
	if !maps.Equal(q.loops, want) {
		t.Errorf("loops = %v", q.loops)
	}
	if len(q.enqueued) != 1 || q.enqueued[0].Kind != index.JobReindex {
		t.Errorf("enqueued = %+v; the new active target must be filled", q.enqueued)
	}
	if len(sa.subs) != 1 {
		t.Errorf("Start must subscribe to the AI layer once, got %d", len(sa.subs))
	}
}

// handlerQueue keeps the handlers registered on it.
type handlerQueue struct {
	fakeQueue
	handlers map[string]jobs.Handler
}

func (q *handlerQueue) Register(kind string, h jobs.Handler, o jobs.KindOptions) {
	q.fakeQueue.Register(kind, h, o)
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.handlers == nil {
		q.handlers = map[string]jobs.Handler{}
	}
	q.handlers[kind] = h
}

func targetJob(t *testing.T, kind string, id uuid.UUID) jobs.Job {
	t.Helper()
	payload, _ := json.Marshal(map[string]string{"target_id": id.String()})
	return jobs.Job{ID: uuid.New(), Kind: kind, Payload: payload, Attempt: 1}
}

// The reindex job fills the target from Postgres; the backfill job then embeds it, and parks
// while the embedding model is down.
func TestJobsFillThenEmbedAndParkWhileTheModelIsDown(t *testing.T) {
	ctx := context.Background()
	e := indextest.NewEnv(t)
	svc, fake := fakeai.NewService(t, e.Store)
	m := index.NewManager(index.Deps{Store: e.Store, Qdrant: e.Qdrant, AI: svc, Source: e.Source, Changes: e.Changes,
		Events: &recorder{}, Logger: slog.New(slog.NewTextHandler(io.Discard, nil))}, index.Config{Prefix: e.Prefix})
	for i := 0; i < 3; i++ {
		e.AddFile(t, uuid.Nil, "f"+string(rune('a'+i))+".txt", "texto")
	}
	q := &handlerQueue{}
	if err := m.Start(ctx, q); err != nil {
		t.Fatal(err)
	}
	tg, err := m.EnsureActive(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err := q.handlers[index.JobReindex](ctx, targetJob(t, index.JobReindex, tg.ID)); err != nil {
		t.Fatal(err)
	}
	ts, _ := m.Catalog().List(ctx)
	if !ts[0].Filled {
		t.Fatalf("the reindex job must fill the target: %+v", ts[0])
	}
	backfills := 0
	for _, p := range q.enqueued {
		if p.Kind == index.JobBackfill && p.UniqueKey == tg.ID.String() {
			backfills++
		}
	}
	if backfills == 0 {
		t.Error("the fill left dense work but enqueued no backfill")
	}
	fake.Down(ai.RoleEmbed, true)
	err = q.handlers[index.JobBackfill](ctx, targetJob(t, index.JobBackfill, tg.ID))
	if err == nil || !strings.HasPrefix(err.Error(), "parked: ") {
		t.Errorf("backfill with the model down = %v, want the job parked", err)
	}
}

// Points the backfill put behind the rest are not work: maintenance does not ask for a backfill
// of a target that has nothing else to embed.
func TestMaintainAsksForNoBackfillOfDeferredPoints(t *testing.T) {
	ctx := context.Background()
	e, _, m := newManager(t)
	q := &handlerQueue{}
	if err := m.Start(ctx, q); err != nil {
		t.Fatal(err)
	}
	tg, err := m.EnsureActive(ctx)
	if err != nil {
		t.Fatal(err)
	}
	d := e.AddFile(t, uuid.Nil, "quebrado.txt", "texto")
	if err := q.handlers[index.JobReindex](ctx, targetJob(t, index.JobReindex, tg.ID)); err != nil {
		t.Fatal(err)
	}
	e.Source.FailFor(d.NodeID, errors.New("pipeline: decode the probe artifact"))
	if err := q.handlers[index.JobBackfill](ctx, targetJob(t, index.JobBackfill, tg.ID)); err != nil {
		t.Fatal(err)
	}
	q.mu.Lock()
	q.enqueued = nil
	q.mu.Unlock()
	if err := m.Maintain(ctx); err != nil {
		t.Fatal(err)
	}
	q.mu.Lock()
	defer q.mu.Unlock()
	for _, p := range q.enqueued {
		if p.Kind == index.JobBackfill {
			t.Errorf("a backfill was asked for, with only a deferred point left: %+v", p)
		}
	}
}

// loopQueue keeps the loops registered on it.
type loopQueue struct {
	handlerQueue
	fns map[string]func(context.Context) error
}

func (q *loopQueue) Every(name string, interval time.Duration, fn func(context.Context) error) {
	q.handlerQueue.Every(name, interval, fn)
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.fns == nil {
		q.fns = map[string]func(context.Context) error{}
	}
	q.fns[name] = fn
}

// The queue runs its periodic tasks one at a time: while Qdrant does not answer, the index loops
// skip their ticks at once instead of holding the queue on calls that cannot succeed.
func TestLoopsStayOffAQdrantThatDoesNotAnswer(t *testing.T) {
	ctx := context.Background()
	e := indextest.NewEnv(t)
	svc, _ := fakeai.NewService(t, e.Store)
	dead, err := qdrant.NewClient(&qdrant.Config{Host: "127.0.0.1", Port: 1, SkipCompatibilityCheck: true})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = dead.Close() }()
	m := index.NewManager(index.Deps{Store: e.Store, Qdrant: dead, AI: svc, Source: e.Source, Changes: e.Changes,
		Logger: slog.New(slog.NewTextHandler(io.Discard, nil))}, index.Config{Prefix: e.Prefix})
	q := &loopQueue{}
	if err := m.Start(ctx, q); err != nil {
		t.Fatalf("Start with Qdrant down: %v", err)
	}
	for _, loop := range []string{"index_maintain", "index_sync", "index_verify"} {
		start := time.Now()
		if err := q.fns[loop](ctx); err != nil || time.Since(start) > time.Second {
			t.Errorf("%s with Qdrant down: %v after %v; want the tick skipped", loop, err, time.Since(start))
		}
	}
}

// Status answers quickly when Qdrant does not: the admin page and the binding preview read it, and
// a call to a host that does not resolve takes about 20 s to fail.
func TestStatusDoesNotWaitForQdrant(t *testing.T) {
	ctx := context.Background()
	e, sa, m := newManager(t)
	if _, err := m.EnsureActive(ctx); err != nil {
		t.Fatal(err)
	}
	away, err := index.Dial(config.Config{QdrantHost: "sfm-qdrant.invalid", QdrantPort: 6334}, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = away.Close() }()
	far := index.NewManager(index.Deps{Store: e.Store, Qdrant: away, AI: sa, Source: e.Source, Changes: e.Changes,
		Logger: slog.New(slog.DiscardHandler)}, index.Config{Prefix: e.Prefix})
	start := time.Now()
	st, err := far.Status(ctx)
	if err != nil || st.State != "unavailable" {
		t.Errorf("Status = %q, %v; want unavailable", st.State, err)
	}
	if d := time.Since(start); d > 6*time.Second {
		t.Errorf("Status took %v", d)
	}
}
