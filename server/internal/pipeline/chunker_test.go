// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package pipeline_test

import (
	"reflect"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/syvoray/sfm/server/internal/notes"
	"github.com/syvoray/sfm/server/internal/pipeline"
)

func TestEstimateTokens(t *testing.T) {
	for s, want := range map[string]int{"": 0, "abc": 1, "abcd": 2, "ação": 2} {
		if got := pipeline.EstimateTokens(s); got != want {
			t.Errorf("EstimateTokens(%q) = %d, want %d", s, got, want)
		}
	}
}

func TestTextBudget(t *testing.T) {
	cases := []struct {
		max     int
		heading string
		want    int
	}{
		{0, "", 400}, {8192, "x", 400}, {64, "Título bem comprido da seção", 21}, {40, "abc", 16},
	}
	for _, tc := range cases {
		if got := pipeline.TextBudget(tc.max, tc.heading); got != tc.want {
			t.Errorf("TextBudget(%d, %q) = %d, want %d", tc.max, tc.heading, got, tc.want)
		}
	}
}

func TestSections(t *testing.T) {
	md := "# Contrato\n\nCláusula 1. O aluguel é de R$ 2.500,00.\n\n## Prazo ##\n\nDoze meses.\n\n```bash\n# not a heading\necho ok\n```\n"
	secs, last := pipeline.Sections(md, "")
	want := []pipeline.Section{
		{Heading: "Contrato", Text: "Cláusula 1. O aluguel é de R$ 2.500,00."},
		{Heading: "Prazo", Text: "Doze meses.\n\n```bash\n# not a heading\necho ok\n```"},
	}
	if !reflect.DeepEqual(secs, want) || last != "Prazo" {
		t.Errorf("got %q last %q", secs, last)
	}
	if secs, last := pipeline.Sections("Assinaturas.", "Prazo"); !reflect.DeepEqual(secs, []pipeline.Section{{Heading: "Prazo", Text: "Assinaturas."}}) || last != "Prazo" {
		t.Errorf("carried heading: %q last %q", secs, last)
	}
	if secs, last := pipeline.Sections("texto\n# Só título", ""); !reflect.DeepEqual(secs, []pipeline.Section{{Text: "texto"}}) || last != "Só título" {
		t.Errorf("trailing heading: %q last %q", secs, last)
	}
}

func TestSplitText(t *testing.T) {
	sentences := "O aluguel é de R$ 2.500,00. O prazo é de doze meses. O reajuste é anual pelo IGP-M. As partes elegem o foro de Santos."
	cases := []struct {
		name         string
		text         string
		max, overlap int
		want         []string
	}{
		{"paragraph break", "Um parágrafo de abertura, com algumas palavras.\n\nOutro parágrafo depois dele.", 20, 0,
			[]string{"Um parágrafo de abertura, com algumas palavras.", "Outro parágrafo depois dele."}},
		{"sentence ends", sentences, 20, 0,
			[]string{"O aluguel é de R$ 2.500,00. O prazo é de doze meses.", "O reajuste é anual pelo IGP-M.", "As partes elegem o foro de Santos."}},
		{"overlap from a word start", sentences, 20, 5,
			[]string{"O aluguel é de R$ 2.500,00. O prazo é de doze meses.", "de doze meses. O reajuste é anual pelo IGP-M.", "pelo IGP-M. As partes elegem o foro de Santos."}},
		{"spaces", strings.Repeat("palavra ", 12), 10, 0,
			[]string{"palavra palavra palavra", "palavra palavra palavra", "palavra palavra palavra", "palavra palavra palavra"}},
		{"rune boundary", strings.Repeat("ç", 20), 5, 0, []string{"ççççççç", "ççççççç", "çççççç"}},
		{"trimmed", "  só isto  ", 400, 60, []string{"só isto"}},
		{"blank", " \n ", 400, 60, nil},
	}
	for _, tc := range cases {
		got := pipeline.SplitText(tc.text, tc.max, tc.overlap)
		if !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%s:\ngot  %q\nwant %q", tc.name, got, tc.want)
		}
		for _, p := range got {
			if pipeline.EstimateTokens(p) > max(tc.max, 4) {
				t.Errorf("%s: piece %q is over the budget", tc.name, p)
			}
		}
	}
}

