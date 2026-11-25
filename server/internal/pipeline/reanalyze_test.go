// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package pipeline_test

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/syvoray/sfm/server/internal/ai"
	"github.com/syvoray/sfm/server/internal/analysis"
	"github.com/syvoray/sfm/server/internal/files"
	"github.com/syvoray/sfm/server/internal/jobs"
	"github.com/syvoray/sfm/server/internal/pipeline"
	"github.com/syvoray/sfm/server/internal/testutil/ingesttest"
)

// fileOf puts a file at the root of userID's personal space, which is not the Env owner's.
func fileOf(t *testing.T, env *ingesttest.Env, userID uuid.UUID, name string) files.Version {
	t.Helper()
	ctx := context.Background()
	space, err := env.Files.PersonalSpace(ctx, userID)
	if err != nil {
		t.Fatal(err)
	}
	root, err := env.Files.SpaceRoot(ctx, space)
	if err != nil {
		t.Fatal(err)
	}
	sha, size, err := env.Blobs.Put(ctx, strings.NewReader(name))
	if err != nil {
		t.Fatal(err)
	}
	_, v, err := env.Files.PutFile(ctx, files.PutFileParams{ParentID: root.ID, Name: name, BlobSHA256: sha, Size: size, CreatedBy: userID, OnConflict: "fail"})
	if err != nil {
		t.Fatal(err)
	}
	return v
}

// categorize sets the category of a version, as analyze and the correction route do.
func categorize(t *testing.T, env *ingesttest.Env, v files.Version, category string) {
	t.Helper()
	if err := env.Files.SetCategory(context.Background(), v.ID, &category); err != nil {
		t.Fatal(err)
	}
}

func TestReanalyzeFilesEstimate(t *testing.T) {
	ctx := context.Background()
	h := ingesttest.NewHarness(t, ingesttest.New(t))
	env := h.Env
	_, contract := env.AddFile(t, "contrato.pdf", []byte("contrato"))
	_, receipt := env.AddFile(t, "recibo.pdf", []byte("recibo"))
	env.AddFile(t, "foto.jpg", []byte("foto")) // never classified
	old, oldV := env.AddFile(t, "antigo.pdf", []byte("antigo"))
	categorize(t, env, contract, "legal")
	categorize(t, env, receipt, "finance")
	categorize(t, env, oldV, "legal")
	if err := env.Files.Trash(ctx, env.Principal, old.ID); err != nil {
		t.Fatal(err)
	}
	other := env.NewUser(t, "other@example.com")
	categorize(t, env, fileOf(t, env, other.UserID, "planilha.xlsx"), "finance")
	otherSpace, err := env.Files.PersonalSpace(ctx, other.UserID)
	if err != nil {
		t.Fatal(err)
	}
	nowhere := uuid.MustParse("018f3b5e-7c1a-7000-8000-00000000dead")

	h.AI.State = map[ai.Role]ai.RoleStatus{ai.RoleChat: {Role: ai.RoleChat, Bound: true, Available: true, Locality: "local"}}
	cases := []struct {
		name   string
		filter pipeline.ReanalyzeFilter
		files  int64
	}{
		{"every live file", pipeline.ReanalyzeFilter{}, 4},
		{"the owner's space", pipeline.ReanalyzeFilter{SpaceID: &env.SpaceID}, 3},
		{"the other space", pipeline.ReanalyzeFilter{SpaceID: &otherSpace}, 1},
		{"legal: the trashed file is left out", pipeline.ReanalyzeFilter{Category: sp("legal")}, 1},
		{"finance in every space", pipeline.ReanalyzeFilter{Category: sp("finance")}, 2},
		{"finance in the owner's space", pipeline.ReanalyzeFilter{SpaceID: &env.SpaceID, Category: sp("finance")}, 1},
		{"a key the taxonomy does not have", pipeline.ReanalyzeFilter{Category: sp("gone")}, 0},
		{"a space that does not exist", pipeline.ReanalyzeFilter{SpaceID: &nowhere}, 0},
	}
	for _, tc := range cases {
		est, queued, err := h.ReanalyzeFiles(ctx, tc.filter, true)
		want := pipeline.ReanalyzeEstimate{Files: tc.files, Calls: tc.files, InputTokens: tc.files * pipeline.PendingAnalyzeTokens}
		if err != nil || est != want || queued != 0 {
			t.Errorf("%s: %+v, queued %d, err %v; want %+v", tc.name, est, queued, err, want)
		}
	}
	if got := h.Queue.Kinds(); len(got) != 0 {
		t.Errorf("a dry run enqueued %v", got)
	}

	// One file costs what PendingWork counts for one pending analyze: 8192 - 1024 input tokens.
	calls, units := pipeline.EstimatePending(ai.RoleChat, []pipeline.PendingJob{{Kind: A}, {Kind: A}, {Kind: A}, {Kind: A}}, pipeline.IngestConfig{})
	if est, _, _ := h.ReanalyzeFiles(ctx, pipeline.ReanalyzeFilter{}, true); est.Calls != calls || float64(est.InputTokens) != units || est.InputTokens != 28672 {
		t.Errorf("estimate %+v; EstimatePending gives (%d, %v)", est, calls, units)
	}

	h.AI.State = map[ai.Role]ai.RoleStatus{ai.RoleChat: {Role: ai.RoleChat, Bound: true, Available: true, Locality: "external", Provider: "OpenRouter"}}
	if est, _, _ := h.ReanalyzeFiles(ctx, pipeline.ReanalyzeFilter{}, true); !est.External {
		t.Errorf("chat on an external connection: %+v", est)
	}
	h.AI.State = map[ai.Role]ai.RoleStatus{ai.RoleChat: {Role: ai.RoleChat}} // no chat model
	if est, _, err := h.ReanalyzeFiles(ctx, pipeline.ReanalyzeFilter{}, true); err != nil || est.Files != 4 || est.External {
		t.Errorf("without a chat model: %+v, %v", est, err)
	}
}

