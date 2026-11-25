// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package httpapi_test

import (
	"context"
	"io"
	"log/slog"
	"maps"
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"testing"

	"github.com/google/uuid"

	"github.com/syvoray/sfm/server/internal/ai"
	"github.com/syvoray/sfm/server/internal/changes"
	"github.com/syvoray/sfm/server/internal/httpapi"
	"github.com/syvoray/sfm/server/internal/httpapi/gen"
	"github.com/syvoray/sfm/server/internal/jobs"
	"github.com/syvoray/sfm/server/internal/pipeline"
)

func TestGetFileTextAndTranscript(t *testing.T) {
	ctx := context.Background()
	a := newP05API(t)
	env := a.h.Env
	node, v := env.AddFile(t, "contrato.pdf", []byte("%PDF"))
	path := "/v1/files/" + node.ID.String()
	if code := problemCode(t, a.checked("GET", path+"/text", a.token, nil), http.StatusNotFound); code != "text_not_available" {
		t.Errorf("code = %q", code)
	}
	doc := pipeline.TextDoc{Pages: []pipeline.TextPage{{Page: 1, Text: "Página um"}, {Page: 2, NeedsVision: true}}, Truncated: true}
	if err := env.Artifacts.Put(ctx, v.ID, pipeline.ArtifactText, doc); err != nil {
		t.Fatal(err)
	}
	got := decode[gen.ExtractedText](t, a.checked("GET", path+"/text", a.token, nil), http.StatusOK)
	want := gen.ExtractedText{Pages: []gen.ExtractedPage{{Page: 1, Text: "Página um"}, {Page: 2, NeedsVision: true}}, Truncated: true}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("text = %+v", got)
	}

	if code := problemCode(t, a.checked("GET", path+"/transcript", a.token, nil), http.StatusNotFound); code != "transcript_not_available" {
		t.Errorf("code = %q", code)
	}
	tr := pipeline.Transcript{Language: "pt", Segments: []pipeline.TranscriptSegment{{StartMS: 0, EndMS: 12306, Text: "bom dia"}}}
	if err := env.Artifacts.Put(ctx, v.ID, pipeline.ArtifactTranscript, tr); err != nil {
		t.Fatal(err)
	}
	gotT := decode[gen.Transcript](t, a.checked("GET", path+"/transcript", a.token, nil), http.StatusOK)
	if !reflect.DeepEqual(gotT, gen.Transcript{Language: "pt", Segments: []gen.TranscriptSegment{{StartMs: 0, EndMs: 12306, Text: "bom dia"}}}) {
		t.Errorf("transcript = %+v", gotT)
	}

	problemCode(t, a.checked("GET", path+"/text", a.stranger(), nil), http.StatusNotFound)
	if code := problemCode(t, a.checked("GET", "/v1/files/"+env.Root.ID.String()+"/text", a.token, nil), http.StatusUnprocessableEntity); code != "not_a_file" {
		t.Errorf("folder: code = %q", code)
	}
}

func TestReanalyzeFileRoute(t *testing.T) {
	ctx := context.Background()
	a := newP05API(t)
	env := a.h.Env
	node, v := env.AddFile(t, "notas.txt", []byte("texto"))
	p := pipeline.Probe{MediaKind: "document", MIME: "text/plain"}
	env.Probed(t, v, p)
	if err := a.h.AfterProbe(ctx, node.ID, v.ID, p); err != nil {
		t.Fatal(err)
	}
	path := "/v1/files/" + node.ID.String() + "/reanalyze"

	a.h.Queue.Reset()
	if rec := a.checked("POST", path, a.token, nil); rec.Code != http.StatusAccepted {
		t.Fatalf("no body: status %d: %s", rec.Code, rec.Body)
	}
	if got := a.h.Queue.Kinds(); !slices.Equal(got, []string{pipeline.StageAnalyze}) {
		t.Errorf("no body enqueued %v, want analyze", got)
	}
	a.h.Queue.Reset()
	if rec := a.checked("POST", path, a.token, map[string]any{"scope": "all"}); rec.Code != http.StatusAccepted {
		t.Fatalf("scope all: status %d", rec.Code)
	}
	if got := a.h.Queue.Kinds(); !slices.Equal(got, []string{pipeline.StageExtractText}) {
		t.Errorf("scope all enqueued %v, want extract_text", got)
	}
	if code := problemCode(t, a.checked("POST", path, a.token, map[string]any{"scope": "everything"}), http.StatusUnprocessableEntity); code != "invalid_scope" {
		t.Errorf("code = %q", code)
	}
	problemCode(t, a.checked("POST", path, a.stranger(), nil), http.StatusNotFound)
}

