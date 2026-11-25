// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package pipeline

import (
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/syvoray/sfm/server/internal/notes"
)

const (
	TargetChunkTokens  = 400 // spec §12.2
	ChunkOverlapTokens = 60  // content chunks repeat up to this much of the previous one
	EmbedMarginTokens  = 32  // left for the embedding model's own formatting
	MinChunkTokens     = 16
	TranscriptChunkMS  = 60_000 // spec §12.2: transcript chunks of up to about 60 s
	MaxHeadingBytes    = 200
)

// EstimateTokens is a conservative token count with no tokenizer: one token per 3 bytes of UTF-8,
// rounded up. Real tokenizers give fewer for Latin text, about as many for CJK.
func EstimateTokens(s string) int { return (len(s) + 2) / 3 }

// TextBudget is the largest estimate a chunk's text may have under heading:
// max(MinChunkTokens, min(TargetChunkTokens, maxTokens-EmbedMarginTokens-EstimateTokens(heading))),
// where maxTokens 0 (unknown) leaves TargetChunkTokens.
func TextBudget(maxTokens int, heading string) int {
	if maxTokens <= 0 {
		return TargetChunkTokens
	}
	return max(MinChunkTokens, min(TargetChunkTokens, maxTokens-EmbedMarginTokens-EstimateTokens(heading)))
}

type Section struct {
	Heading string
	Text    string
}

var (
	atxHeading = regexp.MustCompile(`^ {0,3}#{1,6}[ \t]+(.*?)[ \t]*#*[ \t]*$`)
	codeFence  = regexp.MustCompile("^ {0,3}(```|~~~)")
)

// Sections splits Markdown at ATX headings ("#" to "######", outside ``` and ~~~ fences). Text
// before the first heading keeps initial; blank sections are dropped; headings are cut at
// MaxHeadingBytes. last is the heading in force at the end, for the next page.
func Sections(text, initial string) (secs []Section, last string) {
	heading := initial
	var body []string
	flush := func() {
		if t := strings.TrimSpace(strings.Join(body, "\n")); t != "" {
			secs = append(secs, Section{Heading: heading, Text: t})
		}
		body = nil
	}
	fence := byte(0) // the character of the open fence, 0 outside one
	for _, line := range strings.Split(text, "\n") {
		bare := strings.TrimRight(line, "\r")
		if m := codeFence.FindStringSubmatch(bare); m != nil {
			switch fence {
			case 0:
				fence = m[1][0]
			case m[1][0]: // a fence closes only with its own character
				fence = 0
			}
		} else if fence == 0 {
			if m := atxHeading.FindStringSubmatch(bare); m != nil && m[1] != "" {
				flush()
				heading = cutBytes(m[1], MaxHeadingBytes)
				continue
			}
		}
		body = append(body, line)
	}
	flush()
	return secs, heading
}

// cutBytes is s cut to at most n bytes, on a rune boundary.
func cutBytes(s string, n int) string {
	if len(s) <= n {
		return s
	}
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n]
}

// SplitText cuts trimmed text into trimmed pieces of at most 3*maxTokens bytes (at least 12). Each
// cut falls in the second half of the window, at the last paragraph break, else the last line or
// sentence end, else the last space, else a rune boundary. With overlapTokens > 0 the next piece
// starts up to 3*overlapTokens bytes before the cut, at the start of a word.
func SplitText(text string, maxTokens, overlapTokens int) []string {
	text = strings.TrimSpace(text)
	if text == "" {
		return nil
	}
	maxBytes := max(3*maxTokens, 12)
	overlapBytes := 3 * overlapTokens
	var out []string
	add := func(s string) {
		if s = strings.TrimSpace(s); s != "" {
			out = append(out, s)
		}
	}
	for start := 0; start < len(text); {
		if len(text)-start <= maxBytes {
			add(text[start:])
			break
		}
		cut := cutPoint(text, start, start+maxBytes)
		add(text[start:cut])
		next := cut
		if o := cut - overlapBytes; overlapBytes > 0 && o > start {
			for o < cut && !isSpace(text[o-1]) { // start the overlap at a word
				o++
			}
			if o < cut {
				next = o
			}
		}
		start = next
	}
	return out
}

// cutPoint picks where a piece that starts at start and may not pass limit ends.
func cutPoint(text string, start, limit int) int {
	lo := start + (limit-start)/2
	if i := strings.LastIndex(text[lo:limit], "\n\n"); i >= 0 {
		return lo + i + 2
	}
	for j := limit - 1; j >= lo; j-- {
		if text[j] == '\n' {
			return j + 1
		}
		if (text[j] == '.' || text[j] == '!' || text[j] == '?') && j+1 < len(text) && isSpace(text[j+1]) {
			return j + 1
		}
	}
	if i := strings.LastIndexByte(text[lo:limit], ' '); i >= 0 {
		return lo + i + 1
	}
	c := limit
	for c > start+1 && !utf8.RuneStart(text[c]) {
		c--
	}
	return c
}

func isSpace(b byte) bool { return b == ' ' || b == '\n' || b == '\t' }

