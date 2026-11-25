// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

// Package search finds files by meaning and by name (spec §13). It only reads the index: every
// vector search goes through Service, which embeds the query with the embed role and reorders the
// candidates with the rerank role, and declares what is missing when one of them is.
package search

import (
	"time"

	"github.com/google/uuid"

	"github.com/syvoray/sfm/server/internal/files"
	"github.com/syvoray/sfm/server/internal/pipeline"
)

// DateRange limits a date field.
type DateRange struct {
	Field string     // "created_at" | "updated_at" | "captured_at"
	From  *time.Time // inclusive
	To    *time.Time // exclusive
}

// Filters narrow a search.
type Filters struct {
	FolderID   *uuid.UUID // the folder and everything below it
	MediaKinds []string   // any of
	Categories []string   // any of
	Tags       []string   // all of
	MIME       []string   // any of
	Language   string
	HasNotes   *bool
	Date       *DateRange
}

// Request is one search (contract §4.12, with SkipUnderstanding).
type Request struct {
	Query             string
	SpaceIDs          []uuid.UUID // empty means every space the principal can read
	Filters           Filters
	Limit             int // files, default 20, at most 50
	Cursor            string
	SkipUnderstanding bool // the user removed an inferred filter: do not infer again
}

// Degraded declares a part of the search that could not run.
type Degraded struct {
	Code     string   // rerank_unavailable | embed_unavailable | reindexing | dense_incomplete
	Coverage *float64 // set for dense_incomplete
}

// MatchTextMaxBytes bounds Match.Text: a longer passage is cut at a rune boundary and ends with "…".
// Chunks fit whole (pipeline.TargetChunkTokens keeps them near 1200 bytes); a card passage, the whole
// card with its notes, often does not. The reranker reads the whole passage, and so does Ask.
const MatchTextMaxBytes = 2048

// Match is a passage of a file that matched.
type Match struct {
	ChunkID uuid.UUID
	Kind    string // card | content | transcript | visual | note
	Text    string
	Locator pipeline.Locator
	Score   float64
}

// Hit is one file of a result (contract §4.12, with File).
type Hit struct {
	NodeID  uuid.UUID
	Score   float64
	Matches []Match // best first, at most 3
	File    files.FileView
}

// Result is a page of a search.
type Result struct {
	Hits       []Hit
	Applied    Filters
	Inferred   Filters
	Degraded   []Degraded
	Timings    map[string]time.Duration // "understand", "embed", "retrieve", "rerank", "hydrate", "total"
	NextCursor string
}

// Passage is a passage for Ask (P07).
type Passage struct {
	NodeID   uuid.UUID
	ChunkID  uuid.UUID
	FileName string
	Title    string
	Kind     string
	Text     string
	Locator  pipeline.Locator
	Score    float64
}

const (
	DegradedRerank     = "rerank_unavailable"
	DegradedEmbed      = "embed_unavailable"
	DegradedReindexing = "reindexing"
	DegradedDense      = "dense_incomplete"
)

// DenseIncompleteBelow: under this coverage the dense side is reported as incomplete. Points written
// in the last seconds always lack a vector; a strict server must not refuse every search for them.
const DenseIncompleteBelow = 0.98
