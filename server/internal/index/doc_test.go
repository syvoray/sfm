// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package index_test

import (
	"reflect"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/syvoray/sfm/server/internal/analysis"
	"github.com/syvoray/sfm/server/internal/files"
	"github.com/syvoray/sfm/server/internal/index"
	"github.com/syvoray/sfm/server/internal/notes"
	"github.com/syvoray/sfm/server/internal/pipeline"
)

func ptr[T any](v T) *T { return &v }

func at(s string) time.Time {
	t, err := time.Parse(time.RFC3339, s)
	if err != nil {
		panic(err)
	}
	return t
}

func sampleDoc() index.FileDoc {
	return index.FileDoc{
		NodeID:    uuid.MustParse("018f3b5e-7c1a-7000-8000-000000000001"),
		SpaceID:   uuid.MustParse("018f3b5e-7c1a-7000-8000-0000000000aa"),
		ParentID:  uuid.MustParse("018f3b5e-7c1a-7000-8000-0000000000a1"),
		Ancestors: []uuid.UUID{uuid.MustParse("018f3b5e-7c1a-7000-8000-0000000000a0"), uuid.MustParse("018f3b5e-7c1a-7000-8000-0000000000a1")},
		Path:      "/Documentos/2023/contrato-aluguel.pdf",
		Name:      "contrato-aluguel.pdf",
		OwnerID:   uuid.MustParse("018f3b5e-7c1a-7000-8000-0000000000b1"),
		CreatedAt: at("2026-11-01T10:00:00Z"),
		UpdatedAt: at("2026-11-02T11:00:00Z"),
		Version: files.Version{ID: uuid.MustParse("018f3b5e-7c1a-7000-8000-0000000000c1"), VersionNo: 3,
			BlobSHA256: "ab12", Size: 1234, MIME: "application/pdf", ClientMTime: ptr(at("2023-03-01T08:00:00Z"))},
		MediaKind: "document", Category: "legal",
		Probe: &pipeline.Probe{MediaKind: "document", MIME: "application/pdf", Extension: "pdf", Pages: ptr(12)},
		Run: &pipeline.Run{Status: "ready", Stages: map[string]pipeline.StageInfo{
			"probe": {State: pipeline.Done}, "analyze": {State: pipeline.Done}}},
		Tags: []files.Tag{{Name: "aluguel", Source: "user"}, {Name: "reajuste", Source: "ai"},
			{Name: "2023", Source: "user"}, {Name: "multa", Source: "ai", Rejected: true}},
		FavoritedBy: []uuid.UUID{uuid.MustParse("018f3b5e-7c1a-7000-8000-0000000000b2")},
		Analysis: &analysis.Analysis{
			Title: "Contrato de locação", Summary: "Contrato de locação do apartamento com reajuste anual pelo IGP-M.",
			Category: "legal", DocType: "contract", Language: "pt-BR",
			Entities: analysis.Entities{People: []string{"Maria Souza"}, Organizations: []string{"Imobiliária Central"},
				Places: []string{"São Paulo"}},
			KeyDates:    []analysis.KeyDate{{Date: "2023-03-01", Label: "start"}},
			Amounts:     []analysis.Amount{{Value: 2500, Currency: "BRL", Label: "rent"}},
			Sensitivity: "financial", Model: "chat-model",
		},
		Notes: []notes.Note{
			{ID: uuid.MustParse("018f3b5e-7c1a-7000-8000-0000000000d2"), Kind: "text",
				Text: "lembrar de renegociar o reajuste em março", CreatedAt: at("2026-11-03T09:00:00Z")},
			{ID: uuid.MustParse("018f3b5e-7c1a-7000-8000-0000000000d1"), Kind: "voice",
				Text: "esse é o contrato do apartamento", CreatedAt: at("2026-11-02T09:00:00Z")},
		},
	}
}

const wantCard = "contrato-aluguel.pdf\n" +
	"/Documentos/2023/contrato-aluguel.pdf\n" +
	"Title: Contrato de locação\n" +
	"Summary: Contrato de locação do apartamento com reajuste anual pelo IGP-M.\n" +
	"Category: legal\n" +
	"Tags: 2023, aluguel, reajuste\n" +
	"People: Maria Souza\n" +
	"Organizations: Imobiliária Central\n" +
	"Places: São Paulo\n" +
	"Notes:\n" +
	"esse é o contrato do apartamento\n" +
	"lembrar de renegociar o reajuste em março"

