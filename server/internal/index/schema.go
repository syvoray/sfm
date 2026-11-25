// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package index

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"math"

	"github.com/qdrant/go-client/qdrant"

	"github.com/syvoray/sfm/server/internal/ai"
	"github.com/syvoray/sfm/server/internal/lexical"
)

// SchemaVersion changes when the collections, the payload or the card text change shape.
const SchemaVersion = 1

const (
	VectorCard  = "card"  // dense vector of the files collection
	VectorDense = "dense" // dense vector of the chunks collection
	VectorLex   = "lex"   // sparse vector of both collections
)

// Fingerprint identifies what makes stored vectors comparable (spec §12.4): model family,
// dimension and query/document format, plus SchemaVersion and lexical.Version. The model id is
// left out, so the same model on another runtime keeps the fingerprint. 64 lowercase hex digits.
func Fingerprint(m Model) string {
	sum := sha256.Sum256(fmt.Appendf(nil, "sfm-index\x00%s\x00%d\x00%s\x00%d\x00%d",
		m.Family, m.Dimension, m.FormatVersion, SchemaVersion, lexical.Version))
	return hex.EncodeToString(sum[:])
}

// CollectionNames returns "<prefix>_files_<first 12 hex of the fingerprint>_g<generation>" and the
// same with "chunks".
func CollectionNames(prefix, fingerprint string, generation int64) (files, chunks string) {
	short := fingerprint[:min(12, len(fingerprint))]
	return fmt.Sprintf("%s_files_%s_g%d", prefix, short, generation), fmt.Sprintf("%s_chunks_%s_g%d", prefix, short, generation)
}

// TargetDimension is the vector size of a new target: the model's, or configured when it is
// smaller (SFM_EMBED_DIMENSIONS, Matryoshka reduction; spec §9.8). 0 means the model's.
func TargetDimension(m ai.EmbedModel, configured int) int {
	if configured > 0 && configured < m.Dimension {
		return configured
	}
	return m.Dimension
}

// Reduce truncates v to dim and L2-normalises the result. v is returned as is when len(v) <= dim.
func Reduce(v []float32, dim int) []float32 {
	if len(v) <= dim {
		return v
	}
	out := make([]float32, dim)
	copy(out, v)
	var sum float64
	for _, x := range out {
		sum += float64(x) * float64(x)
	}
	if sum == 0 {
		return out
	}
	norm := math.Sqrt(sum)
	for i, x := range out {
		out[i] = float32(float64(x) / norm)
	}
	return out
}

// commonIndexes are the payload indexes both collections have.
var commonIndexes = map[string]qdrant.FieldType{
	"space_id": qdrant.FieldType_FieldTypeUuid, "node_id": qdrant.FieldType_FieldTypeUuid,
	"folder_id": qdrant.FieldType_FieldTypeUuid, "ancestors": qdrant.FieldType_FieldTypeUuid,
	"media_kind": qdrant.FieldType_FieldTypeKeyword, "category": qdrant.FieldType_FieldTypeKeyword,
	"doc_type": qdrant.FieldType_FieldTypeKeyword, "language": qdrant.FieldType_FieldTypeKeyword,
	"mime": qdrant.FieldType_FieldTypeKeyword, "extension": qdrant.FieldType_FieldTypeKeyword,
	"tags":    qdrant.FieldType_FieldTypeKeyword,
	"trashed": qdrant.FieldType_FieldTypeBool, "has_notes": qdrant.FieldType_FieldTypeBool,
	"created_at": qdrant.FieldType_FieldTypeDatetime, "updated_at": qdrant.FieldType_FieldTypeDatetime,
	"captured_at": qdrant.FieldType_FieldTypeDatetime,
	"seq":         qdrant.FieldType_FieldTypeInteger,
}

// FilesIndexes and ChunksIndexes are the payload indexes of each collection.
var FilesIndexes, ChunksIndexes = withIndexes(map[string]qdrant.FieldType{
	"favorited_by": qdrant.FieldType_FieldTypeUuid, "owner_id": qdrant.FieldType_FieldTypeUuid,
}), withIndexes(map[string]qdrant.FieldType{"kind": qdrant.FieldType_FieldTypeKeyword})

func withIndexes(extra map[string]qdrant.FieldType) map[string]qdrant.FieldType {
	m := make(map[string]qdrant.FieldType, len(commonIndexes)+len(extra))
	for k, v := range commonIndexes {
		m[k] = v
	}
	for k, v := range extra {
		m[k] = v
	}
	return m
}
