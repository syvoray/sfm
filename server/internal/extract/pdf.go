// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package extract

import (
	"context"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/syvoray/sfm/server/internal/toolrun"
)

// Page is one page of extracted text.
type Page struct {
	Number      int // 1-based
	Text        string
	NeedsVision bool
}

// MinPageRunes: a page whose text has fewer non-space runes than this has no usable text layer
// and goes to the vision function.
const MinPageRunes = 8

// pdfTextOutput is the largest pdftotext output read.
const pdfTextOutput = 64 << 20

// PDFText runs `pdftotext -enc UTF-8 -eol unix <path> -` once (Base timeout, MaxOutput 64 MiB:
// more is ErrTooLarge) and splits the output at the form feed that ends every page. At most
// maxBytes of text are kept (cut on a rune boundary; later pages are dropped) and truncated reports
// it. A file pdftotext cannot open gives ErrUnparseable.
func (t Tools) PDFText(ctx context.Context, path string, maxBytes int) (pages []Page, truncated bool, err error) {
	out, err := toolrun.Run(ctx, "pdftotext", []string{"-enc", "UTF-8", "-eol", "unix", path, "-"}, t.opts(pdfTextOutput))
	if err != nil {
		return nil, false, toolErr(err)
	}
	parts := strings.Split(string(out), "\f")
	if last := parts[len(parts)-1]; strings.TrimSpace(last) == "" {
		parts = parts[:len(parts)-1] // the form feed after the last page
	}
	left := maxBytes
	for i, text := range parts {
		if len(text) > left {
			cut := left
			for cut > 0 && !utf8.RuneStart(text[cut]) {
				cut--
			}
			text, truncated = text[:cut], true
		}
		left -= len(text)
		text = StripNUL(text)
		pages = append(pages, Page{Number: i + 1, Text: text, NeedsVision: visibleRunes(text) < MinPageRunes})
		if truncated {
			break
		}
	}
	return pages, truncated, nil
}

// visibleRunes counts the runes of s that are not space.
func visibleRunes(s string) int {
	n := 0
	for _, r := range s {
		if !unicode.IsSpace(r) {
			n++
		}
	}
	return n
}

// RenderPDFPage writes page n as a JPEG whose longest side is maxEdge pixels (Base timeout):
// `pdftoppm -f n -l n -jpeg -scale-to maxEdge -singlefile <path> <dst without .jpg>`.
// A page that does not exist, or an unreadable file, gives ErrUnparseable.
func (t Tools) RenderPDFPage(ctx context.Context, path string, n, maxEdge int, dst string) error {
	page := strconv.Itoa(n)
	_, err := toolrun.Run(ctx, "pdftoppm", []string{"-f", page, "-l", page, "-jpeg", "-scale-to", strconv.Itoa(maxEdge),
		"-singlefile", path, strings.TrimSuffix(dst, ".jpg")}, t.opts(1<<20))
	return toolErr(err)
}
