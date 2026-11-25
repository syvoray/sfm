// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package pipeline_test

import (
	"context"
	"net/http"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/syvoray/sfm/server/internal/files"
	"github.com/syvoray/sfm/server/internal/pipeline"
	"github.com/syvoray/sfm/server/internal/testutil/exttool"
	"github.com/syvoray/sfm/server/internal/testutil/ingesttest"
	"github.com/syvoray/sfm/server/internal/testutil/samples"
)

func runState(t *testing.T, h *ingesttest.Harness, v files.Version, stage string) pipeline.StageInfo {
	t.Helper()
	run, _, err := h.Env.Runs.Get(context.Background(), v.ID)
	if err != nil {
		t.Fatal(err)
	}
	return run.Stages[stage]
}

func textDoc(t *testing.T, h *ingesttest.Harness, v files.Version) (pipeline.TextDoc, bool) {
	t.Helper()
	var doc pipeline.TextDoc
	found, err := h.Env.Artifacts.Get(context.Background(), v.ID, pipeline.ArtifactText, &doc)
	if err != nil {
		t.Fatal(err)
	}
	return doc, found
}

// addProbed adds a file with content, writes its probe and plans it, then clears the queue.
func addProbed(t *testing.T, h *ingesttest.Harness, name string, content []byte, p pipeline.Probe) (files.Node, files.Version) {
	t.Helper()
	node, v := h.Env.AddFile(t, name, content)
	h.Env.Probed(t, v, p)
	if err := h.AfterProbe(context.Background(), node.ID, v.ID, p); err != nil {
		t.Fatal(err)
	}
	h.Queue.Reset()
	return node, v
}

func TestExtractTextReadsPlainText(t *testing.T) {
	h := ingesttest.NewHarness(t, ingesttest.New(t))
	_, v := addProbed(t, h, "notas.txt", []byte("Olá\r\nmundo"), pipeline.Probe{MediaKind: "document", MIME: "text/plain"})
	if err := h.ExtractText(context.Background(), ingesttest.Job(E, v)); err != nil {
		t.Fatal(err)
	}
	doc, _ := textDoc(t, h, v)
	if want := (pipeline.TextDoc{Pages: []pipeline.TextPage{{Page: 1, Text: "Olá\nmundo"}}}); !reflect.DeepEqual(doc, want) {
		t.Errorf("text = %+v, want %+v", doc, want)
	}
	if s := runState(t, h, v, E); s.State != pipeline.Done {
		t.Errorf("extract_text = %+v", s)
	}
	if got := h.Queue.Kinds(); !slices.Equal(got, []string{C, A}) {
		t.Errorf("enqueued %v, want chunk and analyze", got)
	}
}

func TestExtractTextReadsPDFAndReleasesDescribe(t *testing.T) {
	exttool.Require(t, "pdftotext")
	h := ingesttest.NewHarness(t, ingesttest.New(t))
	pdf := samples.TextPDF(samples.PDFInfo{}, samples.PDFPage{Lines: []string{"Contrato de locação do apartamento"}}, samples.PDFPage{Scanned: true})
	_, v := addProbed(t, h, "contrato.pdf", pdf, pipeline.Probe{MediaKind: "document", MIME: "application/pdf"})
	if err := h.ExtractText(context.Background(), ingesttest.Job(E, v)); err != nil {
		t.Fatal(err)
	}
	doc, _ := textDoc(t, h, v)
	if len(doc.Pages) != 2 || doc.Pages[0].NeedsVision || !doc.Pages[1].NeedsVision || !strings.Contains(doc.Pages[0].Text, "locação") {
		t.Errorf("pages = %+v", doc.Pages)
	}
	if got := h.Queue.Kinds(); !slices.Equal(got, []string{C, D}) {
		t.Errorf("enqueued %v, want chunk and describe", got)
	}
}

