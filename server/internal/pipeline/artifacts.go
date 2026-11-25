// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package pipeline

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/syvoray/sfm/server/internal/store"
	"github.com/syvoray/sfm/server/internal/store/db"
)

// ArtifactProbe is the kind of the Probe artifact.
const ArtifactProbe = "probe"

// maxInlineArtifact is the largest JSON document kept as jsonb.
const maxInlineArtifact = 64 << 10

// Artifacts keeps the JSON documents the stages write, one per (version, kind).
type Artifacts struct{ st *store.Store }

// NewArtifacts returns the artifacts over st.
func NewArtifacts(st *store.Store) *Artifacts { return &Artifacts{st: st} }

// Put stores a JSON document for (version, kind), replacing any previous one. Documents larger
// than 64 KiB, or holding a NUL character (jsonb rejects \u0000), are kept gzip-compressed in
// artifacts.body; the rest in artifacts.doc as jsonb.
func (a *Artifacts) Put(ctx context.Context, versionID uuid.UUID, kind string, doc any) error {
	raw, err := json.Marshal(doc)
	if err != nil {
		return fmt.Errorf("pipeline: encode artifact %s: %w", kind, err)
	}
	p := db.UpsertArtifactParams{VersionID: versionID, Kind: kind, Size: int64(len(raw))}
	if len(raw) <= maxInlineArtifact && !bytes.Contains(raw, []byte(`\u0000`)) {
		p.Doc = raw
	} else {
		var buf bytes.Buffer
		zw := gzip.NewWriter(&buf)
		if _, err := zw.Write(raw); err != nil {
			return fmt.Errorf("pipeline: compress artifact %s: %w", kind, err)
		}
		if err := zw.Close(); err != nil {
			return fmt.Errorf("pipeline: compress artifact %s: %w", kind, err)
		}
		p.Body = buf.Bytes()
	}
	if err := a.st.Queries().UpsertArtifact(ctx, p); err != nil {
		return fmt.Errorf("pipeline: store artifact %s of version %s: %w", kind, versionID, err)
	}
	return nil
}

// Get decodes the document of (version, kind) into out; false when there is none.
func (a *Artifacts) Get(ctx context.Context, versionID uuid.UUID, kind string, out any) (found bool, err error) {
	row, err := a.st.Queries().GetArtifact(ctx, db.GetArtifactParams{VersionID: versionID, Kind: kind})
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("pipeline: get artifact %s of version %s: %w", kind, versionID, err)
	}
	raw := row.Doc
	if raw == nil {
		zr, err := gzip.NewReader(bytes.NewReader(row.Body))
		if err != nil {
			return false, fmt.Errorf("pipeline: decompress artifact %s: %w", kind, err)
		}
		if raw, err = io.ReadAll(zr); err != nil {
			return false, fmt.Errorf("pipeline: decompress artifact %s: %w", kind, err)
		}
	}
	if err := json.Unmarshal(raw, out); err != nil {
		return false, fmt.Errorf("pipeline: decode artifact %s: %w", kind, err)
	}
	return true, nil
}