func TestUpdateFileAnalysisRoute(t *testing.T) {
	ctx := context.Background()
	a := newP05API(t)
	env := a.h.Env
	node, v := env.AddFile(t, "contrato.pdf", []byte("%PDF"))
	path := "/v1/files/" + node.ID.String()

	head := env.ChangeHead(t)
	got := decode[gen.Analysis](t, a.checked("PATCH", path+"/analysis", a.token, map[string]any{"title": "Meu contrato", "category": "home"}), http.StatusOK)
	if got.Title != "Meu contrato" || got.Category != "home" || got.VersionId != v.ID || got.KeyDates == nil || got.Entities.People == nil ||
		!slices.Equal(got.UserFields, []gen.AnalysisUserFields{"category", "title"}) {
		t.Errorf("analysis = %+v", got)
	}
	if fv, err := env.Files.File(ctx, env.Principal, node.ID); err != nil || fv.Category == nil || *fv.Category != "home" {
		t.Errorf("the version's category = %v, %v", fv.Category, err)
	}
	var logged []changes.Op // the correction must reach the index (P06) through the change log
	for _, e := range env.ChangesSince(t, head) {
		logged = append(logged, e.Op)
	}
	if !slices.Contains(logged, changes.AnalysisChanged) || !slices.Contains(logged, changes.NodeUpdated) {
		t.Errorf("change log after the correction = %v, want analysis_changed and node_updated", logged)
	}
	if code := problemCode(t, a.checked("PATCH", path+"/analysis", a.token, map[string]any{"category": "nope"}), http.StatusUnprocessableEntity); code != "unknown_category" {
		t.Errorf("code = %q", code)
	}
	if code := problemCode(t, a.checked("PATCH", path+"/analysis", a.token, map[string]any{}), http.StatusUnprocessableEntity); code != "empty_correction" {
		t.Errorf("code = %q", code)
	}

	file := decode[gen.File](t, a.checked("GET", path, a.token, nil), http.StatusOK)
	if file.Analysis == nil || file.Analysis.Title != "Meu contrato" {
		t.Errorf("GET /v1/files/{id} analysis = %+v", file.Analysis)
	}
	other, _ := env.AddFile(t, "sem-analise.txt", []byte("x"))
	if f := decode[gen.File](t, a.checked("GET", "/v1/files/"+other.ID.String(), a.token, nil), http.StatusOK); f.Analysis != nil {
		t.Errorf("a file never analysed has no analysis: %+v", f.Analysis)
	}
}

func TestInsightsOnATrashedFile(t *testing.T) {
	ctx := context.Background()
	a := newP05API(t)
	env := a.h.Env
	node, v := env.AddFile(t, "velho.txt", []byte("texto"))
	if err := env.Artifacts.Put(ctx, v.ID, pipeline.ArtifactText, pipeline.TextDoc{Pages: []pipeline.TextPage{{Page: 1, Text: "texto"}}}); err != nil {
		t.Fatal(err)
	}
	if err := env.Files.Trash(ctx, env.Principal, node.ID); err != nil {
		t.Fatal(err)
	}
	path := "/v1/files/" + node.ID.String()
	if code := problemCode(t, a.checked("POST", path+"/reanalyze", a.token, nil), http.StatusNotFound); code != "node_not_found" {
		t.Errorf("reanalyze in the trash: code = %q", code)
	}
	if code := problemCode(t, a.checked("PATCH", path+"/analysis", a.token, map[string]any{"title": "x"}), http.StatusNotFound); code != "node_not_found" {
		t.Errorf("correction in the trash: code = %q", code)
	}
	decode[gen.ExtractedText](t, a.checked("GET", path+"/text", a.token, nil), http.StatusOK) // reading still works
}

func TestInsightsWithoutThePipeline(t *testing.T) {
	a := newP05API(t)
	env := a.h.Env
	node, _ := env.AddFile(t, "a.txt", []byte("a"))
	bare := httpapi.NewHandler(httpapi.Deps{
		Logger: slog.New(slog.NewTextHandler(io.Discard, nil)), Ready: env.Store,
		InstanceID: uuid.MustParse("018f3b5e-7c1a-7000-8000-000000000001"),
		Auth:       env.Auth, Files: env.Files, Content: env.Signer, Blobs: env.Blobs,
	})
	req := request("GET", "/v1/files/"+node.ID.String()+"/text", a.token, nil)
	rec := httptest.NewRecorder()
	bare.ServeHTTP(rec, req)
	assertMatchesContract(t, req, rec)
	if code := problemCode(t, rec, http.StatusServiceUnavailable); code != "pipeline_unavailable" {
		t.Errorf("code = %q", code)
	}
}

