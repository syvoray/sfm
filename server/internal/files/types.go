// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package files

import (
	"time"

	"github.com/google/uuid"
)

// NodeKind tells folders from files.
type NodeKind string

const (
	KindFolder NodeKind = "folder"
	KindFile   NodeKind = "file"
)

// Node is a folder or a file in a space's tree.
type Node struct {
	ID               uuid.UUID
	SpaceID          uuid.UUID
	ParentID         *uuid.UUID // nil only for a space root
	Kind             NodeKind
	Name             string
	CurrentVersionID *uuid.UUID // files only
	CreatedBy        uuid.UUID
	CreatedAt        time.Time
	UpdatedAt        time.Time
	TrashedAt        *time.Time
}

// Version is one stored content of a file.
type Version struct {
	ID          uuid.UUID
	NodeID      uuid.UUID
	VersionNo   int
	BlobSHA256  string
	Size        int64
	MIME        string
	ClientMTime *time.Time
	CreatedAt   time.Time
}

// Tag is a label on a file.
type Tag struct {
	Name     string
	Source   string // "user" | "ai"
	Rejected bool   // an AI tag the user removed; never re-applied
}

// Access is what an operation needs from the caller.
type Access int

const (
	AccessRead Access = iota
	AccessWrite
)

// NodeRef is an ancestor of a node.
type NodeRef struct {
	ID   uuid.UUID
	Name string
}

// NodeView is a node as the API shows it.
type NodeView struct {
	Node
	Size      int64     // current version's size; 0 for folders
	MIME      string    // current version's type; "" for folders
	Ancestors []NodeRef // from the space root to the parent; set only by View
	File      *FileView // set only by Children, and only for files
}

// Space is a tree of nodes and the role the user has in it.
type Space struct {
	ID               uuid.UUID
	Kind             string // personal | shared
	Name             string
	Role             string // the user's role: owner | editor | viewer
	RootID           uuid.UUID
	MetadataLanguage string
}