func TestCardPointIDIsFixed(t *testing.T) {
	n := uuid.MustParse("018f3b5e-7c1a-7000-8000-000000000001")
	if got := index.CardPointID(n); got != uuid.MustParse("fd8cd84f-af8c-5b67-a088-b31e66c20d0a") {
		t.Errorf("CardPointID = %s; the namespace or the derivation changed", got)
	}
}

func TestCardText(t *testing.T) {
	if got := index.CardText(sampleDoc()); got != wantCard {
		t.Errorf("CardText:\n%s\nwant:\n%s", got, wantCard)
	}
	bare := index.FileDoc{Name: "IMG_2034.JPG", Path: "/Fotos/IMG_2034.JPG"}
	if got := index.CardText(bare); got != "IMG_2034.JPG\n/Fotos/IMG_2034.JPG" {
		t.Errorf("card without analysis = %q", got)
	}
	long := index.FileDoc{Name: "x.txt", Path: "/x.txt", Notes: []notes.Note{{Text: strings.Repeat("á", 20000)}}}
	card := index.CardText(long)
	if n := utf8.RuneCountInString(card); n != index.CardMaxRunes || !strings.HasPrefix(card, "x.txt\n/x.txt\nNotes:\n") {
		t.Errorf("capped card: %d runes, starts %q", n, card[:20])
	}
}

func TestChunkTextHashAndTokens(t *testing.T) {
	if got := index.ChunkText(pipeline.Chunk{Heading: "Cláusula 5", Text: "Do reajuste"}); got != "Cláusula 5\nDo reajuste" {
		t.Errorf("ChunkText = %q", got)
	}
	if got := index.ChunkText(pipeline.Chunk{Text: "só texto"}); got != "só texto" {
		t.Errorf("ChunkText without heading = %q", got)
	}
	if got := index.ContentHash("abc"); got != "ba7816bf8f01cfea414140de5dae2223" {
		t.Errorf("ContentHash = %q", got)
	}
	for in, want := range map[string]int{"": 0, "abcd": 1, "abcde": 2} {
		if got := index.EstimateTokens(in); got != want {
			t.Errorf("EstimateTokens(%q) = %d, want %d", in, got, want)
		}
	}
}

func TestFilePayload(t *testing.T) {
	d := sampleDoc()
	m := index.Model{ID: uuid.New(), Family: "fake-embed", Dimension: 64, FormatVersion: "1"}
	p := index.FilePayload(d, wantCard, m, 42)
	want := map[string]any{
		"space_id": "018f3b5e-7c1a-7000-8000-0000000000aa", "node_id": "018f3b5e-7c1a-7000-8000-000000000001",
		"name": "contrato-aluguel.pdf", "title": "Contrato de locação", "extension": "pdf",
		"mime": "application/pdf", "media_kind": "document", "path": "/Documentos/2023/contrato-aluguel.pdf",
		"folder_id": "018f3b5e-7c1a-7000-8000-0000000000a1",
		"ancestors": []string{"018f3b5e-7c1a-7000-8000-0000000000a0", "018f3b5e-7c1a-7000-8000-0000000000a1"},
		"category":  "legal", "doc_type": "contract", "language": "pt-BR",
		"tags": []string{"2023", "aluguel", "reajuste"}, "tags_user": []string{"2023", "aluguel"}, "tags_ai": []string{"reajuste"},
		"trashed": false, "has_notes": true, "notes_count": int64(2),
		"created_at": "2026-11-01T10:00:00Z", "updated_at": "2026-11-02T11:00:00Z", "client_mtime": "2023-03-01T08:00:00Z",
		"size": int64(1234), "sha256": "ab12", "version_id": "018f3b5e-7c1a-7000-8000-0000000000c1", "version_no": int64(3),
		"owner_id": "018f3b5e-7c1a-7000-8000-0000000000b1", "favorited_by": []string{"018f3b5e-7c1a-7000-8000-0000000000b2"},
		"summary": "Contrato de locação do apartamento com reajuste anual pelo IGP-M.",
		"entities": map[string]any{"people": []string{"Maria Souza"}, "organizations": []string{"Imobiliária Central"},
			"places": []string{"São Paulo"}, "products": []string{}},
		"key_dates":   []map[string]any{{"date": "2023-03-01", "label": "start"}},
		"amounts":     []map[string]any{{"value": 2500.0, "currency": "BRL", "label": "rent"}},
		"sensitivity": "financial", "pages": int64(12),
		"pipeline_status": "ready", "pipeline_stages": map[string]any{"probe": "done", "analyze": "done"},
		"analysis_model": "chat-model", "embed_model": "fake-embed", "embed_dimension": int64(64),
		"schema_version": int64(index.SchemaVersion), "card_text": wantCard, "seq": int64(42),
	}
	for k, v := range want {
		if !reflect.DeepEqual(p[k], v) {
			t.Errorf("%s = %#v, want %#v", k, p[k], v)
		}
	}
	for _, k := range []string{"trashed_at", "captured_at", "location", "duration_ms", "width", "height", "suggested_name"} {
		if _, ok := p[k]; ok {
			t.Errorf("%s must be absent when unknown: %#v", k, p[k])
		}
	}
	unlabeled := sampleDoc()
	unlabeled.MediaKind, unlabeled.Category = "", ""
	for k, v := range index.FilePayload(unlabeled, wantCard, m, 42) {
		if k == "media_kind" || k == "category" {
			t.Errorf("%s must be absent until it is known: %#v", k, v)
		}
	}
	d.Probe.Latitude, d.Probe.Longitude = ptr(-23.5), ptr(-46.6)
	if loc := index.FilePayload(d, wantCard, m, 42)["location"]; !reflect.DeepEqual(loc, map[string]any{"lat": -23.5, "lon": -46.6}) {
		t.Errorf("location = %#v", loc)
	}
	if _, err := index.PayloadValues(p); err != nil {
		t.Errorf("PayloadValues: %v", err)
	}
}

