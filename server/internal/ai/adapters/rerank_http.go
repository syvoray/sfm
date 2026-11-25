// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package adapters

import (
	"context"
	"encoding/json"

	"github.com/syvoray/sfm/server/internal/ai"
)

// RerankHTTP speaks the Cohere/Jina rerank shape and the variants of Settings.Rerank.
type RerankHTTP struct {
	ep ai.Endpoint
}

// NewRerankHTTP returns the adapter for ep.
func NewRerankHTTP(ep ai.Endpoint) *RerankHTTP { return &RerankHTTP{ep: ep} }

// omitted is the field name that means "do not send this field" (or, for results, a bare array).
const omitted = "-"

func or(v, def string) string {
	if v == "" {
		return def
	}
	return v
}

// Rerank posts the query and the documents and returns one score per document, in document order.
func (r *RerankHTTP) Rerank(ctx context.Context, call ai.RerankCall) (ai.RerankScores, error) {
	n := len(call.Documents)
	if n == 0 {
		return ai.RerankScores{Scores: []float64{}}, nil
	}
	s := r.ep.Settings.Rerank
	body := map[string]any{"query": call.Query, or(s.DocumentsField, "documents"): call.Documents}
	if f := or(s.ModelField, "model"); f != omitted {
		body[f] = call.Model
	}
	if f := or(s.TopNField, "top_n"); f != omitted {
		body[f] = n
	}
	deepMerge(body, s.ExtraBody)
	var raw json.RawMessage
	if err := postJSON(ctx, r.ep, or(s.Path, "/rerank"), body, &raw); err != nil {
		return ai.RerankScores{}, err
	}
	var top struct {
		Usage *struct {
			TotalTokens  int      `json:"total_tokens"`
			PromptTokens int      `json:"prompt_tokens"`
			Cost         *float64 `json:"cost"`
		} `json:"usage"`
	}
	listRaw := raw
	if f := or(s.ResultsField, "results"); f != omitted {
		var obj map[string]json.RawMessage
		if json.Unmarshal(raw, &obj) != nil {
			return ai.RerankScores{}, badReply("the rerank reply is not an object")
		}
		listRaw = obj[f]
		_ = json.Unmarshal(raw, &top)
	}
	var list []map[string]json.RawMessage
	if json.Unmarshal(listRaw, &list) != nil {
		return ai.RerankScores{}, badReply("the rerank reply has no list of results")
	}
	scoreField := or(s.ScoreField, "relevance_score")
	scores, seen := make([]float64, n), make([]bool, n)
	for _, item := range list {
		var i int
		var score float64
		if json.Unmarshal(item["index"], &i) != nil || json.Unmarshal(item[scoreField], &score) != nil {
			return ai.RerankScores{}, badReply("a rerank result lacks its index or its %s", scoreField)
		}
		if i < 0 || i >= n || seen[i] {
			return ai.RerankScores{}, badReply("the rerank reply names document %d twice or out of range", i)
		}
		scores[i], seen[i] = score, true
	}
	for i, ok := range seen {
		if !ok {
			return ai.RerankScores{}, badReply("the rerank reply has no score for document %d", i)
		}
	}
	res := ai.RerankScores{Scores: scores, Usage: ai.Usage{Documents: n}}
	if u := top.Usage; u != nil {
		res.Usage.InputTokens = u.TotalTokens
		if res.Usage.InputTokens == 0 {
			res.Usage.InputTokens = u.PromptTokens
		}
		if u.Cost != nil {
			c := *u.Cost
			res.Cost = &c
		}
	}
	return res, nil
}
