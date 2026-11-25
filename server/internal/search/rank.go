// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package search

import (
	"cmp"
	"context"
	"slices"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
)

// matchesPerFile is how many passages a hit shows.
const matchesPerFile = 3

// rank retrieves the candidates and reorders them with the rerank role (spec §13.2). inferred, when
// not nil, waits for query understanding; applied are the filters used and used the inferred ones
// among them.
func (s *Service) rank(ctx context.Context, query string, spaces []uuid.UUID, f Filters, inferred func() Filters,
	timings map[string]time.Duration) (cands []candidate, degraded []Degraded, applied, used Filters, err error) {
	cands, degraded, applied, used, err = s.candidates(ctx, query, spaces, f, inferred, timings)
	if err != nil {
		return nil, nil, Filters{}, Filters{}, err
	}
	at := s.o.Now()
	cands, ok := s.rerank(ctx, query, cands)
	timings["rerank"] = s.o.Now().Sub(at)
	if !ok {
		degraded = append(degraded, Degraded{Code: DegradedRerank})
	}
	return cands, degraded, applied, used, nil
}

// rerank scores the candidates with the rerank role: each document is the file's title (its name
// without one) and the passage. The reranker's order wins and what scores below its calibrated
// cut-off leaves. When the rerank fails, the fusion order stays, with no cut-off, and ok is false.
func (s *Service) rerank(ctx context.Context, query string, cands []candidate) (out []candidate, ok bool) {
	if len(cands) == 0 {
		return cands, true
	}
	docs := make([]string, len(cands))
	for i, c := range cands {
		head := c.Title
		if head == "" {
			head = c.Name
		}
		docs[i] = head + "\n" + c.Text
	}
	return s.rerankDocs(ctx, query, cands, docs)
}

// rerankDocs scores docs (one per candidate) against query and keeps the candidates at or above the
// calibrated cut-off, best first; on failure the candidates stay as they are and ok is false.
func (s *Service) rerankDocs(ctx context.Context, query string, cands []candidate, docs []string) (out []candidate, ok bool) {
	rr, err := s.d.AI.Rerank(ctx, query, docs)
	if err != nil || len(rr.Scores) != len(cands) {
		if err != nil {
			s.d.Logger.Debug("search: the rerank failed", "error", err.Error())
		}
		return cands, false
	}
	for i := range cands {
		cands[i].Score = rr.Scores[i]
		if cands[i].Score >= rr.Cutoff {
			out = append(out, cands[i])
		}
	}
	slices.SortStableFunc(out, func(a, b candidate) int { return cmp.Compare(b.Score, a.Score) })
	return out, true
}

// group gathers candidates into one hit per file: the file's score is that of its best passage,
// with up to three passages, best first, and files by score. Equal scores keep their order. The hits
// share no memory with the candidates: their matches are new slices of at most three, with texts
// cut by snippet, so a pool keeps only what its pages show.
func group(cands []candidate) []Hit {
	at := make(map[uuid.UUID]int, len(cands))
	var files [][]candidate // by file, in order of first appearance
	for _, c := range cands {
		i, ok := at[c.NodeID]
		if !ok {
			i = len(files)
			at[c.NodeID] = i
			files = append(files, nil)
		}
		files[i] = append(files[i], c)
	}
	hits := make([]Hit, len(files))
	for i, cs := range files {
		slices.SortStableFunc(cs, func(a, b candidate) int { return cmp.Compare(b.Score, a.Score) })
		ms := make([]Match, min(len(cs), matchesPerFile))
		for j := range ms {
			ms[j] = cs[j].match()
		}
		hits[i] = Hit{NodeID: cs[0].NodeID, Score: cs[0].Score, Matches: ms}
	}
	slices.SortStableFunc(hits, func(a, b Hit) int { return cmp.Compare(b.Score, a.Score) })
	return hits
}

// snippet is text when it fits in MatchTextMaxBytes; otherwise its start, cut at a rune boundary,
// and "…", in a new string that keeps nothing of text alive.
func snippet(text string) string {
	if len(text) <= MatchTextMaxBytes {
		return text
	}
	cut := MatchTextMaxBytes - len("…")
	for cut > 0 && !utf8.RuneStart(text[cut]) {
		cut--
	}
	return text[:cut] + "…"
}
