// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package index

import (
	"time"

	"github.com/google/uuid"
)

// State is the life stage of a target.
type State string

const (
	StateBuilding State = "building"
	StateActive   State = "active"
	StateRetiring State = "retiring"
)

// Model is the embedding model frozen in a target. ID is uuid.Nil in a sparse-only target.
type Model struct {
	ID            uuid.UUID
	Family        string
	Dimension     int
	FormatVersion string
}

// Target is one pair of physical collections with its own model, state and cursor (spec §12.4).
type Target struct {
	ID               uuid.UUID
	Generation       int64
	State            State
	Fingerprint      string
	Model            Model
	Quantization     string // scalar | binary | none
	FilesCollection  string
	ChunksCollection string
	DenseBlocked     bool      // the canary check failed: no dense vector is written
	CursorSeq        int64     // last change applied
	CopyFromID       uuid.UUID // target whose dense vectors are reused when the text is the same
	FillAfter        uuid.UUID // last node filled from Postgres
	Filled           bool
	VerifyAfter      uuid.UUID // last node the verifier checked
	PointsTotal      int64
	PointsDense      int64
	CreatedAt        time.Time
	ActivatedAt      time.Time // equals CreatedAt until the target is activated
}

// HasModel reports whether the target has an embedding model (Model.ID is not uuid.Nil).
func (t Target) HasModel() bool { return t.Model.ID != uuid.Nil }

// Coverage is the fraction of points with a dense vector: 0 for a sparse-only target, 1 for a
// target with a model and no points.
func (t Target) Coverage() float64 {
	switch {
	case !t.HasModel():
		return 0
	case t.PointsTotal == 0:
		return 1
	}
	return float64(t.PointsDense) / float64(t.PointsTotal)
}

// View is what search needs to know about the index right now.
type View struct {
	Ready        bool  // there is an active target
	Model        Model // of the active target
	Quantized    bool
	Coverage     float64
	DenseBlocked bool // the active target's canary check failed: a query vector of the bound model does not match its vectors
	Reindexing   bool // a target is being built
	FilesAlias   string
	ChunksAlias  string
}

// Aliases returns the alias names of the files and chunks collections for a prefix.
func Aliases(prefix string) (files, chunks string) { return prefix + "_files", prefix + "_chunks" }