func TestChunkPayloads(t *testing.T) {
	d := sampleDoc()
	fields := index.ChunkFields(d, 42)
	c := pipeline.Chunk{ID: uuid.New(), NodeID: d.NodeID, VersionID: &d.Version.ID, Kind: pipeline.ChunkContent,
		Ordinal: 2, Heading: "Cláusula 5", Text: "Do reajuste anual", Locator: pipeline.Locator{Page: ptr(3)}}
	p := index.ChunkPayload(d, c, 42)
	for k, v := range fields {
		if !reflect.DeepEqual(p[k], v) {
			t.Errorf("%s = %#v, want the file's %#v", k, p[k], v)
		}
	}
	own := map[string]any{"kind": "content", "ordinal": int64(2), "heading": "Cláusula 5", "text": "Do reajuste anual",
		"locator": map[string]any{"page": int64(3)}, "version_id": d.Version.ID.String()}
	for k, v := range own {
		if !reflect.DeepEqual(p[k], v) {
			t.Errorf("%s = %#v, want %#v", k, p[k], v)
		}
	}
	for _, k := range []string{"summary", "card_text", "favorited_by", "note_id"} {
		if _, ok := p[k]; ok {
			t.Errorf("a chunk point must not carry %s", k)
		}
	}
	card := index.CardChunkPayload(d, wantCard, 42)
	if card["kind"] != "card" || card["text"] != wantCard || card["ordinal"] != int64(0) ||
		!reflect.DeepEqual(card["locator"], map[string]any{}) || card["name"] != "contrato-aluguel.pdf" {
		t.Errorf("card chunk payload = %#v", card)
	}
}

func TestPayloadSanitizesInvalidUTF8(t *testing.T) {
	d := sampleDoc()
	d.Name = "bad\xffname.pdf"
	c := pipeline.Chunk{ID: uuid.New(), Kind: pipeline.ChunkContent, Text: "texto\xfe quebrado"}
	p := index.ChunkPayload(d, c, 1)
	if p["name"] != "bad�name.pdf" || p["text"] != "texto� quebrado" {
		t.Errorf("name = %q, text = %q", p["name"], p["text"])
	}
	if _, err := index.PayloadValues(p); err != nil {
		t.Errorf("PayloadValues: %v", err)
	}
	if _, err := index.PayloadValues(map[string]any{"x": "raw\xff"}); err != nil {
		t.Errorf("PayloadValues must clean strings itself: %v", err)
	}
}