func TestReanalyzeFilesQueuesAnalyzeOncePerFile(t *testing.T) {
	ctx := context.Background()
	h := ingesttest.NewHarness(t, ingesttest.New(t))
	env := h.Env
	h.AI.State = map[ai.Role]ai.RoleStatus{ai.RoleChat: {Role: ai.RoleChat}} // no chat model: the jobs park when they run
	contract, vc := env.AddFile(t, "contrato.pdf", []byte("contrato"))
	_, vr := env.AddFile(t, "recibo.pdf", []byte("recibo"))
	categorize(t, env, vc, "legal")
	categorize(t, env, vr, "finance")

	est, queued, err := h.ReanalyzeFiles(ctx, pipeline.ReanalyzeFilter{Category: sp("legal")}, false)
	if err != nil || est.Files != 1 || queued != 1 {
		t.Fatalf("legal: %+v, queued %d, err %v", est, queued, err)
	}
	a, _ := h.Queue.Last(A)
	var payload pipeline.VersionJob
	b, _ := json.Marshal(a.Payload)
	_ = json.Unmarshal(b, &payload)
	if got := h.Queue.Kinds(); !slices.Equal(got, []string{A}) || a.Priority != jobs.PriorityBackfill || a.UniqueKey != vc.ID.String() ||
		!a.RunAt.Equal(h.Now) || payload != (pipeline.VersionJob{NodeID: contract.ID, VersionID: vc.ID}) {
		t.Errorf("enqueued %v: %+v", got, a)
	}
	// Without a chat model the job parks when it runs, and the stage says so (pending would read as
	// processing until a model is bound).
	if got := runState(t, h, vc, A); got.State != pipeline.NoModel || got.Reason != "nomodel:chat" {
		t.Errorf("analyze of the contract = %+v, want no_model (nomodel:chat)", got)
	}

	// Through the real queue, asking twice leaves one analyze job per file.
	h.Queue.Reset()
	h.Queue.Inner = env.Jobs
	for range 2 {
		if _, queued, err := h.ReanalyzeFiles(ctx, pipeline.ReanalyzeFilter{}, false); err != nil || queued != 2 {
			t.Fatalf("queued %d, err %v", queued, err)
		}
	}
	if calls, units, err := h.PendingWork(ctx, ai.RoleChat); err != nil || calls != 2 || units != 2*pipeline.PendingAnalyzeTokens {
		t.Errorf("analyze jobs waiting: %d (%v tokens), err %v; want 2", calls, units, err)
	}
}

func TestReanalyzeFilesKeepsUserCorrections(t *testing.T) {
	ctx := context.Background()
	h := ingesttest.NewHarness(t, ingesttest.New(t))
	script(h, "analysis", analysisReply)
	node, v := addProbed(t, h, "contrato.pdf", []byte("%PDF"), pipeline.Probe{MediaKind: "document", MIME: "application/pdf", Extension: "pdf"})
	if _, err := h.Analyses.Correct(ctx, h.Env.SpaceID, node.ID, v.ID, analysis.Correction{Title: sp("Meu contrato"), Category: sp("home")}); err != nil {
		t.Fatal(err)
	}
	categorize(t, h.Env, v, "home") // what the correction route does after Correct
	if _, queued, err := h.ReanalyzeFiles(ctx, pipeline.ReanalyzeFilter{Category: sp("home")}, false); err != nil || queued != 1 {
		t.Fatalf("queued %d, err %v", queued, err)
	}
	if err := h.Analyze(ctx, ingesttest.Job(A, v)); err != nil {
		t.Fatal(err)
	}
	d, _, _ := h.Analyses.Details(ctx, node.ID)
	if d.Title != "Meu contrato" || d.Category != "home" || d.Summary != "Contrato de aluguel de um apartamento em Santos." {
		t.Errorf("analysis after the bulk reanalysis = %+v", d)
	}
	if fv, _ := h.Env.Files.File(ctx, h.Env.Principal, node.ID); fv.Category == nil || *fv.Category != "home" {
		t.Errorf("the version's category = %v, want home", fv.Category)
	}
}

func TestReanalyzeFilesSkipsVersionsWithoutARun(t *testing.T) {
	ctx := context.Background()
	h := ingesttest.NewHarness(t, ingesttest.New(t))
	env := h.Env
	_, old := env.AddFile(t, "antes-do-probe.pdf", []byte("antigo"))
	env.AddFile(t, "novo.pdf", []byte("novo"))
	// A file stored before the probe existed has no run until the backfill reaches it.
	if _, err := env.Store.Pool().Exec(ctx, `DELETE FROM pipeline_runs WHERE version_id = $1`, old.ID); err != nil {
		t.Fatal(err)
	}
	est, queued, err := h.ReanalyzeFiles(ctx, pipeline.ReanalyzeFilter{}, false)
	if err != nil || est.Files != 2 || queued != 1 || len(h.Queue.Calls()) != 1 {
		t.Errorf("estimate %+v, queued %d, err %v, enqueued %v; want the file without a run skipped", est, queued, err, h.Queue.Kinds())
	}
}
