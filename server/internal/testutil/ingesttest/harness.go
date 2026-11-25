// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package ingesttest

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/syvoray/sfm/server/internal/ai"
	"github.com/syvoray/sfm/server/internal/analysis"
	"github.com/syvoray/sfm/server/internal/extract"
	"github.com/syvoray/sfm/server/internal/files"
	"github.com/syvoray/sfm/server/internal/jobs"
	"github.com/syvoray/sfm/server/internal/notes"
	"github.com/syvoray/sfm/server/internal/pipeline"
)

// Queue records every EnqueueParams; with Inner set it also passes each call on.
type Queue struct {
	Inner pipeline.Enqueuer
	mu    sync.Mutex
	calls []jobs.EnqueueParams
}

func (q *Queue) Enqueue(ctx context.Context, p jobs.EnqueueParams) (uuid.UUID, error) {
	q.record(p)
	if q.Inner != nil {
		return q.Inner.Enqueue(ctx, p)
	}
	return uuid.New(), nil
}

func (q *Queue) EnqueueTx(ctx context.Context, tx pgx.Tx, p jobs.EnqueueParams) (uuid.UUID, error) {
	q.record(p)
	if q.Inner != nil {
		return q.Inner.EnqueueTx(ctx, tx, p)
	}
	return uuid.New(), nil
}

func (q *Queue) record(p jobs.EnqueueParams) {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.calls = append(q.calls, p)
}

// Calls returns the recorded calls, oldest first.
func (q *Queue) Calls() []jobs.EnqueueParams {
	q.mu.Lock()
	defer q.mu.Unlock()
	return slices.Clone(q.calls)
}

// Kinds returns the kind of every recorded call, oldest first.
func (q *Queue) Kinds() []string {
	var out []string
	for _, c := range q.Calls() {
		out = append(out, c.Kind)
	}
	return out
}

// Last returns the latest call of kind.
func (q *Queue) Last(kind string) (jobs.EnqueueParams, bool) {
	calls := q.Calls()
	for i := len(calls) - 1; i >= 0; i-- {
		if calls[i].Kind == kind {
			return calls[i], true
		}
	}
	return jobs.EnqueueParams{}, false
}

// Reset forgets the recorded calls.
func (q *Queue) Reset() {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.calls = nil
}

// AI wraps the fakeai-backed service: it records every call, can replace what Limits and Status
// report per role, can fail chosen calls before they reach the model, and can rewrite the request
// that reaches fakeai (Script: a text part "FAKE:<name>" picks a scripted reply) without changing
// the recorded one.
type AI struct {
	Inner          *ai.Service
	Limit          map[ai.Role]ai.Limits
	State          map[ai.Role]ai.RoleStatus
	FailChat       func(n int, role ai.Role, req ai.ChatRequest) error  // n counts chat calls from 1
	FailTranscribe func(n int) error                                    // n counts transcriptions from 1
	Script         func(n int, role ai.Role, req ai.ChatRequest) string // "" sends the request as it is

	mu          sync.Mutex
	chats       []ChatCall
	transcribed []string
	hints       []string
}

type ChatCall struct {
	Role ai.Role
	Req  ai.ChatRequest
	Err  error
}

func (a *AI) Chat(ctx context.Context, role ai.Role, req ai.ChatRequest) (ai.ChatResponse, error) {
	a.mu.Lock()
	a.chats = append(a.chats, ChatCall{Role: role, Req: req})
	n := len(a.chats)
	fail, script := a.FailChat, a.Script
	a.mu.Unlock()

	var resp ai.ChatResponse
	var err error
	if fail != nil {
		err = fail(n, role, req)
	}
	if err == nil {
		sent := req
		if script != nil {
			if name := script(n, role, req); name != "" {
				sent = withScript(req, name)
			}
		}
		resp, err = a.Inner.Chat(ctx, role, sent)
	}
	a.mu.Lock()
	a.chats[n-1].Err = err
	a.mu.Unlock()
	return resp, err
}

// withScript is a copy of req whose last message ends with the text part FAKE:<name>.
func withScript(req ai.ChatRequest, name string) ai.ChatRequest {
	msgs := slices.Clone(req.Messages)
	if len(msgs) == 0 {
		msgs = []ai.Message{{Role: "user"}}
	}
	last := &msgs[len(msgs)-1]
	last.Parts = append(slices.Clone(last.Parts), ai.Part{Text: "FAKE:" + name})
	req.Messages = msgs
	return req
}

func (a *AI) Transcribe(ctx context.Context, wavPath, languageHint string, background bool) (string, string, error) {
	sum := ""
	if f, err := os.Open(wavPath); err == nil {
		h := sha256.New()
		_, _ = io.Copy(h, f)
		_ = f.Close()
		sum = hex.EncodeToString(h.Sum(nil))
	}
	a.mu.Lock()
	a.transcribed = append(a.transcribed, sum)
	a.hints = append(a.hints, languageHint)
	n := len(a.transcribed)
	fail := a.FailTranscribe
	a.mu.Unlock()
	if fail != nil {
		if err := fail(n); err != nil {
			return "", "", err
		}
	}
	return a.Inner.Transcribe(ctx, wavPath, languageHint, background)
}

func (a *AI) Limits(role ai.Role) (ai.Limits, bool) {
	a.mu.Lock()
	l, ok := a.Limit[role]
	a.mu.Unlock()
	if ok {
		return l, true
	}
	return a.Inner.Limits(role)
}

func (a *AI) Status(role ai.Role) ai.RoleStatus {
	a.mu.Lock()
	st, ok := a.State[role]
	a.mu.Unlock()
	if ok {
		return st
	}
	return a.Inner.Status(role)
}

