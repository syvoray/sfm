// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package search

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/qdrant/go-client/qdrant"

	"github.com/syvoray/sfm/server/internal/auth"
	"github.com/syvoray/sfm/server/internal/files"
	"github.com/syvoray/sfm/server/internal/index"
)

// Similar returns files like nodeID (spec §13.5): the neighbours of its stored card vector in the files
// collection, in the spaces the caller reads and outside the trash, reranked with its card text as the
// query and cut off like Search. Without a stored card vector it uses the card's sparse vector, with
// embed_unavailable (sparse-only target) or dense_incomplete. The hits carry no matches.
// apperr.NotFound when the caller cannot read the file; a file not yet indexed has no similar files.
func (s *Service) Similar(ctx context.Context, p auth.Principal, nodeID uuid.UUID, limit int) (Result, error) {
	start := s.o.Now()
	if _, err := s.d.Files.Authorize(ctx, p, nodeID, files.AccessRead); err != nil {
		return Result{}, err
	}
	res := Result{Timings: map[string]time.Duration{}}
	if limit <= 0 {
		limit = defaultSimilar
	}
	limit = min(limit, maxLimit)
	view, err := s.d.Index.View(ctx, false)
	if err != nil {
		return Result{}, unavailable(err)
	}
	if !view.Ready {
		return Result{}, unavailable(nil)
	}
	spaces, err := s.readableSpaces(ctx, p, nil)
	if err != nil {
		return Result{}, err
	}
	// A sparse-only target's collections have no card vector: Qdrant refuses to return one.
	stored := []string{index.VectorLex}
	if view.Model.ID != uuid.Nil {
		stored = append(stored, index.VectorCard)
	}
	at := s.o.Now()
	gctx, cancel := s.qdrantContext(ctx)
	defer cancel()
	points, err := s.d.Qdrant.Get(gctx, &qdrant.GetPoints{
		CollectionName: view.FilesAlias, Ids: []*qdrant.PointId{qdrant.NewID(nodeID.String())},
		WithPayload: qdrant.NewWithPayloadInclude("card_text"),
		WithVectors: qdrant.NewWithVectorsInclude(stored...),
	})
	if err != nil {
		return Result{}, unavailable(err)
	}
	if len(points) == 0 || len(spaces) == 0 {
		res.Timings["total"] = s.o.Now().Sub(start)
		return res, nil // not indexed yet
	}
	card := points[0].GetPayload()["card_text"].GetStringValue()
	vectors := points[0].GetVectors().GetVectors().GetVectors()
	req := &qdrant.QueryPoints{
		CollectionName: view.FilesAlias, Limit: qdrant.PtrOf(uint64(s.candidateLimit())),
		Filter: &qdrant.Filter{
			Must:    qdrantFilter(spaces, Filters{}).Must,
			MustNot: []*qdrant.Condition{qdrant.NewHasID(qdrant.NewID(nodeID.String()))},
		},
		WithPayload: qdrant.NewWithPayloadInclude("node_id", "card_text"),
	}
	if dense := vectors[index.VectorCard].GetDense().GetData(); len(dense) > 0 {
		req.Query, req.Using = qdrant.NewQueryDense(dense), qdrant.PtrOf(index.VectorCard)
	} else {
		sparse := vectors[index.VectorLex].GetSparse()
		if len(sparse.GetIndices()) == 0 {
			res.Timings["total"] = s.o.Now().Sub(start)
			return res, nil // a card without a term and without a vector has no neighbours
		}
		req.Query, req.Using = qdrant.NewQuerySparse(sparse.GetIndices(), sparse.GetValues()), qdrant.PtrOf(index.VectorLex)
		if view.Model.ID == uuid.Nil {
			res.Degraded = append(res.Degraded, Degraded{Code: DegradedEmbed})
		} else {
			c := view.Coverage
			res.Degraded = append(res.Degraded, Degraded{Code: DegradedDense, Coverage: &c})
		}
	}
	qctx, cancelQuery := s.qdrantContext(ctx)
	defer cancelQuery()
	found, err := s.d.Qdrant.Query(qctx, req)
	if err != nil {
		return Result{}, unavailable(err)
	}
	res.Timings["retrieve"] = s.o.Now().Sub(at)
	cands := make([]candidate, 0, len(found))
	for _, pt := range found {
		node, err := uuid.Parse(pt.GetPayload()["node_id"].GetStringValue())
		if err != nil {
			continue
		}
		cands = append(cands, candidate{NodeID: node, Text: pt.GetPayload()["card_text"].GetStringValue(), Score: float64(pt.GetScore())})
	}
	at = s.o.Now()
	cands, ok := s.rerankCards(ctx, card, cands)
	res.Timings["rerank"] = s.o.Now().Sub(at)
	if !ok {
		res.Degraded = append(res.Degraded, Degraded{Code: DegradedRerank})
	}
	if err := s.strict(res.Degraded); err != nil {
		return Result{}, err
	}
	hits := make([]Hit, 0, len(cands))
	for _, c := range cands {
		hits = append(hits, Hit{NodeID: c.NodeID, Score: c.Score})
	}
	if res.Hits, _, err = s.page(ctx, p, hits, 0, limit, res.Timings); err != nil {
		return Result{}, err
	}
	res.Timings["total"] = s.o.Now().Sub(start)
	return res, nil
}

// rerankCards reranks file points by their card text against the card of the file asked about.
func (s *Service) rerankCards(ctx context.Context, card string, cands []candidate) ([]candidate, bool) {
	if len(cands) == 0 {
		return cands, true
	}
	docs := make([]string, len(cands))
	for i, c := range cands {
		docs[i] = c.Text
	}
	return s.rerankDocs(ctx, card, cands, docs)
}