func TestFileNotesCount(t *testing.T) {
	ctx := context.Background()
	a := newP05API(t)
	env := a.h.Env
	noted, _ := env.AddFile(t, "ata.txt", []byte("ata"))
	bare, _ := env.AddFile(t, "foto.jpg", []byte("jpg"))
	for _, text := range []string{"primeira", "segunda"} {
		if _, err := a.h.Notes.CreateText(ctx, env.Principal, noted.ID, text); err != nil {
			t.Fatal(err)
		}
	}
	count := func(f gen.File) int32 {
		t.Helper()
		if f.NotesCount == nil {
			t.Fatalf("%s: notes_count is missing", f.Name)
		}
		return *f.NotesCount
	}
	if n := count(decode[gen.File](t, a.checked("GET", "/v1/files/"+noted.ID.String(), a.token, nil), http.StatusOK)); n != 2 {
		t.Errorf("GET /v1/files/{id}: notes_count = %d, want 2", n)
	}
	if n := count(decode[gen.File](t, a.checked("GET", "/v1/files/"+bare.ID.String(), a.token, nil), http.StatusOK)); n != 0 {
		t.Errorf("a file without notes: notes_count = %d, want 0", n)
	}
	// A folder listing hydrates its whole page at once: one count query for the page.
	page := decode[gen.NodePage](t, a.checked("GET", "/v1/nodes/"+env.Root.ID.String()+"/children", a.token, nil), http.StatusOK)
	got := map[string]int32{}
	for _, item := range page.Items {
		if item.File != nil {
			got[item.Name] = count(*item.File)
		}
	}
	if !maps.Equal(got, map[string]int32{"ata.txt": 2, "foto.jpg": 0}) {
		t.Errorf("notes_count in the folder listing = %v", got)
	}
}

func TestReanalyzeFilesRoute(t *testing.T) {
	ctx := context.Background()
	a := newP05API(t)
	env := a.h.Env
	_, v := env.AddFile(t, "contrato.pdf", []byte("contrato"))
	env.AddFile(t, "foto.jpg", []byte("foto"))
	legal := "legal"
	if err := env.Files.SetCategory(ctx, v.ID, &legal); err != nil {
		t.Fatal(err)
	}
	a.h.AI.State = map[ai.Role]ai.RoleStatus{ai.RoleChat: {Role: ai.RoleChat, Bound: true, Available: true, Locality: "external"}}
	const path = "/v1/admin/reanalyze"

	problemCode(t, a.checked("POST", path, a.stranger(), map[string]any{"dry_run": true}), http.StatusForbidden)
	problemCode(t, a.checked("POST", path, "", map[string]any{"dry_run": true}), http.StatusUnauthorized)

	a.h.Queue.Reset()
	got := decode[gen.ReanalyzeEstimate](t, a.checked("POST", path, a.token, map[string]any{"dry_run": true}), http.StatusOK)
	if want := (gen.ReanalyzeEstimate{Files: 2, Calls: 2, InputTokens: 2 * pipeline.PendingAnalyzeTokens, External: true}); !reflect.DeepEqual(got, want) {
		t.Errorf("estimate = %+v, want %+v", got, want)
	}
	body := map[string]any{"dry_run": true, "space_id": env.SpaceID, "category": "legal"}
	if only := decode[gen.ReanalyzeEstimate](t, a.checked("POST", path, a.token, body), http.StatusOK); only.Files != 1 {
		t.Errorf("space and category: %+v", only)
	}
	// The safe default: a body without dry_run only estimates.
	if est := decode[gen.ReanalyzeEstimate](t, a.checked("POST", path, a.token, map[string]any{"category": "legal"}), http.StatusOK); est.Queued != nil {
		t.Errorf("a body without dry_run must only estimate: %+v", est)
	}
	if kinds := a.h.Queue.Kinds(); len(kinds) != 0 {
		t.Errorf("dry_run enqueued %v", kinds)
	}

	queued := decode[gen.ReanalyzeEstimate](t, a.checked("POST", path, a.token, map[string]any{"dry_run": false, "category": "legal"}), http.StatusAccepted)
	if queued.Files != 1 || queued.Queued == nil || *queued.Queued != 1 {
		t.Errorf("queued = %+v", queued)
	}
	if c, ok := a.h.Queue.Last(pipeline.StageAnalyze); !ok || c.UniqueKey != v.ID.String() || c.Priority != jobs.PriorityBackfill {
		t.Errorf("analyze = %+v, %v", c, ok)
	}
}
