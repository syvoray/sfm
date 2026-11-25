// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package index

import (
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/syvoray/sfm/server/internal/files"
	"github.com/syvoray/sfm/server/internal/notes"
	"github.com/syvoray/sfm/server/internal/pipeline"
)

// CardMaxRunes caps the card text.
const CardMaxRunes = 16000

// CardText is the text of the file's card (spec §12.2): name, path, title, summary, category,
// tags (not rejected, sorted), entities and notes (oldest first). Lines without a value are left out.
func CardText(d FileDoc) string {
	var lines []string
	line := func(label, value string) {
		v := strings.TrimSpace(clean(value))
		switch {
		case v == "":
		case label == "":
			lines = append(lines, v)
		default:
			lines = append(lines, label+": "+v)
		}
	}
	line("", d.Name)
	line("", d.Path)
	a := d.Analysis
	if a != nil {
		line("Title", a.Title)
		line("Summary", a.Summary)
	}
	line("Category", d.Category)
	line("Tags", strings.Join(tagNames(d.Tags, ""), ", "))
	if a != nil {
		line("People", strings.Join(a.Entities.People, ", "))
		line("Organizations", strings.Join(a.Entities.Organizations, ", "))
		line("Places", strings.Join(a.Entities.Places, ", "))
		line("Products", strings.Join(a.Entities.Products, ", "))
	}
	var said []string
	for _, n := range oldestFirst(d.Notes) {
		if t := strings.TrimSpace(clean(n.Text)); t != "" {
			said = append(said, t)
		}
	}
	if len(said) > 0 {
		lines = append(append(lines, "Notes:"), said...)
	}
	return cutRunes(strings.Join(lines, "\n"), CardMaxRunes)
}

// ChunkText is what a chunk point is embedded and tokenized from: the section title and the text.
func ChunkText(c pipeline.Chunk) string {
	if c.Heading == "" {
		return clean(c.Text)
	}
	return clean(c.Heading) + "\n" + clean(c.Text)
}

// ContentHash is the first 32 hex digits of the SHA-256 of text.
func ContentHash(text string) string {
	sum := sha256.Sum256([]byte(text))
	return hex.EncodeToString(sum[:16])
}

// EstimateTokens is (runes+3)/4, for cost estimates.
func EstimateTokens(text string) int { return (utf8.RuneCountInString(text) + 3) / 4 }

// clean replaces invalid UTF-8 with U+FFFD: the Qdrant client refuses such strings.
func clean(s string) string { return strings.ToValidUTF8(s, "�") }

// tagNames are the names of the tags that are not rejected, sorted, of source ("" for any).
func tagNames(tags []files.Tag, source string) []string {
	names := []string{}
	for _, t := range tags {
		if !t.Rejected && (source == "" || t.Source == source) {
			names = append(names, clean(t.Name))
		}
	}
	slices.Sort(names)
	return names
}

// oldestFirst sorts a copy of ns by creation, then id.
func oldestFirst(ns []notes.Note) []notes.Note {
	out := slices.Clone(ns)
	slices.SortStableFunc(out, func(a, b notes.Note) int {
		if c := a.CreatedAt.Compare(b.CreatedAt); c != 0 {
			return c
		}
		return cmp.Compare(a.ID.String(), b.ID.String())
	})
	return out
}

// cutRunes is s cut to at most n runes.
func cutRunes(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	i := 0
	for pos := range s {
		if i == n {
			return s[:pos]
		}
		i++
	}
	return s
}
