// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package extract_test

import (
	"context"
	"errors"
	"image/jpeg"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/syvoray/sfm/server/internal/extract"
	"github.com/syvoray/sfm/server/internal/testutil/exttool"
	"github.com/syvoray/sfm/server/internal/testutil/samples"
)

// tools is the zero Tools: toolrun's default limits. The media tests of Task 7 use it too.
var tools extract.Tools

func pdfFile(t *testing.T, name string, pdf []byte) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(p, pdf, 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestPDFTextFlagsPagesWithoutText(t *testing.T) {
	exttool.Require(t, "pdftotext")
	p := pdfFile(t, "mixed.pdf", samples.TextPDF(samples.PDFInfo{},
		samples.PDFPage{Lines: []string{"Contrato de locação", "Cláusula 1 - O aluguel é de R$ 2.500,00 por mês."}},
		samples.PDFPage{Scanned: true},
		samples.PDFPage{Lines: []string{"- 3 -"}},
		samples.PDFPage{Lines: []string{"Only page."}}))
	pages, truncated, err := tools.PDFText(context.Background(), p, extract.MaxTextBytes)
	if err != nil || truncated {
		t.Fatalf("truncated=%v err=%v", truncated, err)
	}
	if len(pages) != 4 {
		t.Fatalf("got %d pages, want 4: %+v", len(pages), pages)
	}
	if !strings.Contains(pages[0].Text, "Contrato de locação") || !strings.Contains(pages[0].Text, "R$ 2.500,00 por mês") || pages[0].NeedsVision {
		t.Errorf("page 1 = %+v", pages[0])
	}
	for i, want := range []bool{false, true, true, false} {
		if pages[i].Number != i+1 || pages[i].NeedsVision != want {
			t.Errorf("page %d = %+v, NeedsVision want %v", i+1, pages[i], want)
		}
	}
}

func TestPDFTextTruncates(t *testing.T) {
	exttool.Require(t, "pdftotext")
	p := pdfFile(t, "long.pdf", samples.TextPDF(samples.PDFInfo{},
		samples.PDFPage{Lines: []string{"first page with enough text"}},
		samples.PDFPage{Lines: []string{"second page with enough text"}}))
	pages, truncated, err := tools.PDFText(context.Background(), p, 12)
	if err != nil || !truncated || len(pages) != 1 || len(pages[0].Text) > 12 {
		t.Errorf("pages=%+v truncated=%v err=%v", pages, truncated, err)
	}
}

func TestPDFTextUnreadableFiles(t *testing.T) {
	exttool.Require(t, "pdftotext")
	dir := t.TempDir()
	if err := samples.WriteAll(dir); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"corrupt.pdf", "empty.pdf"} {
		if _, _, err := tools.PDFText(context.Background(), filepath.Join(dir, name), extract.MaxTextBytes); !errors.Is(err, extract.ErrUnparseable) {
			t.Errorf("%s: err = %v, want ErrUnparseable", name, err)
		}
	}
}

func TestRenderPDFPage(t *testing.T) {
	exttool.Require(t, "pdftoppm")
	p := pdfFile(t, "scan.pdf", samples.TextPDF(samples.PDFInfo{}, samples.PDFPage{Lines: []string{"cover"}}, samples.PDFPage{Scanned: true}))
	dst := filepath.Join(t.TempDir(), "p2.jpg")
	if err := tools.RenderPDFPage(context.Background(), p, 2, 768, dst); err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(dst)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	cfg, err := jpeg.DecodeConfig(f)
	if err != nil {
		t.Fatal(err)
	}
	// US Letter is 612x792 points: the long side becomes 768 and the short one about 593.
	if cfg.Height != 768 || cfg.Width < 590 || cfg.Width > 596 {
		t.Errorf("rendered %dx%d, want about 593x768", cfg.Width, cfg.Height)
	}
	if err := tools.RenderPDFPage(context.Background(), p, 9, 768, dst); !errors.Is(err, extract.ErrUnparseable) {
		t.Errorf("page 9 of 2: err = %v, want ErrUnparseable", err)
	}
}
