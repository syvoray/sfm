// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package samples_test

import (
	"archive/zip"
	"bytes"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/syvoray/sfm/server/internal/testutil/samples"
)

// textPDFObjectOffsets returns, for a PDF written by samples.TextPDF, the offset of every object named in
// the xref table, after checking that startxref points at the table.
func textPDFObjectOffsets(t *testing.T, pdf []byte) []int {
	t.Helper()
	m := regexp.MustCompile(`startxref\n(\d+)\n%%EOF\n$`).FindSubmatch(pdf)
	if m == nil {
		t.Fatal("startxref trailer missing")
	}
	at, _ := strconv.Atoi(string(m[1]))
	lines := strings.Split(string(pdf[at:]), "\n")
	if lines[0] != "xref" {
		t.Fatalf("startxref points at %q, want the xref table", lines[0])
	}
	var first, count int
	if _, err := fmt.Sscanf(lines[1], "%d %d", &first, &count); err != nil || first != 0 {
		t.Fatalf("xref subsection header %q", lines[1])
	}
	var offs []int
	for i := 1; i < count; i++ {
		off, err := strconv.Atoi(lines[2+i][:10])
		if err != nil {
			t.Fatalf("xref entry %d: %q", i, lines[2+i])
		}
		offs = append(offs, off)
	}
	return offs
}

func TestTextPDFIsDeterministicAndWellFormed(t *testing.T) {
	gen := func() []byte {
		return samples.TextPDF(samples.PDFInfo{Title: "Rental contract", Author: "Ana Souza"},
			samples.PDFPage{Lines: []string{"Contrato de locação", "(parens) and \\ backslash"}},
			samples.PDFPage{Scanned: true})
	}
	pdf := gen()
	if !bytes.Equal(pdf, gen()) {
		t.Fatal("the same input gave different bytes")
	}
	if !bytes.HasPrefix(pdf, []byte("%PDF-1.4\n")) {
		t.Errorf("header missing: %q", pdf[:9])
	}
	offs := textPDFObjectOffsets(t, pdf)
	if len(offs) != 8 { // catalog, pages, font, info, then page + content stream per page
		t.Fatalf("%d objects, want 8", len(offs))
	}
	for i, off := range offs {
		if want := fmt.Sprintf("%d 0 obj\n", i+1); !bytes.HasPrefix(pdf[off:], []byte(want)) {
			t.Errorf("object %d: offset %d does not start %q", i+1, off, want)
		}
	}
	for _, m := range regexp.MustCompile(`<< /Length (\d+) >>\nstream\n`).FindAllSubmatchIndex(pdf, -1) {
		n, _ := strconv.Atoi(string(pdf[m[2]:m[3]]))
		if !bytes.HasPrefix(pdf[m[1]+n:], []byte("endstream")) {
			t.Errorf("stream at %d: /Length %d does not end at endstream", m[1], n)
		}
	}
	for _, want := range []string{
		`(Contrato de loca\347\343o) Tj`, `(\(parens\) and \\ backslash) Tj`,
		`/Title (Rental contract)`, `/Author (Ana Souza)`, `/CreationDate (D:20240315120000Z)`,
	} {
		if !bytes.Contains(pdf, []byte(want)) {
			t.Errorf("PDF lacks %q", want)
		}
	}
	if bytes.Count(pdf, []byte(" Tj\n")) != 2 {
		t.Error("the scanned page must not carry text operators")
	}
}

func TestDOCXIsDeterministicAndHasTheSixParts(t *testing.T) {
	gen := func() []byte {
		return samples.DOCX(samples.DOCXInfo{Title: "Annual report 2024", Author: "Ana Souza",
			Created: time.Date(2024, 3, 15, 12, 0, 0, 0, time.UTC)},
			samples.DOCXParagraph{Heading: 1, Text: "Relatório anual"},
			samples.DOCXParagraph{Text: "Este é o primeiro parágrafo & <único>."})
	}
	doc := gen()
	if !bytes.Equal(doc, gen()) {
		t.Fatal("the same input gave different bytes")
	}
	zr, err := zip.NewReader(bytes.NewReader(doc), int64(len(doc)))
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	parts := map[string]string{}
	for _, f := range zr.File {
		names = append(names, f.Name)
		rc, _ := f.Open()
		b, _ := io.ReadAll(rc)
		_ = rc.Close()
		parts[f.Name] = string(b)
	}
	want := []string{"[Content_Types].xml", "_rels/.rels", "word/document.xml",
		"word/_rels/document.xml.rels", "word/styles.xml", "docProps/core.xml"}
	if !slices.Equal(names, want) {
		t.Fatalf("parts = %v, want %v", names, want)
	}
	for part, sub := range map[string]string{
		"word/document.xml": `<w:pPr><w:pStyle w:val="Heading1"/></w:pPr><w:r><w:t xml:space="preserve">Relatório anual</w:t></w:r>`,
		"docProps/core.xml": `<dc:title>Annual report 2024</dc:title><dc:creator>Ana Souza</dc:creator><dcterms:created xsi:type="dcterms:W3CDTF">2024-03-15T12:00:00Z</dcterms:created>`,
	} {
		if !strings.Contains(parts[part], sub) {
			t.Errorf("%s lacks %q:\n%s", part, sub, parts[part])
		}
	}
	if !strings.Contains(parts["word/document.xml"], "Este é o primeiro parágrafo &amp; &lt;único&gt;.") {
		t.Errorf("text is not XML-escaped: %s", parts["word/document.xml"])
	}
}

func TestWriteAll(t *testing.T) {
	dir := t.TempDir()
	if err := samples.WriteAll(dir); err != nil {
		t.Fatal(err)
	}
	sizes := map[string]int64{}
	for _, name := range []string{"mixed.pdf", "text.pdf", "scan.pdf", "corrupt.pdf", "empty.pdf", "report.docx", "garbage.docx"} {
		st, err := os.Stat(filepath.Join(dir, name))
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		sizes[name] = st.Size()
	}
	if sizes["empty.pdf"] != 0 || sizes["corrupt.pdf"] != 32 || sizes["garbage.docx"] != 41 {
		t.Errorf("sizes = %v", sizes)
	}
	mixed, _ := os.ReadFile(filepath.Join(dir, "mixed.pdf"))
	if n := len(textPDFObjectOffsets(t, mixed)); n != 10 {
		t.Errorf("mixed.pdf has %d objects, want 10", n)
	}
}