func TestBuildChunks(t *testing.T) {
	in := pipeline.ChunkInput{
		Text: &pipeline.TextDoc{Pages: []pipeline.TextPage{
			{Page: 1, Text: "# Contrato\n\nCláusula 1. O aluguel é de R$ 2.500,00.\n\n## Prazo\n\nDoze meses."},
			{Page: 2, Text: "Assinaturas."},
			{Page: 3, NeedsVision: true},
		}},
		Markdown: true,
		Transcript: &pipeline.Transcript{Segments: []pipeline.TranscriptSegment{
			{StartMS: 0, EndMS: 20000, Text: "bom dia"}, {StartMS: 20000, EndMS: 50000, Text: "vamos começar"},
			{StartMS: 50000, EndMS: 90000, Text: "primeiro item"}, {StartMS: 90000, EndMS: 95000, Text: "  "},
		}},
		Visual: &pipeline.Visual{Items: []pipeline.VisualItem{
			{Page: intp(3), Caption: "Página escaneada", VisibleText: "Recebi R$ 2.500,00"},
			{StartMS: i64p(0), EndMS: i64p(60000), Description: "Praia com barco.", Objects: []string{"caminhar", "acenar"}},
		}},
	}
	page := func(n int) pipeline.Locator { return pipeline.Locator{Page: intp(n)} }
	span := func(a, b int64) pipeline.Locator { return pipeline.Locator{StartMS: i64p(a), EndMS: i64p(b)} }
	want := []pipeline.Chunk{
		{Kind: pipeline.ChunkContent, Ordinal: 0, Heading: "Contrato", Text: "Cláusula 1. O aluguel é de R$ 2.500,00.", Locator: page(1)},
		{Kind: pipeline.ChunkContent, Ordinal: 1, Heading: "Prazo", Text: "Doze meses.", Locator: page(1)},
		{Kind: pipeline.ChunkContent, Ordinal: 2, Heading: "Prazo", Text: "Assinaturas.", Locator: page(2)},
		{Kind: pipeline.ChunkTranscript, Ordinal: 3, Text: "bom dia vamos começar", Locator: span(0, 50000)},
		{Kind: pipeline.ChunkTranscript, Ordinal: 4, Text: "primeiro item", Locator: span(50000, 90000)},
		{Kind: pipeline.ChunkVisual, Ordinal: 5, Text: "Página escaneada\nRecebi R$ 2.500,00", Locator: page(3)},
		{Kind: pipeline.ChunkVisual, Ordinal: 6, Text: "Praia com barco.\ncaminhar, acenar", Locator: span(0, 60000)},
	}
	if got := pipeline.BuildChunks(in); !reflect.DeepEqual(got, want) {
		t.Errorf("got  %+v\nwant %+v", got, want)
	}
	plain := pipeline.BuildChunks(pipeline.ChunkInput{Text: in.Text})
	if len(plain) != 2 || plain[0].Heading != "" || !strings.HasPrefix(plain[0].Text, "# Contrato\n\nCláusula 1.") {
		t.Errorf("without Markdown the # lines are text: %+v", plain)
	}
}

func TestBuildChunksRespectsTheEmbeddingLimit(t *testing.T) {
	long := strings.Repeat("Uma frase de teste. ", 40)
	got := pipeline.BuildChunks(pipeline.ChunkInput{
		Text:     &pipeline.TextDoc{Pages: []pipeline.TextPage{{Page: 1, Text: "# Título bem comprido da seção\n\n" + long}}},
		Markdown: true, MaxTokens: 64,
	})
	if len(got) != 20 {
		t.Errorf("%d chunks, want 20", len(got))
	}
	for _, c := range got {
		if pipeline.EstimateTokens(c.Heading)+pipeline.EstimateTokens(c.Text) > 64-pipeline.EmbedMarginTokens {
			t.Errorf("chunk over the embedding limit: %q", c.Text)
		}
	}
}

func TestNoteChunks(t *testing.T) {
	id := uuid.MustParse("018f3b5e-7c1a-7000-8000-0000000000aa")
	n := notes.Note{ID: id, Kind: notes.KindText, Text: "  Contrato do apartamento da praia; reajuste em março.  "}
	want := []pipeline.Chunk{{Kind: pipeline.ChunkNote, Text: "Contrato do apartamento da praia; reajuste em março.", Locator: pipeline.Locator{NoteID: &id}}}
	if got := pipeline.NoteChunks(n, 0); !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v", got)
	}
	if got := pipeline.NoteChunks(notes.Note{ID: id, Kind: notes.KindVoice}, 0); got != nil {
		t.Errorf("a voice note without transcript has no chunk: %+v", got)
	}
}

func TestSectionsEdges(t *testing.T) {
	// A fence closes only with its own character: the ~~~ line is code, and so is the # after it.
	secs, last := pipeline.Sections("```\n~~~\n# not a heading\n```\n# Real", "")
	if want := []pipeline.Section{{Text: "```\n~~~\n# not a heading\n```"}}; !reflect.DeepEqual(secs, want) || last != "Real" {
		t.Errorf("fences: %q last %q", secs, last)
	}
	long := strings.Repeat("é", 150) // 300 bytes
	if _, last := pipeline.Sections("# "+long, ""); len(last) != pipeline.MaxHeadingBytes || !utf8.ValidString(last) {
		t.Errorf("a long heading is cut to %d bytes on a rune boundary: %d bytes, valid %v", pipeline.MaxHeadingBytes, len(last), utf8.ValidString(last))
	}
	if secs, _ := pipeline.Sections("# Título\r\ntexto\r\n", ""); len(secs) != 1 || secs[0].Heading != "Título" {
		t.Errorf("CRLF heading: %q", secs)
	}
}