func TestExtractTextGoesThroughTika(t *testing.T) {
	h := ingesttest.NewHarness(t, ingesttest.New(t))
	h.Tika.Text = "Relatório anual\n\nFinanças"
	_, v := addProbed(t, h, "relatorio.docx", samples.DOCX(samples.DOCXInfo{}, samples.DOCXParagraph{Text: "x"}),
		pipeline.Probe{MediaKind: "document", MIME: "application/vnd.openxmlformats-officedocument.wordprocessingml.document"})
	if err := h.ExtractText(context.Background(), ingesttest.Job(E, v)); err != nil {
		t.Fatal(err)
	}
	doc, _ := textDoc(t, h, v)
	if len(doc.Pages) != 1 || doc.Pages[0].Text != "Relatório anual\n\nFinanças" || !slices.Contains(h.Tika.Paths(), "/tika/text") {
		t.Errorf("text = %+v, tika paths %v", doc, h.Tika.Paths())
	}
}

func TestExtractTextCorruptPDFFailsWithoutRetry(t *testing.T) {
	exttool.Require(t, "pdftotext")
	h := ingesttest.NewHarness(t, ingesttest.New(t))
	_, v := addProbed(t, h, "broken.pdf", []byte("%PDF-1.4\nthis is not a pdf body\n"), pipeline.Probe{MediaKind: "document", MIME: "application/pdf"})
	if err := h.ExtractText(context.Background(), ingesttest.Job(E, v)); err != nil {
		t.Fatalf("an unparseable file must not be retried: %v", err)
	}
	if s := runState(t, h, v, E); s.State != pipeline.Failed || s.Reason != "unparseable" {
		t.Errorf("extract_text = %+v", s)
	}
	if s := runState(t, h, v, D); s.State != pipeline.Skipped {
		t.Errorf("describe = %+v, want skipped", s)
	}
	if got := h.Queue.Kinds(); !slices.Equal(got, []string{C, A}) {
		t.Errorf("enqueued %v: the analysis must still run with name and metadata", got)
	}
}

func TestExtractTextRetriesWhileTikaIsDown(t *testing.T) {
	h := ingesttest.NewHarness(t, ingesttest.New(t))
	h.Tika.Status = http.StatusServiceUnavailable
	_, v := addProbed(t, h, "a.docx", []byte("PK"), pipeline.Probe{MediaKind: "document", MIME: "application/vnd.openxmlformats-officedocument.wordprocessingml.document"})
	if err := h.ExtractText(context.Background(), ingesttest.Job(E, v)); err == nil {
		t.Fatal("attempt 1 must return the error so the queue retries")
	}
	if s := runState(t, h, v, E); s.State != pipeline.Pending || s.Reason != "retry" {
		t.Errorf("after attempt 1: %+v", s)
	}
	last := ingesttest.Job(E, v)
	last.Attempt = pipeline.StageKindOptions[E].MaxAttempts
	if err := h.ExtractText(context.Background(), last); err == nil {
		t.Fatal("the last attempt returns the error too")
	}
	if s := runState(t, h, v, E); s.State != pipeline.Failed || s.Reason != "error" {
		t.Errorf("after the last attempt: %+v", s)
	}
}

func TestExtractTextTruncatesLargeText(t *testing.T) {
	h := ingesttest.NewHarness(t, ingesttest.New(t), func(d *pipeline.IngestDeps) { d.Config.TextMaxBytes = 16 })
	_, v := addProbed(t, h, "big.txt", []byte(strings.Repeat("palavra ", 100)), pipeline.Probe{MediaKind: "document", MIME: "text/plain"})
	if err := h.ExtractText(context.Background(), ingesttest.Job(E, v)); err != nil {
		t.Fatal(err)
	}
	if doc, _ := textDoc(t, h, v); !doc.Truncated || len(doc.Pages[0].Text) > 16 {
		t.Errorf("text = %+v", doc)
	}
}

