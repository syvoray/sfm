// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package index

import (
	"time"

	"github.com/google/uuid"

	"github.com/syvoray/sfm/server/internal/analysis"
	"github.com/syvoray/sfm/server/internal/files"
	"github.com/syvoray/sfm/server/internal/notes"
	"github.com/syvoray/sfm/server/internal/pipeline"
)

// CardNamespace makes the card point id of a node (contract §4.11). Never change it.
var CardNamespace = uuid.MustParse("7f6b3f4e-2a1c-4d6e-9b0a-5c3e8d1f2a47")

// CardPointID is uuid.NewSHA1(CardNamespace, nodeID[:]).
func CardPointID(nodeID uuid.UUID) uuid.UUID { return uuid.NewSHA1(CardNamespace, nodeID[:]) }

// FileDoc is everything the index stores about one node, read from Postgres.
type FileDoc struct {
	NodeID      uuid.UUID
	SpaceID     uuid.UUID
	Folder      bool // only NodeID, SpaceID, Folder, Path, Ancestors and Trashed are set for a folder
	ParentID    uuid.UUID
	Ancestors   []uuid.UUID // from the space root to the parent (files.Location)
	Path        string      // display path, e.g. "/Documents/2023/contract.pdf"
	Name        string
	OwnerID     uuid.UUID
	CreatedAt   time.Time
	UpdatedAt   time.Time
	TrashedAt   *time.Time
	Trashed     bool // the node or one of its ancestors is in the trash
	Version     files.Version
	MediaKind   string // file_versions.media_kind of the current version; "" until the probe sets it
	Category    string // file_versions.category of the current version; "" until the analysis sets it
	Probe       *pipeline.Probe
	Run         *pipeline.Run
	Tags        []files.Tag
	FavoritedBy []uuid.UUID
	Analysis    *analysis.Analysis
	Notes       []notes.Note
	Chunks      []pipeline.Chunk // chunks of the current version and of the notes
}
