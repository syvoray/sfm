// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package extract_test

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/syvoray/sfm/server/internal/extract"
)

func writeTemp(t *testing.T, b []byte) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "f")
	if err := os.WriteFile(p, b, 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestReadTextEncodings(t *testing.T) {
	cases := []struct {
		name string
		in   []byte
		want string
	}{
		{"utf-8", []byte("Olá, mundo\n"), "Olá, mundo\n"},
		{"utf-8 with BOM, CRLF and CR", []byte("\xef\xbb\xbfOlá\r\nmundo\rfim"), "Olá\nmundo\nfim"},
		{"utf-16 LE with BOM", []byte{0xFF, 0xFE, 'O', 0, 'l', 0, 0xE1, 0, '\n', 0}, "Olá\n"},
		{"utf-16 BE with BOM", []byte{0xFE, 0xFF, 0, 'O', 0, 'k'}, "Ok"},
		{"windows-1252", []byte("Caf\xe9 \x93quoted\x94 \x80 5"), "Café “quoted” € 5"},
		{"empty", nil, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, truncated, err := extract.ReadText(writeTemp(t, tc.in), extract.MaxTextBytes)
			if err != nil || truncated || got != tc.want {
				t.Errorf("got %q truncated=%v err=%v, want %q", got, truncated, err, tc.want)
			}
		})
	}
}

func TestReadTextRejectsBinary(t *testing.T) {
	p := writeTemp(t, []byte("\x7fELF\x02\x01\x01\x00\x00\x00rest"))
	if _, _, err := extract.ReadText(p, extract.MaxTextBytes); !errors.Is(err, extract.ErrUnparseable) {
		t.Errorf("err = %v, want ErrUnparseable", err)
	}
}

func TestReadTextTruncatesOnRuneBoundary(t *testing.T) {
	p := writeTemp(t, []byte(strings.Repeat("ação ", 10))) // 7 bytes per repetition
	got, truncated, err := extract.ReadText(p, 9)          // byte 9 is the first half of "ç"
	if err != nil || !truncated || got != "ação a" {
		t.Errorf("got %q truncated=%v err=%v, want %q", got, truncated, err, "ação a")
	}
}

func TestReadTextLongUTF8StaysUTF8(t *testing.T) {
	p := writeTemp(t, []byte(strings.Repeat("coração ", 20000)))
	got, truncated, err := extract.ReadText(p, 1000)
	if err != nil || !truncated || !utf8.ValidString(got) || len(got) > 1000 || !strings.HasPrefix(got, "coração coração") {
		t.Errorf("got %d bytes %q... truncated=%v err=%v", len(got), got[:min(len(got), 30)], truncated, err)
	}
}

func TestReader(t *testing.T) {
	cases := []struct{ mime, kind, want string }{
		{"application/pdf", "document", "pdf"},
		{"text/plain; charset=utf-8", "document", "text"},
		{"text/markdown", "document", "text"},
		{"text/x-go", "code", "text"},
		{"text/csv", "data", "text"},
		{"application/json", "data", "text"},
		{"application/x-yaml", "code", "text"},
		{"text/html", "document", "tika"},
		{"application/rtf", "document", "tika"},
		{"application/vnd.openxmlformats-officedocument.wordprocessingml.document", "document", "tika"},
		{"application/vnd.ms-excel", "data", "tika"},
		{"message/rfc822", "document", "tika"},
		{"application/epub+zip", "document", "tika"},
		{"image/png", "image", ""},
		{"video/mp4", "video", ""},
		{"application/zip", "archive", ""},
		{"application/octet-stream", "other", ""},
	}
	for _, tc := range cases {
		if got := extract.Reader(tc.mime, tc.kind); got != tc.want {
			t.Errorf("Reader(%q, %q) = %q, want %q", tc.mime, tc.kind, got, tc.want)
		}
	}
}

// A NUL past the first 8 KiB is no sign of a binary file (logs hold them), but PostgreSQL refuses it.
func TestReadTextDropsNULsPastTheSniff(t *testing.T) {
	content := strings.Repeat("2026-11-23 12:00:00 INFO request served\n", 300) + "\x00\x00" + "fim\n"
	got, _, err := extract.ReadText(writeTemp(t, []byte(content)), extract.MaxTextBytes)
	if err != nil || strings.Contains(got, "\x00") || !strings.HasSuffix(got, "fim\n") {
		t.Errorf("err %v, NUL left: %v", err, strings.Contains(got, "\x00"))
	}
}
