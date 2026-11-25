// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package samples

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"fmt"
	"strings"
	"time"
)

// DOCXInfo fills docProps/core.xml; empty fields are left out.
type DOCXInfo struct {
	Title   string
	Author  string
	Created time.Time
}

// DOCXParagraph is one paragraph; Heading 1 or 2 gives it the matching heading style.
type DOCXParagraph struct {
	Heading int
	Text    string
}

// docxModified is the date of every part of a generated DOCX.
var docxModified = time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC)

const (
	xmlHeader = `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>` + "\n"
	nsW       = "http://schemas.openxmlformats.org/wordprocessingml/2006/main"
	nsRels    = "http://schemas.openxmlformats.org/package/2006/relationships"
)

// DOCX returns a minimal Word document: [Content_Types].xml, _rels/.rels, word/document.xml,
// word/_rels/document.xml.rels, word/styles.xml and docProps/core.xml, in this order, deflated,
// all dated 2024-01-01T00:00:00Z. The same input always gives the same bytes.
func DOCX(info DOCXInfo, paragraphs ...DOCXParagraph) []byte {
	parts := []struct{ name, body string }{
		{"[Content_Types].xml", `<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types">` +
			`<Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/>` +
			`<Default Extension="xml" ContentType="application/xml"/>` +
			`<Override PartName="/word/document.xml" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.document.main+xml"/>` +
			`<Override PartName="/word/styles.xml" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.styles+xml"/>` +
			`<Override PartName="/docProps/core.xml" ContentType="application/vnd.openxmlformats-package.core-properties+xml"/>` +
			`</Types>`},
		{"_rels/.rels", `<Relationships xmlns="` + nsRels + `">` +
			`<Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/officeDocument" Target="word/document.xml"/>` +
			`<Relationship Id="rId2" Type="http://schemas.openxmlformats.org/package/2006/relationships/metadata/core-properties" Target="docProps/core.xml"/>` +
			`</Relationships>`},
		{"word/document.xml", documentXML(paragraphs)},
		{"word/_rels/document.xml.rels", `<Relationships xmlns="` + nsRels + `">` +
			`<Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/styles" Target="styles.xml"/>` +
			`</Relationships>`},
		{"word/styles.xml", `<w:styles xmlns:w="` + nsW + `">` +
			`<w:style w:type="paragraph" w:default="1" w:styleId="Normal"><w:name w:val="Normal"/></w:style>` +
			headingStyle(1, 32) + headingStyle(2, 26) +
			`</w:styles>`},
		{"docProps/core.xml", coreXML(info)},
	}
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, p := range parts {
		w, err := zw.CreateHeader(&zip.FileHeader{Name: p.name, Method: zip.Deflate, Modified: docxModified})
		if err == nil {
			_, err = w.Write([]byte(xmlHeader + p.body))
		}
		if err != nil {
			panic(fmt.Sprintf("samples: docx part %s: %v", p.name, err)) // writing to memory does not fail
		}
	}
	if err := zw.Close(); err != nil {
		panic(fmt.Sprintf("samples: docx: %v", err))
	}
	return buf.Bytes()
}

// documentXML is word/document.xml: one paragraph per entry, headings with their style.
func documentXML(paragraphs []DOCXParagraph) string {
	var b strings.Builder
	b.WriteString(`<w:document xmlns:w="` + nsW + `"><w:body>`)
	for _, p := range paragraphs {
		b.WriteString("<w:p>")
		if p.Heading == 1 || p.Heading == 2 {
			fmt.Fprintf(&b, `<w:pPr><w:pStyle w:val="Heading%d"/></w:pPr>`, p.Heading)
		}
		b.WriteString(`<w:r><w:t xml:space="preserve">` + escapeXML(p.Text) + `</w:t></w:r></w:p>`)
	}
	b.WriteString(`<w:sectPr><w:pgSz w:w="12240" w:h="15840"/></w:sectPr></w:body></w:document>`)
	return b.String()
}

// headingStyle is the style of a heading level, bold at size half-points.
func headingStyle(level, size int) string {
	return fmt.Sprintf(`<w:style w:type="paragraph" w:styleId="Heading%d"><w:name w:val="heading %d"/><w:basedOn w:val="Normal"/>`+
		`<w:pPr><w:outlineLvl w:val="%d"/></w:pPr><w:rPr><w:b/><w:sz w:val="%d"/></w:rPr></w:style>`, level, level, level-1, size)
}

// coreXML is docProps/core.xml with the title, the author and the creation date that are set.
func coreXML(info DOCXInfo) string {
	var b strings.Builder
	b.WriteString(`<cp:coreProperties xmlns:cp="http://schemas.openxmlformats.org/package/2006/metadata/core-properties"` +
		` xmlns:dc="http://purl.org/dc/elements/1.1/" xmlns:dcterms="http://purl.org/dc/terms/"` +
		` xmlns:xsi="http://www.w3.org/2001/XMLSchema-instance">`)
	if info.Title != "" {
		b.WriteString("<dc:title>" + escapeXML(info.Title) + "</dc:title>")
	}
	if info.Author != "" {
		b.WriteString("<dc:creator>" + escapeXML(info.Author) + "</dc:creator>")
	}
	if !info.Created.IsZero() {
		b.WriteString(`<dcterms:created xsi:type="dcterms:W3CDTF">` + info.Created.UTC().Format(time.RFC3339) + "</dcterms:created>")
	}
	b.WriteString("</cp:coreProperties>")
	return b.String()
}

func escapeXML(s string) string {
	var b strings.Builder
	_ = xml.EscapeText(&b, []byte(s)) // a strings.Builder never fails
	return b.String()
}
