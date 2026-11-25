// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package files

import (
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/cases"
	"golang.org/x/text/unicode/norm"

	"github.com/syvoray/sfm/server/internal/apperr"
)

// maxNameBytes is the longest name, in bytes of its NFC form: what every common file system takes.
const maxNameBytes = 255

// NameKey is the form names are compared in: NFC, Unicode case folding, NFC again. The macOS
// "relatório.pdf" (decomposed accent) and the Android "Relatório.PDF" have the same key.
func NameKey(name string) string {
	// A Caser keeps state: one per call, never shared between goroutines.
	return norm.NFC.String(cases.Fold().String(norm.NFC.String(name)))
}

// CleanName returns name in NFC, or apperr.Invalid "invalid_name" when it is empty, "." or "..",
// longer than 255 bytes, not UTF-8, or holds "/", NUL or another control character.
func CleanName(name string) (string, error) {
	if !utf8.ValidString(name) {
		return "", invalidName("the name is not valid UTF-8")
	}
	n := norm.NFC.String(name)
	switch {
	case n == "" || n == "." || n == "..":
		return "", invalidName("the name cannot be empty, . or ..")
	case len(n) > maxNameBytes:
		return "", invalidName("the name is longer than 255 bytes")
	case strings.ContainsRune(n, '/'):
		return "", invalidName("the name cannot contain /")
	case strings.ContainsFunc(n, unicode.IsControl):
		return "", invalidName("the name cannot contain control characters")
	}
	return n, nil
}

func invalidName(detail string) error {
	return apperr.New(apperr.Invalid, "invalid_name", detail)
}
