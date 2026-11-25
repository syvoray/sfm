// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package search

import (
	"context"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/qdrant/go-client/qdrant"
	"golang.org/x/text/unicode/norm"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/syvoray/sfm/server/internal/ai"
	"github.com/syvoray/sfm/server/internal/index"
	"github.com/syvoray/sfm/server/internal/lexical"
	"github.com/syvoray/sfm/server/internal/pipeline"
)

// prefetchLimit is how many points each side (dense, sparse) proposes to the fusion.
const prefetchLimit = 100

// candidate is one point the retrieval returned: in fusion order, with the fusion's score, until the
// rerank gives it its own.
type candidate struct {
	ChunkID uuid.UUID
	NodeID  uuid.UUID
	Kind    string
	Text    string
	Name    string // file name, from the payload
	Title   string // analysis title, from the payload
	Locator pipeline.Locator
	Score   float64
}

// match is the candidate as a passage of a hit, its text cut by snippet.
func (c candidate) match() Match {
	return Match{ChunkID: c.ChunkID, Kind: c.Kind, Text: snippet(c.Text), Locator: c.Locator, Score: c.Score}
}

// candidates embeds the query, waits for query understanding (inferred, when not nil) and retrieves
// the best points under the merged filters. Right after a swap the view read may still describe the
// previous target, whose query vector the new one refuses (InvalidArgument): the view is read again
// and, when the active target's model or vector size changed, the query runs once more. Otherwise
// running it again would fail the same way.
func (s *Service) candidates(ctx context.Context, query string, spaces []uuid.UUID, f Filters, inferred func() Filters,
	timings map[string]time.Duration) (cands []candidate, degraded []Degraded, applied, used Filters, err error) {
	lex := lexical.Query(query)
	view, err := s.d.Index.View(ctx, false)
	for attempt := 0; ; attempt++ {
		if err != nil {
			return nil, nil, Filters{}, Filters{}, unavailable(err)
		}
		if !view.Ready {
			return nil, nil, Filters{}, Filters{}, unavailable(nil)
		}
		at := s.o.Now()
		vec, degraded := s.queryVector(ctx, view, query)
		timings["embed"] = s.o.Now().Sub(at)
		applied = f
		if inferred != nil {
			applied, used = merge(f, inferred())
		}
		at = s.o.Now()
		cands, qerr := s.retrieve(ctx, view, vec, lex, qdrantFilter(spaces, applied))
		timings["retrieve"] = s.o.Now().Sub(at)
		if qerr == nil {
			return cands, degraded, applied, used, nil
		}
		if attempt > 0 || status.Code(qerr) != codes.InvalidArgument {
			return nil, nil, Filters{}, Filters{}, unavailable(qerr)
		}
		was := view.Model
		if view, err = s.d.Index.View(ctx, true); err == nil && view.Model.ID == was.ID && view.Model.Dimension == was.Dimension {
			return nil, nil, Filters{}, Filters{}, unavailable(qerr)
		}
	}
}

// queryVector is the query's vector for the active target's model, from the cache or the embed
// role, with what is missing declared: without a vector, reindexing while a target is being built
// and embed_unavailable otherwise; dense_incomplete when part of the index has no vector yet. A
// target without a model, or whose canary check failed (its vectors come from a model that answers
// differently from the bound one), has no dense side. A vector that, reduced, does not have the
// target's size (the bound model's output dimension was lowered and the reindex has not swapped
// yet) counts as none and is not cached. A vector without length, or with a value that is not
// finite, counts as none, without a notice.
func (s *Service) queryVector(ctx context.Context, view index.View, query string) ([]float32, []Degraded) {
	var degraded []Degraded
	missing := func() ([]float32, []Degraded) {
		code := DegradedEmbed
		if view.Reindexing {
			code = DegradedReindexing
		}
		return nil, append(degraded, Degraded{Code: code})
	}
	if view.Model.ID == uuid.Nil || view.DenseBlocked {
		return missing()
	}
	key := view.Model.ID.String() + "\x00" + strconv.Itoa(view.Model.Dimension) + "\x00" + normalize(query)
	vec, ok := s.vectors.Get(key)
	if !ok {
		vs, err := s.d.AI.Embed(ctx, view.Model.ID, ai.EmbedQuery, []string{query}, false)
		if err != nil || len(vs) != 1 {
			if err != nil {
				s.d.Logger.Debug("search: the query was not embedded", "error", err.Error())
			}
			return missing()
		}
		vec = index.Reduce(vs[0], view.Model.Dimension)
		if len(vec) != view.Model.Dimension {
			s.d.Logger.Debug("search: the query vector does not fit the active target",
				"size", len(vec), "target_size", view.Model.Dimension)
			return missing()
		}
		if !usable(vec) {
			return nil, degraded
		}
		s.vectors.Put(key, vec)
	}
	if view.Coverage < DenseIncompleteBelow {
		c := view.Coverage
		degraded = append(degraded, Degraded{Code: DegradedDense, Coverage: &c})
	}
	return vec, degraded
}

