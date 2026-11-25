// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package extract

import (
	"bytes"
	"fmt"
	"io"
	"mime"
	"os"
	"strings"
	"unicode/utf8"

	"golang.org/x/text/encoding/charmap"
	"golang.org/x/text/encoding/unicode"
)

// MaxTextBytes caps the text kept from one file (16 MiB); the rest is dropped and marked truncated.
const MaxTextBytes = 16 << 20

// binarySniff is how much of a file is searched for a NUL byte.
const binarySniff = 8 << 10

var utf8BOM = []byte{0xEF, 0xBB, 0xBF}

// ReadText reads a text or source file: UTF-8 (a BOM is removed), UTF-16 with a BOM, and anything
// else as Windows-1252. CRLF and lone CR become LF. A NUL byte in the first 8 KiB of a file without
// a UTF-16 BOM means binary: ErrUnparseable. At most maxBytes of UTF-8 come back, cut on a rune
// boundary; truncated reports a cut.
func ReadText(path string, maxBytes int) (text string, truncated bool, err error) {
	f, err := os.Open(path)
	if err != nil {
		return "", false, fmt.Errorf("extract: %w", err)
	}
	defer func() { _ = f.Close() }()
	limit := 4*maxBytes + 4 // enough raw bytes for maxBytes of UTF-8 from any of the encodings
	raw, err := io.ReadAll(io.LimitReader(f, int64(limit)+1))
	if err != nil {
		return "", false, fmt.Errorf("extract: %w", err)
	}
	if len(raw) > limit {
		raw, truncated = raw[:limit], true
	}
	utf16 := bytes.HasPrefix(raw, []byte{0xFF, 0xFE}) || bytes.HasPrefix(raw, []byte{0xFE, 0xFF})
	switch {
	case utf16:
		if truncated && len(raw)%2 == 1 {
			raw = raw[:len(raw)-1] // half a code unit
		}
		b, err := unicode.UTF16(unicode.LittleEndian, unicode.ExpectBOM).NewDecoder().Bytes(raw)
		if err != nil {
			return "", false, fmt.Errorf("%w: %w", ErrUnparseable, err)
		}
		text = string(b)
	case bytes.IndexByte(raw[:min(len(raw), binarySniff)], 0) >= 0:
		return "", false, ErrUnparseable
	default:
		if truncated {
			raw = dropIncompleteRune(raw)
		}
		if utf8.Valid(raw) {
			text = string(bytes.TrimPrefix(raw, utf8BOM))
		} else {
			b, err := charmap.Windows1252.NewDecoder().Bytes(raw)
			if err != nil {
				return "", false, fmt.Errorf("%w: %w", ErrUnparseable, err)
			}
			text = string(b)
		}
	}
	text = strings.ReplaceAll(text, "\r\n", "\n")
	text = strings.ReplaceAll(text, "\r", "\n")
	text = StripNUL(text) // past the 8 KiB sniff a log can still hold them
	if len(text) > maxBytes {
		cut := maxBytes
		for cut > 0 && !utf8.RuneStart(text[cut]) {
			cut--
		}
		text, truncated = text[:cut], true
	}
	return text, truncated, nil
}

// StripNUL removes NUL characters, which PostgreSQL refuses in text and jsonb: extracted text,
// transcripts and model replies pass through it before they are stored.
func StripNUL(s string) string {
	if strings.IndexByte(s, 0) < 0 {
		return s
	}
	return strings.ReplaceAll(s, "\x00", "")
}

// dropIncompleteRune removes a UTF-8 sequence that a read cut in the middle (at most 3 bytes).
func dropIncompleteRune(b []byte) []byte {
	for i := 1; i <= utf8.UTFMax-1 && i <= len(b); i++ {
		if utf8.RuneStart(b[len(b)-i]) {
			if !utf8.FullRune(b[len(b)-i:]) {
				return b[:len(b)-i]
			}
			return b
		}
	}
	return b
}

// textApplications are the application/* types read as plain text.
var textApplications = map[string]bool{
	"application/json": true, "application/ld+json": true, "application/x-ndjson": true, "application/xml": true,
	"application/yaml": true, "application/x-yaml": true, "application/toml": true, "application/javascript": true,
	"application/x-sh": true, "application/sql": true,
}

// tikaText are the text types Tika reads better than a plain read (markup).
var tikaText = map[string]bool{"text/html": true, "application/xhtml+xml": true, "text/rtf": true, "application/rtf": true}

// Reader names the extractor for a file from its MIME type (parameters ignored) and media kind:
// "pdf", "text", "tika", or "" when there is no text to extract.
func Reader(mimeType, mediaKind string) string {
	mt, _, err := mime.ParseMediaType(mimeType)
	if err != nil {
		mt = strings.ToLower(strings.TrimSpace(strings.SplitN(mimeType, ";", 2)[0]))
	}
	switch {
	case mt == "application/pdf":
		return "pdf"
	case tikaText[mt]:
		return "tika"
	case strings.HasPrefix(mt, "text/"), textApplications[mt]:
		return "text"
	case mediaKind == "document" || mediaKind == "data" || mediaKind == "code":
		return "tika"
	}
	return ""
}