// Hints returns the language hint of every transcription, in the order they started.
func (a *AI) Hints() []string {
	a.mu.Lock()
	defer a.mu.Unlock()
	return slices.Clone(a.hints)
}

// Chats returns every chat call, in the order they started.
func (a *AI) Chats() []ChatCall {
	a.mu.Lock()
	defer a.mu.Unlock()
	return slices.Clone(a.chats)
}

// Transcribed returns the SHA-256 of every WAV sent, failed calls included.
func (a *AI) Transcribed() []string {
	a.mu.Lock()
	defer a.mu.Unlock()
	return slices.Clone(a.transcribed)
}

// Reset forgets the recorded calls.
func (a *AI) Reset() {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.chats, a.transcribed = nil, nil
}

// FakeTika answers PUT /tika/text with Text and PUT /meta with Meta, or every request with Status
// and an empty JSON object when Status is not 0. Paths lists the paths asked, in order.
type FakeTika struct {
	URL    string
	Text   string
	Meta   map[string]any
	Status int

	mu    sync.Mutex
	paths []string
}

func (f *FakeTika) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	_, _ = io.Copy(io.Discard, r.Body)
	f.mu.Lock()
	f.paths = append(f.paths, r.URL.Path)
	f.mu.Unlock()
	switch {
	case f.Status != 0:
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(f.Status)
		_, _ = io.WriteString(w, "{}")
	case r.Method == http.MethodPut && r.URL.Path == "/tika/text":
		w.Header().Set("Content-Type", "text/plain; charset=UTF-8")
		_, _ = io.WriteString(w, f.Text)
	case r.Method == http.MethodPut && r.URL.Path == "/meta":
		w.Header().Set("Content-Type", "application/json")
		meta := f.Meta
		if meta == nil {
			meta = map[string]any{}
		}
		_ = json.NewEncoder(w).Encode(meta)
	default:
		http.NotFound(w, r)
	}
}

func (f *FakeTika) Paths() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.paths)
}

// Harness is a pipeline.Ingest wired to env: a recording Queue (no Inner), the AI wrapper, a
// FakeTika, a notes.Service and the fixed clock 2026-11-22T12:00:00Z; Hooks is already called.
type Harness struct {
	*pipeline.Ingest
	Env      *Env
	Queue    *Queue
	AI       *AI
	Tika     *FakeTika
	Notes    *notes.Service
	Analyses *analysis.Store
	Chunks   *pipeline.Chunks
	Now      time.Time
}

func NewHarness(t testing.TB, env *Env, tweak ...func(*pipeline.IngestDeps)) *Harness {
	t.Helper()
	h := &Harness{
		Env: env, Queue: &Queue{}, AI: &AI{Inner: env.AI}, Tika: &FakeTika{},
		Analyses: analysis.NewStore(env.Store), Chunks: pipeline.NewChunks(env.Store),
		Now: time.Date(2026, 11, 22, 12, 0, 0, 0, time.UTC),
	}
	srv := httptest.NewServer(h.Tika)
	t.Cleanup(srv.Close)
	h.Tika.URL = srv.URL
	tika, err := extract.NewTika(srv.URL, extract.TikaTimeout)
	if err != nil {
		t.Fatal(err)
	}
	h.Notes = notes.New(notes.Deps{
		Store: env.Store, Files: env.Files, Blobs: env.Blobs, Publish: env.Hub.Publish,
		ASRBound: func() bool { return h.AI.Status(ai.RoleASR).Bound },
		Probe:    extract.Tools{}.ProbeMedia, MaxDuration: 10 * time.Minute,
	})
	d := pipeline.IngestDeps{
		Store: env.Store, Files: env.Files, Blobs: env.Blobs, Jobs: h.Queue, Runs: env.Runs,
		Artifacts: env.Artifacts, Chunks: h.Chunks, Analyses: h.Analyses, Notes: h.Notes, Tika: tika,
		Tools: extract.Tools{}, AI: h.AI, Logger: slog.New(slog.DiscardHandler),
		Now: func() time.Time { return h.Now },
		Config: pipeline.IngestConfig{
			VisionMaxPDFPages: 50, MediaMaxAnalyzed: 4 * time.Hour, NoteMaxDuration: 10 * time.Minute, WorkDir: t.TempDir(),
		},
	}
	for _, f := range tweak {
		f(&d)
	}
	h.Ingest = pipeline.NewIngest(d)
	h.Hooks()
	return h
}

// Job is the job a stage handler receives for v, at Attempt 1; NoteJob the one for a note.
func Job(kind string, v files.Version) jobs.Job {
	payload, _ := json.Marshal(pipeline.VersionJob{NodeID: v.NodeID, VersionID: v.ID})
	node := v.NodeID
	return jobs.Job{ID: uuid.New(), Kind: kind, Payload: payload, Attempt: 1, NodeID: &node}
}

func NoteJob(noteID uuid.UUID) jobs.Job {
	payload, _ := json.Marshal(pipeline.NoteJob{NoteID: noteID})
	return jobs.Job{ID: uuid.New(), Kind: pipeline.JobNoteTranscribe, Payload: payload, Attempt: 1}
}

// RunQueue makes Queue pass every call on to Env.Jobs, registers the P05 handlers there and runs the
// queue until the test ends.
func (h *Harness) RunQueue(t testing.TB) {
	t.Helper()
	h.Queue.Inner = h.Env.Jobs // before any goroutine reads it
	h.Register(h.Env.Jobs)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		_ = h.Env.Jobs.Run(ctx)
	}()
	t.Cleanup(func() {
		cancel()
		<-done
	})
}
