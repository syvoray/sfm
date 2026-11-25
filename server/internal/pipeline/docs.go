// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package pipeline

// The artifact documents P05 writes (contract §4.9). The stage constants StageExtractText,
// StageTranscribe, StageDescribe, StageAnalyze and StageChunk live in stages.go (P02 part B).

// JobNoteTranscribe is the job kind that transcribes a voice note.
const JobNoteTranscribe = "note_transcribe"

// Artifact kinds written by P05.
const (
	ArtifactText       = "text"
	ArtifactTranscript = "transcript"
	ArtifactVisual     = "visual"
)

// TextDoc is the artifact of kind "text": the text of every page.
type TextDoc struct {
	Pages     []TextPage
	Truncated bool
}

// TextPage is one page of a TextDoc.
type TextPage struct {
	Page        int // 1-based; 1 for formats without pages
	Text        string
	NeedsVision bool // no text layer; sent to describe
}

// Transcript is the artifact of kind "transcript".
type Transcript struct {
	Language string
	Segments []TranscriptSegment
}

// TranscriptSegment is one timed piece of a Transcript.
type TranscriptSegment struct {
	StartMS int64
	EndMS   int64
	Text    string
}

// Visual is the artifact of kind "visual": what describe saw in images, scanned pages and video.
type Visual struct {
	Items []VisualItem
}

// VisualItem is one described image, page or video window.
type VisualItem struct {
	Page        *int   // images and scanned pages
	StartMS     *int64 // video windows
	EndMS       *int64
	Caption     string
	Description string
	VisibleText string
	Objects     []string
}