// normalize is the cache key's form of a query: NFC, white space collapsed. Case and accents stay,
// since the model reads them ("avó" is not "avô").
func normalize(query string) string { return strings.Join(strings.Fields(norm.NFC.String(query)), " ") }

// usable reports a vector with length whose values are all finite.
func usable(v []float32) bool {
	var sum float64
	for _, x := range v {
		f := float64(x)
		if math.IsNaN(f) || math.IsInf(f, 0) {
			return false
		}
		sum += f * f
	}
	return sum > 0
}

// candidateLimit is how many candidates the rerank gets: the option, at most what the bound
// reranker takes.
func (s *Service) candidateLimit() int {
	n := s.o.RerankCandidates
	if l, ok := s.d.AI.Limits(ai.RoleRerank); ok && l.RerankMaxDocs > 0 && l.RerankMaxDocs < n {
		n = l.RerankMaxDocs
	}
	return n
}

// retrieve runs the hybrid query: a dense and a sparse prefetch fused by RRF, or the one side that
// exists; without either there is nothing to find.
func (s *Service) retrieve(ctx context.Context, view index.View, vec []float32, lex lexical.Vector, filter *qdrant.Filter) ([]candidate, error) {
	var prefetch []*qdrant.PrefetchQuery
	if vec != nil {
		pf := &qdrant.PrefetchQuery{
			Query: qdrant.NewQueryDense(vec), Using: qdrant.PtrOf(index.VectorDense), Filter: filter, Limit: qdrant.PtrOf(uint64(prefetchLimit)),
		}
		if view.Quantized {
			pf.Params = &qdrant.SearchParams{Quantization: &qdrant.QuantizationSearchParams{Rescore: qdrant.PtrOf(true), Oversampling: qdrant.PtrOf(2.0)}}
		}
		prefetch = append(prefetch, pf)
	}
	if !lex.Empty() {
		prefetch = append(prefetch, &qdrant.PrefetchQuery{
			Query: qdrant.NewQuerySparse(lex.Indices, lex.Values), Using: qdrant.PtrOf(index.VectorLex), Filter: filter,
			Limit: qdrant.PtrOf(uint64(prefetchLimit)),
		})
	}
	req := &qdrant.QueryPoints{
		CollectionName: view.ChunksAlias, Limit: qdrant.PtrOf(uint64(s.candidateLimit())),
		WithPayload: qdrant.NewWithPayloadInclude("node_id", "kind", "text", "name", "title", "locator"),
	}
	switch len(prefetch) {
	case 0:
		return nil, nil
	case 1:
		req.Query, req.Using, req.Filter, req.Params = prefetch[0].Query, prefetch[0].Using, filter, prefetch[0].Params
	default:
		req.Prefetch, req.Query = prefetch, qdrant.NewQueryFusion(qdrant.Fusion_RRF)
	}
	qctx, cancel := s.qdrantContext(ctx)
	defer cancel()
	points, err := s.d.Qdrant.Query(qctx, req)
	if err != nil {
		return nil, err
	}
	out := make([]candidate, 0, len(points))
	for _, p := range points {
		c, ok := candidateOf(p)
		if ok {
			out = append(out, c)
		}
	}
	return out, nil
}

// candidateOf reads a scored point; one without a node id is left out.
func candidateOf(p *qdrant.ScoredPoint) (candidate, bool) {
	payload := p.GetPayload()
	node, err := uuid.Parse(payload["node_id"].GetStringValue())
	if err != nil {
		return candidate{}, false
	}
	chunk, _ := uuid.Parse(p.GetId().GetUuid())
	return candidate{
		ChunkID: chunk, NodeID: node, Kind: payload["kind"].GetStringValue(), Text: payload["text"].GetStringValue(),
		Name: payload["name"].GetStringValue(), Title: payload["title"].GetStringValue(),
		Locator: locatorOf(payload["locator"].GetStructValue().GetFields()), Score: float64(p.GetScore()),
	}, true
}

// locatorOf reads a chunk point's locator.
func locatorOf(f map[string]*qdrant.Value) pipeline.Locator {
	var l pipeline.Locator
	if v, ok := f["page"]; ok {
		page := int(v.GetIntegerValue())
		l.Page = &page
	}
	if v, ok := f["start_ms"]; ok {
		ms := v.GetIntegerValue()
		l.StartMS = &ms
	}
	if v, ok := f["end_ms"]; ok {
		ms := v.GetIntegerValue()
		l.EndMS = &ms
	}
	if v, ok := f["note_id"]; ok {
		if id, err := uuid.Parse(v.GetStringValue()); err == nil {
			l.NoteID = &id
		}
	}
	return l
}
