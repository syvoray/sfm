// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package search

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/syvoray/sfm/server/internal/ai"
)

func TestGroupKeepsThreeBestMatchesPerFile(t *testing.T) {
	a, b := uuid.New(), uuid.New()
	c := func(node uuid.UUID, score float64) candidate {
		return candidate{ChunkID: uuid.New(), NodeID: node, Score: score}
	}
	hits := group([]candidate{c(a, 0.9), c(b, 0.85), c(a, 0.2), c(a, 0.8), c(a, 0.5), c(a, 0.1)})
	if len(hits) != 2 || hits[0].NodeID != a || hits[0].Score != 0.9 || hits[1].NodeID != b {
		t.Fatalf("hits = %+v", hits)
	}
	var scores []float64
	for _, m := range hits[0].Matches {
		scores = append(scores, m.Score)
	}
	if !slices.Equal(scores, []float64{0.9, 0.8, 0.5}) {
		t.Errorf("matches of a = %v, want the three best, best first", scores)
	}
}

// A hit keeps copies of its three best matches and nothing else of the candidates: a slice of
// exactly three, whose texts are cut to MatchTextMaxBytes at a rune boundary. A card passage holds
// the whole card (up to index.CardMaxRunes runes) and stays in a pool for ten minutes.
func TestGroupKeepsBoundedCopiesOfTheBestMatches(t *testing.T) {
	node, other := uuid.New(), uuid.New()
	long := strings.Repeat("ação ", 2000) // 14000 bytes of 1- and 2-byte runes
	var cands []candidate
	for i := range 10 {
		cands = append(cands, candidate{ChunkID: uuid.New(), NodeID: node, Kind: "card", Text: long, Score: float64(10 - i)})
	}
	cands = append(cands, candidate{ChunkID: uuid.New(), NodeID: other, Kind: "content", Text: "curto", Score: 0.5})
	hits := group(cands)
	if len(hits) != 2 || hits[0].NodeID != node || hits[1].NodeID != other {
		t.Fatalf("hits = %+v", hits)
	}
	ms := hits[0].Matches
	if len(ms) != matchesPerFile || cap(ms) != matchesPerFile {
		t.Errorf("matches: len %d, cap %d; want a slice of exactly %d", len(ms), cap(ms), matchesPerFile)
	}
	for _, m := range ms {
		kept := strings.TrimSuffix(m.Text, "…")
		if len(m.Text) > MatchTextMaxBytes || !utf8.ValidString(m.Text) || kept == m.Text || !strings.HasPrefix(long, kept) {
			t.Errorf("match text of %d bytes (%.30q…); want a prefix of the passage, cut at a rune boundary and marked, within %d bytes",
				len(m.Text), m.Text, MatchTextMaxBytes)
		}
	}
	if got := hits[1].Matches[0].Text; got != "curto" {
		t.Errorf("a short passage = %q; want it whole", got)
	}
}

// stubAI answers Rerank with fixed scores and records the documents it was given.
type stubAI struct {
	AI
	scores []float64
	cutoff float64
	err    error
	docs   []string
}

func (s *stubAI) Rerank(_ context.Context, _ string, docs []string) (ai.RerankResult, error) {
	s.docs = docs
	return ai.RerankResult{Scores: s.scores, Cutoff: s.cutoff}, s.err
}

// The reranker sees each passage under its file's title, or name without one; its order wins and
// what scores below its cut-off leaves. Without it, the fusion order stays whole.
func TestRerankOrdersByTheRerankerAndCuts(t *testing.T) {
	cands := func() []candidate {
		return []candidate{
			{ChunkID: uuid.New(), Name: "a.txt", Text: "um", Score: 0.03},
			{ChunkID: uuid.New(), Name: "b.txt", Title: "Contrato", Text: "dois", Score: 0.02},
			{ChunkID: uuid.New(), Name: "c.txt", Text: "três", Score: 0.01},
		}
	}
	stub := &stubAI{scores: []float64{0.2, 0.5, 0.9}, cutoff: 0.3}
	s := New(Deps{AI: stub}, Options{})
	in := cands()
	out, ok := s.rerank(context.Background(), "q", in)
	if !ok || len(out) != 2 || out[0].ChunkID != in[2].ChunkID || out[1].ChunkID != in[1].ChunkID {
		t.Errorf("reranked = %+v, %v; want c (0.9) then b (0.5), a cut", out, ok)
	}
	if !slices.Equal(stub.docs, []string{"a.txt\num", "Contrato\ndois", "c.txt\ntrês"}) {
		t.Errorf("documents = %q", stub.docs)
	}
	stub.err = errors.New("rerank down")
	in = cands()
	if out, ok := s.rerank(context.Background(), "q", in); ok || len(out) != 3 || out[0].ChunkID != in[0].ChunkID {
		t.Errorf("without the reranker = %+v, %v; want the fusion order, whole", out, ok)
	}
}
