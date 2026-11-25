// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

// Package lexical turns text into the terms and the sparse vector of the index: a tokenizer of its
// own, terms hashed to dimensions and a saturated term frequency (Qdrant applies the IDF).
package lexical

import (
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"
)

// Version identifies the tokenizer, the stopword lists, the term hashing and the weights. It is
// part of the index fingerprint: bump it whenever any of them changes.
const Version = 1

// maxTermRunes is the longest term kept.
const maxTermRunes = 64

// Fold lowercases and strips diacritics after NFKD: "Relatório" becomes "relatorio".
func Fold(s string) string { return strings.ToLower(withoutMarks(s)) }

// withoutMarks is s in NFKD without its nonspacing marks (unicode.Mn), case kept.
func withoutMarks(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range norm.NFKD.String(s) {
		if !unicode.Is(unicode.Mn, r) {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// Tokenize returns the terms of s in order of appearance, duplicates included.
//
// Letters and digits join into words; each word goes out whole in lower case and, when it splits
// into more than one piece (splitWord), each piece of 2 runes or more goes out after it. A term
// longer than 64 runes, or a stopword, is dropped.
func Tokenize(s string) []string {
	var terms []string
	var word []rune
	flush := func() {
		if len(word) == 0 {
			return
		}
		terms = keep(terms, string(word))
		if parts := splitWord(word); len(parts) > 1 {
			for _, p := range parts {
				if len(p) >= 2 {
					terms = keep(terms, string(p))
				}
			}
		}
		word = word[:0]
	}
	for _, r := range withoutMarks(s) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			word = append(word, r)
			continue
		}
		flush()
	}
	flush()
	return terms
}

// keep appends the lower-case term unless it is too long or a stopword.
func keep(terms []string, term string) []string {
	term = strings.ToLower(term)
	if utf8.RuneCountInString(term) > maxTermRunes || stopwords[term] {
		return terms
	}
	return append(terms, term)
}

// splitWord cuts a run of letters and digits where a letter meets a digit, where a lower-case
// letter is followed by an upper-case one ("contratoAluguel"), and before the last capital of an
// acronym that is followed by a lower-case letter ("HTMLParser" gives "HTML", "Parser").
func splitWord(w []rune) [][]rune {
	var parts [][]rune
	start := 0
	for i := 1; i < len(w); i++ {
		prev, cur := w[i-1], w[i]
		cut := unicode.IsDigit(prev) != unicode.IsDigit(cur) ||
			(unicode.IsLower(prev) && unicode.IsUpper(cur)) ||
			(unicode.IsUpper(prev) && unicode.IsUpper(cur) && i+1 < len(w) && unicode.IsLower(w[i+1]))
		if cut {
			parts = append(parts, w[start:i])
			start = i
		}
	}
	return append(parts, w[start:])
}
