// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package samples

import (
	"fmt"
	"os"
	"path/filepath"
	"time"
)

// WriteAll writes the fixed sample set used by the start-up checks and by the poppler and Tika
// tests: mixed.pdf, text.pdf, scan.pdf, corrupt.pdf, empty.pdf, report.docx and garbage.docx.
func WriteAll(dir string) error {
	files := []struct {
		name string
		data []byte
	}{
		{"mixed.pdf", TextPDF(PDFInfo{Title: "Rental contract", Author: "Ana Souza"},
			PDFPage{Lines: []string{"Contrato de locação", "Cláusula 1 - O aluguel é de R$ 2.500,00 por mês.",
				"Second line (with parens) and a \\ backslash."}},
			PDFPage{Scanned: true},
			PDFPage{Lines: []string{"Page three has text again."}})},
		{"text.pdf", TextPDF(PDFInfo{}, PDFPage{Lines: []string{"Only page."}})},
		{"scan.pdf", TextPDF(PDFInfo{}, PDFPage{Scanned: true}, PDFPage{Scanned: true})},
		{"corrupt.pdf", []byte("%PDF-1.4\nthis is not a pdf body\n")},
		{"empty.pdf", []byte{}},
		{"report.docx", DOCX(DOCXInfo{Title: "Annual report 2024", Author: "Ana Souza", Created: time.Date(2024, 3, 15, 12, 0, 0, 0, time.UTC)},
			DOCXParagraph{Heading: 1, Text: "Relatório anual"},
			DOCXParagraph{Text: "Este é o primeiro parágrafo & <único>."},
			DOCXParagraph{Heading: 2, Text: "Finanças"},
			DOCXParagraph{Text: "A receita cresceu 12% em 2024."})},
		{"garbage.docx", []byte("PK\x03\x04 this is not really a zip file at all")},
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("samples: %w", err)
	}
	for _, f := range files {
		if err := os.WriteFile(filepath.Join(dir, f.name), f.data, 0o644); err != nil {
			return fmt.Errorf("samples: %w", err)
		}
	}
	return nil
}
