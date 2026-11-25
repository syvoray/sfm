// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package files_test

import (
	"strings"
	"testing"

	"github.com/syvoray/sfm/server/internal/files"
)

const decomposedRelatorio = "relatório.pdf" // "relatório.pdf" with o + U+0301, as macOS writes it

func TestNameKey(t *testing.T) {
	same := [][2]string{
		{"Relatório.PDF", decomposedRelatorio},
		{"STRASSE.txt", "straße.txt"},
		{"ﬁle.txt", "FILE.txt"}, // the "fi" ligature
		{"ΌΣΟΣ", "όσος"},
	}
	for _, p := range same {
		if files.NameKey(p[0]) != files.NameKey(p[1]) {
			t.Errorf("NameKey(%q) = %q, NameKey(%q) = %q; want equal", p[0], files.NameKey(p[0]), p[1], files.NameKey(p[1]))
		}
	}
	if files.NameKey("a.txt") == files.NameKey("b.txt") {
		t.Error("different names must have different keys")
	}
	// Plain Unicode folding has no Turkish rule: dotted capital I stays distinct from i.
	if files.NameKey("İstanbul") == files.NameKey("istanbul") {
		t.Error("İstanbul and istanbul must stay distinct")
	}
}

func TestCleanName(t *testing.T) {
	got, err := files.CleanName(decomposedRelatorio)
	if err != nil || got != "relatório.pdf" {
		t.Errorf("CleanName(decomposed) = %q, %v; want the NFC form", got, err)
	}
	for _, bad := range []string{"", ".", "..", "a/b", "a\x00b", "tab\there", "new\nline", "del\x7f", strings.Repeat("a", 256), "\xff\xfe"} {
		if _, err := files.CleanName(bad); codeOf(err) != "invalid_name" {
			t.Errorf("CleanName(%q) = %v, want invalid_name", bad, err)
		}
	}
	for _, ok := range []string{"a", " leading space", "trailing.", "日本語.txt", strings.Repeat("é", 127), `back\slash`, "...", ".hidden"} {
		if _, err := files.CleanName(ok); err != nil {
			t.Errorf("CleanName(%q) = %v, want it accepted", ok, err)
		}
	}
}
