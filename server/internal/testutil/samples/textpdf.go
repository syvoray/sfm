// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package samples

import (
	"bytes"
	"fmt"
	"strings"
)

// PDFPage is one page of a generated PDF. A Scanned page has no text layer: it only paints a
// rectangle, the way a scanned page only carries an image.
type PDFPage struct {
	Lines   []string
	Scanned bool
}

// PDFInfo fills the document information dictionary; empty fields are left out.
type PDFInfo struct {
	Title  string
	Author string
}

// textPDFCreated is the /CreationDate of every TextPDF.
const textPDFCreated = "D:20240315120000Z"

// TextPDF returns a minimal valid PDF 1.4 with chosen text per page and pages without a text
// layer: US Letter pages, Helvetica 12 pt with WinAnsiEncoding (Latin-1 text such as "ação"
// survives), one content stream per page, a classic xref table and /CreationDate
// (D:20240315120000Z). The same input always gives the same bytes.
//
// Objects: 1 catalog, 2 page tree, 3 font, 4 Info, then for page i the page 5+2i and its
// content stream 6+2i.
func TextPDF(info PDFInfo, pages ...PDFPage) []byte {
	var objects []string
	kids := make([]string, len(pages))
	for i := range pages {
		kids[i] = fmt.Sprintf("%d 0 R", 5+2*i)
	}
	objects = append(objects,
		"<< /Type /Catalog /Pages 2 0 R >>",
		fmt.Sprintf("<< /Type /Pages /Kids [%s] /Count %d >>", strings.Join(kids, " "), len(pages)),
		"<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica /Encoding /WinAnsiEncoding >>",
		infoDict(info),
	)
	for i, p := range pages {
		objects = append(objects,
			fmt.Sprintf("<< /Type /Page /Parent 2 0 R /MediaBox [0 0 612 792] /Resources << /Font << /F1 3 0 R >> >> /Contents %d 0 R >>", 6+2*i),
			contentStream(p))
	}
	var b bytes.Buffer
	b.WriteString("%PDF-1.4\n%\xe2\xe3\xcf\xd3\n")
	offsets := make([]int, len(objects))
	for i, body := range objects {
		offsets[i] = b.Len()
		fmt.Fprintf(&b, "%d 0 obj\n%s\nendobj\n", i+1, body)
	}
	xref := b.Len()
	fmt.Fprintf(&b, "xref\n0 %d\n0000000000 65535 f \n", len(objects)+1)
	for _, off := range offsets {
		fmt.Fprintf(&b, "%010d 00000 n \n", off)
	}
	fmt.Fprintf(&b, "trailer\n<< /Size %d /Root 1 0 R /Info 4 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(objects)+1, xref)
	return b.Bytes()
}

// infoDict is the Info dictionary: Title and Author when set, and the creation date.
func infoDict(info PDFInfo) string {
	var parts []string
	if info.Title != "" {
		parts = append(parts, "/Title "+pdfString(info.Title))
	}
	if info.Author != "" {
		parts = append(parts, "/Author "+pdfString(info.Author))
	}
	parts = append(parts, "/CreationDate ("+textPDFCreated+")")
	return "<< " + strings.Join(parts, " ") + " >>"
}

// contentStream is a page's stream object: its lines of text, or a painted rectangle for a
// scanned page.
func contentStream(p PDFPage) string {
	var c strings.Builder
	if p.Scanned {
		c.WriteString("0.2 0.4 0.8 rg\n100 400 300 200 re\nf\n")
	} else {
		c.WriteString("BT\n/F1 12 Tf\n14 TL\n72 720 Td\n")
		for _, line := range p.Lines {
			c.WriteString(pdfString(line) + " Tj\nT*\n")
		}
		c.WriteString("ET\n")
	}
	return fmt.Sprintf("<< /Length %d >>\nstream\n%sendstream", c.Len(), c.String())
}

// pdfString is s as a PDF literal string in WinAnsiEncoding: "(", ")" and "\" are escaped, runes 32
// to 126 pass as they are, 160 to 255 become three-digit octal escapes, anything else "?".
func pdfString(s string) string {
	var b strings.Builder
	b.WriteByte('(')
	for _, r := range s {
		switch {
		case r == '(' || r == ')' || r == '\\':
			b.WriteByte('\\')
			b.WriteRune(r)
		case r >= 32 && r <= 126:
			b.WriteRune(r)
		case r >= 160 && r <= 255:
			fmt.Fprintf(&b, "\\%03o", r)
		default:
			b.WriteByte('?')
		}
	}
	b.WriteByte(')')
	return b.String()
}