// ChunkInput is what one version offers for chunking; nil documents are absent.
type ChunkInput struct {
	Text       *TextDoc
	Markdown   bool // headings come from Markdown "#" lines
	Transcript *Transcript
	Visual     *Visual
	MaxTokens  int // the embedding model's input limit; 0 when unknown
}

// BuildChunks returns the content, then transcript, then visual chunks of one version with Kind,
// Ordinal (0, 1, ... across all of them), Heading, Text and Locator set:
//   - content: per page (the heading carries over to the next page), per section, SplitText with
//     TextBudget and an overlap of min(ChunkOverlapTokens, budget/4); locator page;
//   - transcript: consecutive non-blank segments joined by " " while the group spans at most
//     TranscriptChunkMS and fits the budget; locator start and end of the group;
//   - visual: one per item, the non-blank of Caption, Description, VisibleText and the Objects joined
//     by ", ", separated by "\n"; locator page, or start and end.
//
// A transcript group or visual text above the budget is cut with SplitText and every piece keeps
// the locator.
func BuildChunks(in ChunkInput) []Chunk {
	var out []Chunk
	add := func(kind ChunkKind, heading, text string, loc Locator) {
		out = append(out, Chunk{Kind: kind, Ordinal: len(out), Heading: heading, Text: text, Locator: loc})
	}
	if in.Text != nil {
		heading := ""
		for _, p := range in.Text.Pages {
			var secs []Section
			if in.Markdown {
				secs, heading = Sections(p.Text, heading)
			} else if t := strings.TrimSpace(p.Text); t != "" {
				secs = []Section{{Text: t}}
			}
			for _, s := range secs {
				budget := TextBudget(in.MaxTokens, s.Heading)
				for _, piece := range SplitText(s.Text, budget, min(ChunkOverlapTokens, budget/4)) {
					add(ChunkContent, s.Heading, piece, pageLocator(p.Page))
				}
			}
		}
	}
	if in.Transcript != nil {
		budget := TextBudget(in.MaxTokens, "")
		var group []TranscriptSegment
		joined := func(g []TranscriptSegment) string {
			texts := make([]string, len(g))
			for i, s := range g {
				texts[i] = s.Text
			}
			return strings.Join(texts, " ")
		}
		flush := func() {
			if len(group) == 0 {
				return
			}
			start, end := group[0].StartMS, group[len(group)-1].EndMS
			for _, piece := range SplitText(joined(group), budget, 0) {
				add(ChunkTranscript, "", piece, spanLocator(start, end))
			}
			group = nil
		}
		for _, seg := range in.Transcript.Segments {
			if seg.Text = strings.TrimSpace(seg.Text); seg.Text == "" {
				continue
			}
			if len(group) > 0 && (seg.EndMS-group[0].StartMS > TranscriptChunkMS ||
				EstimateTokens(joined(append(group[:len(group):len(group)], seg))) > budget) {
				flush()
			}
			group = append(group, seg)
		}
		flush()
	}
	if in.Visual != nil {
		budget := TextBudget(in.MaxTokens, "")
		for _, it := range in.Visual.Items {
			var lines []string
			for _, s := range []string{it.Caption, it.Description, it.VisibleText} {
				if s = strings.TrimSpace(s); s != "" {
					lines = append(lines, s)
				}
			}
			var objects []string
			for _, o := range it.Objects {
				if o = strings.TrimSpace(o); o != "" {
					objects = append(objects, o)
				}
			}
			if len(objects) > 0 {
				lines = append(lines, strings.Join(objects, ", "))
			}
			if len(lines) == 0 {
				continue
			}
			var loc Locator
			switch {
			case it.Page != nil:
				loc = pageLocator(*it.Page)
			case it.StartMS != nil && it.EndMS != nil:
				loc = spanLocator(*it.StartMS, *it.EndMS)
			}
			for _, piece := range SplitText(strings.Join(lines, "\n"), budget, 0) {
				add(ChunkVisual, "", piece, copyLocator(loc))
			}
		}
	}
	return out
}

// NoteChunks returns the note chunks of n (locator NoteID), or nil when its text is blank. A long
// note is cut like content, with the same overlap.
func NoteChunks(n notes.Note, maxTokens int) []Chunk {
	budget := TextBudget(maxTokens, "")
	var out []Chunk
	for i, piece := range SplitText(n.Text, budget, min(ChunkOverlapTokens, budget/4)) {
		id := n.ID
		out = append(out, Chunk{Kind: ChunkNote, Ordinal: i, Text: piece, Locator: Locator{NoteID: &id}})
	}
	return out
}

func pageLocator(page int) Locator { return Locator{Page: &page} }

func spanLocator(start, end int64) Locator { return Locator{StartMS: &start, EndMS: &end} }

// copyLocator gives each chunk its own pointers.
func copyLocator(l Locator) Locator {
	out := Locator{}
	if l.Page != nil {
		p := *l.Page
		out.Page = &p
	}
	if l.StartMS != nil {
		s := *l.StartMS
		out.StartMS = &s
	}
	if l.EndMS != nil {
		e := *l.EndMS
		out.EndMS = &e
	}
	if l.NoteID != nil {
		id := *l.NoteID
		out.NoteID = &id
	}
	return out
}
