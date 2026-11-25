// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package adapters

import (
	"context"
	"fmt"
	"net/http"

	"github.com/syvoray/sfm/server/internal/ai"
)

// Embed posts {"model","input","encoding_format":"float"} plus Settings.Embed.ExtraBody and call.Params to
// Settings.Embed.Path (default /embeddings) and returns the vectors in input order (by data[].index).
// A count that differs from the inputs is a *ai.ProviderError with status 502.
func (o *OpenAI) Embed(ctx context.Context, call ai.EmbedCall) (ai.EmbedResult, error) {
	s := o.ep.Settings.Embed
	path := s.Path
	if path == "" {
		path = "/embeddings"
	}
	body := map[string]any{"model": call.Model, "input": call.Inputs, "encoding_format": "float"}
	deepMerge(body, s.ExtraBody)
	deepMerge(body, call.Params)
	var reply struct {
		Data []struct {
			Index     *int      `json:"index"`
			Embedding []float32 `json:"embedding"`
		} `json:"data"`
		Usage *struct {
			PromptTokens int      `json:"prompt_tokens"`
			TotalTokens  int      `json:"total_tokens"`
			Cost         *float64 `json:"cost"`
		} `json:"usage"`
	}
	if err := postJSON(ctx, o.ep, path, body, &reply); err != nil {
		return ai.EmbedResult{}, err
	}
	if len(reply.Data) != len(call.Inputs) {
		return ai.EmbedResult{}, badReply("the provider returned %d vectors for %d inputs", len(reply.Data), len(call.Inputs))
	}
	vectors := make([][]float32, len(call.Inputs))
	for pos, d := range reply.Data {
		i := pos // a reply without indexes is in input order
		if d.Index != nil {
			i = *d.Index
		}
		if i < 0 || i >= len(vectors) || vectors[i] != nil {
			return ai.EmbedResult{}, badReply("the provider returned vector %d twice or out of range", i)
		}
		if len(d.Embedding) == 0 {
			return ai.EmbedResult{}, badReply("the provider returned an empty vector for input %d", i)
		}
		vectors[i] = d.Embedding
	}
	res := ai.EmbedResult{Vectors: vectors}
	if u := reply.Usage; u != nil {
		res.Usage.InputTokens = u.PromptTokens
		if res.Usage.InputTokens == 0 {
			res.Usage.InputTokens = u.TotalTokens
		}
		if u.Cost != nil {
			c := *u.Cost
			res.Cost = &c
		}
	}
	return res, nil
}

// badReply is a 200 that does not answer the request, reported like a bad gateway.
func badReply(format string, args ...any) *ai.ProviderError {
	return ai.NewProviderError(http.StatusBadGateway, nil, []byte(fmt.Sprintf(format, args...)))
}
