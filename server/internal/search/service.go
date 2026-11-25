// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package search

import (
	"context"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/qdrant/go-client/qdrant"

	"github.com/syvoray/sfm/server/internal/ai"
	"github.com/syvoray/sfm/server/internal/apperr"
	"github.com/syvoray/sfm/server/internal/auth"
	"github.com/syvoray/sfm/server/internal/files"
	"github.com/syvoray/sfm/server/internal/index"
	"github.com/syvoray/sfm/server/internal/store/db"
)

// AI is what search needs from the AI layer. *ai.Service satisfies it.
type AI interface {
	Embed(ctx context.Context, model uuid.UUID, kind ai.EmbedKind, texts []string, background bool) ([][]float32, error)
	Rerank(ctx context.Context, query string, docs []string) (ai.RerankResult, error)
	Chat(ctx context.Context, role ai.Role, req ai.ChatRequest) (ai.ChatResponse, error)
	Limits(role ai.Role) (ai.Limits, bool)
	Status(role ai.Role) ai.RoleStatus
	QueryUnderstandingEnabled() bool
}

// Files is what search needs from files. *files.Service satisfies it.
type Files interface {
	AccessibleSpaces(ctx context.Context, userID uuid.UUID) ([]uuid.UUID, error)
	Authorize(ctx context.Context, p auth.Principal, nodeID uuid.UUID, need files.Access) (files.Node, error)
	TopTags(ctx context.Context, spaceID uuid.UUID, limit int) ([]string, error)
	Hydrate(ctx context.Context, p auth.Principal, nodeIDs []uuid.UUID) ([]files.FileView, error)
}

// Index is the read side of the index. *index.Catalog satisfies it.
type Index interface {
	View(ctx context.Context, fresh bool) (index.View, error)
}

// Deps are what search reads.
type Deps struct {
	Qdrant   *qdrant.Client // read only: Query, Get, Scroll
	Index    Index
	AI       AI
	Files    Files
	Taxonomy Taxonomy    // nil: no category is inferred
	Queries  *db.Queries // search.sql (Task 18)
	Logger   *slog.Logger
}

// Options tune search.
type Options struct {
	Strict            bool          // SFM_SEARCH_STRICT
	RerankCandidates  int           // SFM_SEARCH_RERANK_CANDIDATES; 64 when 0
	UnderstandTimeout time.Duration // 1.5 s when 0
	Now               func() time.Time
	Metrics           *Metrics // nil records nothing
}

// Defaults of Options and of a request.
const (
	defaultCandidates = 64
	defaultUnderstand = 1500 * time.Millisecond
	defaultLimit      = 20
	defaultSimilar    = 10
	defaultSuggest    = 8
	maxSuggest        = 20
	maxLimit          = 50
	queryVectorTTL    = 5 * time.Minute
	queryVectorCache  = 1000
)

// qdrantTimeout bounds each Qdrant call of a request. A Qdrant that does not answer (a name that
// does not resolve, a host that drops packets) gives a 503 within seconds instead of after gRPC's own
// connection timeout; a request whose context ends sooner still ends sooner.
const qdrantTimeout = 5 * time.Second

// Service runs searches.
type Service struct {
	d             Deps
	o             Options
	vectors       *ttlCache[string, []float32]
	pools         *poolStore
	qdrantTimeout time.Duration // qdrantTimeout; tests shorten it
}

// New builds the search service.
func New(d Deps, o Options) *Service {
	if d.Logger == nil {
		d.Logger = slog.New(slog.DiscardHandler)
	}
	if o.RerankCandidates <= 0 {
		o.RerankCandidates = defaultCandidates
	}
	if o.UnderstandTimeout <= 0 {
		o.UnderstandTimeout = defaultUnderstand
	}
	if o.Now == nil {
		o.Now = time.Now
	}
	return &Service{
		d: d, o: o,
		vectors:       newTTLCache[string, []float32](queryVectorCache, queryVectorTTL, o.Now),
		pools:         newPoolStore(o.Now),
		qdrantTimeout: qdrantTimeout,
	}
}

// Search runs the pipeline of spec §13.2: retrieval, rerank, cut-off, grouping and pages. The first
// page keeps the grouped files for the pages after it, which only hydrate. Errors: apperr.Invalid
// "query_empty" (blank query) and "cursor_invalid", apperr.Unavailable "index_unavailable" (no
// active target, or Qdrant failed) and "search_degraded" (strict mode with a notice).
func (s *Service) Search(ctx context.Context, p auth.Principal, req Request) (Result, error) {
	start := s.o.Now()
	if req.Cursor != "" {
		return s.nextPage(ctx, p, req, start)
	}
	query := strings.TrimSpace(req.Query)
	if query == "" {
		return Result{}, apperr.New(apperr.Invalid, "query_empty", "type something to search for")
	}
	res := Result{Applied: req.Filters, Timings: map[string]time.Duration{}}
	spaces, err := s.readableSpaces(ctx, p, req.SpaceIDs)
	if err != nil {
		return Result{}, err
	}
	if len(spaces) == 0 {
		res.Timings["total"] = s.o.Now().Sub(start)
		return res, nil
	}
	var inferred func() Filters
	if s.d.AI.QueryUnderstandingEnabled() && !req.SkipUnderstanding {
		inferred = s.understand(ctx, query, spaces, res.Timings) // runs while the query is embedded
	}
	ranked, degraded, applied, used, err := s.rank(ctx, query, spaces, req.Filters, inferred, res.Timings)
	if err != nil {
		return Result{}, err
	}
	if err := s.strict(degraded); err != nil {
		return Result{}, err
	}
	res.Degraded, res.Applied, res.Inferred = degraded, applied, used
	hits := group(ranked)
	var next int
	if res.Hits, next, err = s.page(ctx, p, hits, 0, req.Limit, res.Timings); err != nil {
		return Result{}, err
	}
	if next < len(hits) {
		id, err := newPoolID()
		if err != nil {
			return Result{}, err
		}
		// No cursor goes back to this page: the pool keeps the files after it, in a slice of their own.
		s.pools.Put(id, &pool{user: p.UserID, applied: res.Applied, inferred: res.Inferred, degraded: degraded,
			hits: slices.Clone(hits[next:])})
		res.NextCursor = encodeCursor(id, 0)
	}
	res.Timings["total"] = s.o.Now().Sub(start)
	s.o.Metrics.observe(res)
	return res, nil
}

// readableSpaces are the spaces the principal reads, narrowed to wanted when it is not empty.
func (s *Service) readableSpaces(ctx context.Context, p auth.Principal, wanted []uuid.UUID) ([]uuid.UUID, error) {
	readable, err := s.d.Files.AccessibleSpaces(ctx, p.UserID)
	if err != nil {
		return nil, fmt.Errorf("search: readable spaces: %w", err)
	}
	if len(wanted) == 0 {
		return readable, nil
	}
	var out []uuid.UUID
	for _, sp := range wanted {
		if slices.Contains(readable, sp) && !slices.Contains(out, sp) {
			out = append(out, sp)
		}
	}
	return out, nil
}

// qdrantContext is ctx bounded by the Qdrant deadline, for one call.
func (s *Service) qdrantContext(ctx context.Context) (context.Context, context.CancelFunc) {
	return context.WithTimeout(ctx, s.qdrantTimeout)
}

// unavailable is the error of a search that the index cannot serve.
func unavailable(err error) error {
	if err == nil {
		return apperr.New(apperr.Unavailable, "index_unavailable", "the search index is unavailable")
	}
	return apperr.Wrap(apperr.Unavailable, "index_unavailable", "the search index is unavailable", err)
}
