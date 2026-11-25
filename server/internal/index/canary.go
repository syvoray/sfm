// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package index

import (
	"context"
	"encoding/json"
	"fmt"
	"math"

	"github.com/google/uuid"

	"github.com/syvoray/sfm/server/internal/ai"
	"github.com/syvoray/sfm/server/internal/store/db"
)

// CanaryPhrases are embedded (as documents) for every target with a model.
var CanaryPhrases = []string{
	"The quarterly electricity invoice is overdue and must be paid by Friday.",
	"Contrato de locação do apartamento com reajuste anual pelo IGP-M.",
	"A child plays with a red ball on a sandy beach at sunset.",
	"Receita de bolo de cenoura com cobertura de chocolate.",
	"Meeting notes: migrate the database before the product launch.",
}

// CanaryMinSimilarity is the cosine similarity every canary phrase must keep. The same model on
// another runtime or quantisation stays above it; another model falls far below.
const CanaryMinSimilarity = 0.95

// CanaryMatches reports whether got has as many vectors as want, of the same sizes, each with
// cosine similarity of at least CanaryMinSimilarity with its counterpart.
func CanaryMatches(want, got [][]float32) bool {
	if len(want) != len(got) {
		return false
	}
	for i := range want {
		if len(want[i]) != len(got[i]) || cosine(want[i], got[i]) < CanaryMinSimilarity {
			return false
		}
	}
	return true
}

// cosine is the cosine similarity of two vectors of the same size, computed in float64; 0 when
// either has no length.
func cosine(a, b []float32) float64 {
	var dot, na, nb float64
	for i := range a {
		x, y := float64(a[i]), float64(b[i])
		dot, na, nb = dot+x*y, na+x*x, nb+y*y
	}
	if na == 0 || nb == 0 {
		return 0
	}
	return dot / math.Sqrt(na*nb)
}

// canaryVectors embeds CanaryPhrases with a model and reduces them to dim.
func (m *Manager) canaryVectors(ctx context.Context, model uuid.UUID, dim int) ([][]float32, error) {
	vectors, err := m.d.AI.Embed(ctx, model, ai.EmbedDocument, CanaryPhrases, true)
	if err != nil {
		return nil, err
	}
	if len(vectors) != len(CanaryPhrases) {
		return nil, fmt.Errorf("index: %d canary vectors for %d phrases", len(vectors), len(CanaryPhrases))
	}
	for i := range vectors {
		vectors[i] = Reduce(vectors[i], dim)
	}
	return vectors, nil
}

// CheckCanary runs, for every live target with a model whose fingerprint equals that of the bound
// embedding model: a target without canary vectors stores them; matching vectors make the target
// adopt the bound model's id (same model, new runtime) and clear DenseBlocked; different vectors set
// DenseBlocked, which stops every dense write to the target until a reindex.
func (m *Manager) CheckCanary(ctx context.Context) error {
	em, ok := m.d.AI.EmbedModel(ctx)
	if !ok {
		return nil
	}
	bound := m.targetModel(em)
	fp := Fingerprint(bound)
	targets, err := m.catalog.List(ctx)
	if err != nil {
		return err
	}
	q := m.d.Store.Queries()
	for _, t := range targets {
		if t.State == StateRetiring || !t.HasModel() || t.Fingerprint != fp {
			continue
		}
		got, err := m.canaryVectors(ctx, em.ID, t.Model.Dimension)
		if err != nil {
			return err
		}
		raw, err := q.GetIndexTargetCanary(ctx, t.ID)
		if err != nil {
			return fmt.Errorf("index: canary of generation %d: %w", t.Generation, err)
		}
		var stored [][]float32
		if err := json.Unmarshal(raw, &stored); err != nil {
			stored = nil // an unreadable canary is replaced
		}
		if len(stored) == 0 {
			doc, _ := json.Marshal(got)
			if err := q.SetIndexTargetCanary(ctx, db.SetIndexTargetCanaryParams{Canary: doc, ID: t.ID}); err != nil {
				return fmt.Errorf("index: store the canary of generation %d: %w", t.Generation, err)
			}
			continue
		}
		check := db.SetIndexTargetModelCheckParams{EmbedModelID: em.ID, DenseBlocked: false, ID: t.ID}
		if !CanaryMatches(stored, got) {
			check.EmbedModelID, check.DenseBlocked = t.Model.ID, true
			m.d.Logger.Warn("index: the embedding model answers differently from the one the index was built with; dense writes stop until a reindex",
				"generation", t.Generation, "model_id", em.ID.String())
		}
		if err := q.SetIndexTargetModelCheck(ctx, check); err != nil {
			return fmt.Errorf("index: record the canary check of generation %d: %w", t.Generation, err)
		}
	}
	return nil
}
