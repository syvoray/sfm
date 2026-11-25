// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package adapters

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"github.com/syvoray/sfm/server/internal/ai"
)

// RerankLLMBatch is the most candidates rerank-llm scores in one chat call (spec §13.2 lowers the
// candidate count to 30 for it).
const RerankLLMBatch = 30

// RerankLLM scores candidates with a chat model: integers 0 to 10 in JSON, normalised to [0, 1].
type RerankLLM struct {
	chat ai.ChatRef
}

// NewRerankLLM returns the adapter that reranks through chat.
func NewRerankLLM(chat ai.ChatRef) *RerankLLM { return &RerankLLM{chat: chat} }

const rerankLLMSystem = "You judge how relevant each candidate passage is to a search query. " +
	"Score every candidate from 0 (unrelated) to 10 (answers the query directly).\n\n" + ai.UntrustedPreamble

// Rerank scores the documents in batches of RerankLLMBatch, one structured chat call per batch.
func (r *RerankLLM) Rerank(ctx context.Context, call ai.RerankCall) (ai.RerankScores, error) {
	res := ai.RerankScores{Scores: make([]float64, 0, len(call.Documents)), Usage: ai.Usage{Documents: len(call.Documents)}}
	var (
		cost     float64
		haveCost bool
	)
	for start := 0; start < len(call.Documents); start += RerankLLMBatch {
		batch := call.Documents[start:min(start+RerankLLMBatch, len(call.Documents))]
		scores, cr, err := r.batch(ctx, call.Model, call.Query, batch)
		res.Usage.InputTokens += cr.Usage.InputTokens
		res.Usage.OutputTokens += cr.Usage.OutputTokens
		if cr.Cost != nil {
			cost += *cr.Cost
			haveCost = true
		}
		if err != nil {
			// What the answered batches used goes back with the error, to be metered.
			partial := ai.RerankScores{Usage: res.Usage}
			if haveCost {
				partial.Cost = &cost
			}
			return partial, err
		}
		for _, s := range scores {
			res.Scores = append(res.Scores, float64(s)/10)
		}
	}
	if haveCost {
		res.Cost = &cost
	}
	return res, nil
}

// batch scores one batch: exactly len(docs) integers from 0 to 10, in order.
func (r *RerankLLM) batch(ctx context.Context, model, query string, docs []string) ([]int, ai.ChatResult, error) {
	n := len(docs)
	schema, err := ai.CompileSchema(json.RawMessage(fmt.Sprintf(`{"type":"object","additionalProperties":false,`+
		`"required":["scores"],"properties":{"scores":{"type":"array","minItems":%d,"maxItems":%d,`+
		`"items":{"type":"integer","minimum":0,"maximum":10}}}}`, n, n)))
	if err != nil {
		return nil, ai.ChatResult{}, err
	}
	var user strings.Builder
	user.WriteString("Query:\n" + ai.Untrusted("query", query) + "\n\nCandidates:\n")
	for i, doc := range docs {
		user.WriteString("[" + strconv.Itoa(i) + "]\n" + ai.Untrusted("candidate", doc) + "\n")
	}
	user.WriteString("\nReply with {\"scores\": [...]} holding exactly " + strconv.Itoa(n) +
		" integers, one per candidate, in order.")
	doc, cr, err := ai.StructuredChat(ctx, r.chat.Chat, ai.ChatCall{
		Model: model, System: rerankLLMSystem, MaxTokens: 512, Extra: r.chat.Extra,
		Messages: []ai.Message{{Role: "user", Parts: []ai.Part{{Text: user.String()}}}},
	}, schema, r.chat.Tier)
	if err != nil {
		return nil, cr, err
	}
	var out struct {
		Scores []int `json:"scores"`
	}
	if err := json.Unmarshal(doc, &out); err != nil {
		return nil, cr, fmt.Errorf("%w: %w", ai.ErrInvalidOutput, err)
	}
	return out.Scores, cr, nil
}