func TestStageJobForSupersededVersionDoesNothing(t *testing.T) {
	h := ingesttest.NewHarness(t, ingesttest.New(t))
	_, v1 := addProbed(t, h, "doc.txt", []byte("old"), pipeline.Probe{MediaKind: "document", MIME: "text/plain"})
	h.Env.AddFile(t, "doc.txt", []byte("new")) // version 2 becomes current
	h.Queue.Reset()
	if err := h.ExtractText(context.Background(), ingesttest.Job(E, v1)); err != nil {
		t.Fatal(err)
	}
	if _, found := textDoc(t, h, v1); found {
		t.Error("a superseded version must not be extracted")
	}
	if got := h.Queue.Kinds(); len(got) != 0 {
		t.Errorf("a superseded version must not schedule anything: %v", got)
	}
	if s := runState(t, h, v1, E); s.State != pipeline.Pending {
		t.Errorf("extract_text of the old version = %+v, want it untouched", s)
	}
}

func TestExtractTextWithoutTikaSkipsOfficeFiles(t *testing.T) {
	h := ingesttest.NewHarness(t, ingesttest.New(t), func(d *pipeline.IngestDeps) { d.Tika = nil })
	_, v := addProbed(t, h, "a.docx", []byte("PK"), pipeline.Probe{MediaKind: "document", MIME: "application/vnd.openxmlformats-officedocument.wordprocessingml.document"})
	if err := h.ExtractText(context.Background(), ingesttest.Job(E, v)); err != nil {
		t.Fatal(err)
	}
	if s := runState(t, h, v, E); s.State != pipeline.Skipped || s.Reason != "unsupported" {
		t.Errorf("extract_text = %+v, want skipped: no Tika is configured", s)
	}
}

func TestExtractTextWithoutAProbeRetries(t *testing.T) {
	h := ingesttest.NewHarness(t, ingesttest.New(t))
	_, v := h.Env.AddFile(t, "a.txt", []byte("never probed")) // no probe artifact yet
	if err := h.ExtractText(context.Background(), ingesttest.Job(E, v)); err == nil {
		t.Fatal("a version without its probe must be retried, not skipped")
	}
	if s := runState(t, h, v, E); s.State != pipeline.Pending || s.Reason != "retry" {
		t.Errorf("extract_text = %+v", s)
	}
}

func TestNULsPastTheSniffDoNotBreakChunking(t *testing.T) {
	ctx := context.Background()
	h := ingesttest.NewHarness(t, ingesttest.New(t))
	probe := pipeline.Probe{MediaKind: "document", MIME: "text/plain", Extension: "log"}
	node, v := addProbed(t, h, "app.log", []byte(strings.Repeat("2026-11-23 12:00:00 INFO request served\n", 300)+"\x00\x00restarted\n"), probe)
	if err := h.ExtractText(ctx, ingesttest.Job(E, v)); err != nil {
		t.Fatal(err)
	}
	if err := h.Chunk(ctx, ingesttest.Job(C, v)); err != nil {
		t.Fatal(err)
	}
	if s := runState(t, h, v, C); s.State != pipeline.Done {
		t.Errorf("chunk = %+v", s)
	}
	if chunks, _ := h.Chunks.ForNode(ctx, node.ID); len(chunks) == 0 {
		t.Error("no chunks")
	}
}

func TestImpossibleCoordinatesFromTikaDoNotFailTheProbe(t *testing.T) {
	ctx := context.Background()
	h := ingesttest.NewHarness(t, ingesttest.New(t))
	h.Tika.Meta = map[string]any{"geo:lat": "Infinity", "geo:long": "-46.63", "dc:title": "Foto"}
	node, v := h.Env.AddFile(t, "foto.jpg", []byte("not really a jpeg"))
	p := pipeline.Probe{MediaKind: "image", MIME: "image/jpeg", Extension: "jpg"}
	h.Env.Probed(t, v, p)
	if err := h.AfterProbe(ctx, node.ID, v.ID, p); err != nil {
		t.Fatalf("AfterProbe: %v", err)
	}
	var stored pipeline.Probe
	if _, err := h.Env.Artifacts.Get(ctx, v.ID, pipeline.ArtifactProbe, &stored); err != nil || stored.Latitude != nil || stored.Extra["title"] != "Foto" {
		t.Errorf("probe = %+v, %v", stored, err)
	}
}
