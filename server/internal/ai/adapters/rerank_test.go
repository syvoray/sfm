// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package adapters_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/syvoray/sfm/server/internal/ai"
	"github.com/syvoray/sfm/server/internal/ai/adapters"
	"github.com/syvoray/sfm/server/internal/ai/catalog"
)

var rerankDocs = []string{"Bananas are rich in potassium.", "Paris is the capital of France.", "My bicycle has a flat tire."}

func TestRecordedRerank(t *testing.T) {
	for _, preset := range []string{"openrouter", "vllm", "llamacpp"} {
		t.Run(preset, func(t *testing.T) {
			srv := replay(t, loadRecorded(t, preset, "rerank"))
			res, err := adapters.NewRerankHTTP(endpoint(t, preset, srv.URL)).Rerank(context.Background(),
				ai.RerankCall{Model: "r", Query: "capital of France", Documents: rerankDocs})
			if err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(res.Scores, []float64{0.01, 0.98, 0.02}) || res.Usage.Documents != 3 || res.Usage.InputTokens != 42 {
				t.Errorf("result = %+v", res)
			}
			req := srv.Requests()[0]
			if req.Path != "/rerank" {
				t.Errorf("path = %s", req.Path)
			}
			var body map[string]any
			_ = json.Unmarshal(req.Body, &body)
			if body["model"] != "r" || body["query"] != "capital of France" || body["top_n"] != 3.0 || len(body["documents"].([]any)) != 3 {
				t.Errorf("body = %s", req.Body)
			}
		})
	}
}

func TestRerankFieldVariants(t *testing.T) {
	tei := replay(t, recorded{Status: 200, Body: json.RawMessage(`[{"index":1,"score":0.9},{"index":0,"score":0.1},{"index":2,"score":0.05}]`)})
	ep := endpoint(t, "tei", tei.URL)
	res, err := adapters.NewRerankHTTP(ep).Rerank(context.Background(), ai.RerankCall{Model: "ignored", Query: "q", Documents: rerankDocs})
	if err != nil || !slices.Equal(res.Scores, []float64{0.1, 0.9, 0.05}) {
		t.Fatalf("tei: %+v, %v", res, err)
	}
	assertJSONEqual(t, tei.Requests()[0].Body, `{"query":"q","texts":["Bananas are rich in potassium.","Paris is the capital of France.","My bicycle has a flat tire."]}`)

	voyage := replay(t, recorded{Status: 200, Body: json.RawMessage(`{"object":"list","data":[{"index":2,"relevance_score":0.5},{"index":1,"relevance_score":0.7},{"index":0,"relevance_score":0.1}],"usage":{"total_tokens":12}}`)})
	res, err = adapters.NewRerankHTTP(endpoint(t, "voyage", voyage.URL)).Rerank(context.Background(), ai.RerankCall{Model: "rerank-2", Query: "q", Documents: rerankDocs})
	if err != nil || !slices.Equal(res.Scores, []float64{0.1, 0.7, 0.5}) {
		t.Fatalf("voyage: %+v, %v", res, err)
	}
	var body map[string]any
	_ = json.Unmarshal(voyage.Requests()[0].Body, &body)
	if body["top_k"] != 3.0 || body["top_n"] != nil {
		t.Errorf("voyage body = %s", voyage.Requests()[0].Body)
	}
}

func TestRerankMissingScoreIsAnError(t *testing.T) {
	srv := replay(t, recorded{Status: 200, Body: json.RawMessage(`{"results":[{"index":0,"relevance_score":0.5}]}`)})
	_, err := adapters.NewRerankHTTP(endpoint(t, "vllm", srv.URL)).Rerank(context.Background(), ai.RerankCall{Model: "r", Query: "q", Documents: rerankDocs})
	var pe *ai.ProviderError
	if !errors.As(err, &pe) || pe.Status != 502 {
		t.Errorf("err = %v", err)
	}
}

// scoringChat answers rerank-llm with one score per candidate: 10 for candidates that mention "Paris",
// 0 otherwise. When wrongFirst is set, its first reply has one score too few.
type scoringChat struct {
	calls      []ai.ChatCall
	wrongFirst bool
}

func (s *scoringChat) Chat(_ context.Context, c ai.ChatCall) (ai.ChatResult, error) {
	s.calls = append(s.calls, c)
	user := c.Messages[0].Parts[0].Text
	n := strings.Count(user, "<untrusted_content label=\"candidate\">")
	scores := make([]int, 0, n)
	for i := 0; i < n; i++ {
		block := strings.SplitN(strings.SplitN(user, fmt.Sprintf("[%d]\n", i), 2)[1], "</untrusted_content>", 2)[0]
		if strings.Contains(block, "Paris") {
			scores = append(scores, 10)
		} else {
			scores = append(scores, 0)
		}
	}
	if s.wrongFirst && len(s.calls) == 1 {
		scores = scores[1:]
	}
	b, _ := json.Marshal(map[string]any{"scores": scores})
	return ai.ChatResult{Text: string(b), FinishReason: ai.FinishStop, Usage: ai.Usage{InputTokens: 100, OutputTokens: 20}}, nil
}

func (s *scoringChat) ChatStream(ctx context.Context, c ai.ChatCall, _ func(string)) (ai.ChatResult, error) {
	return s.Chat(ctx, c)
}

func TestRerankLLMBatchesOf30AndNormalises(t *testing.T) {
	docs := make([]string, 70)
	for i := range docs {
		docs[i] = fmt.Sprintf("Passage %d about trains.", i)
	}
	docs[42] = "Paris is the capital of France."
	chat := &scoringChat{}
	off := map[string]any{"chat_template_kwargs": map[string]any{"enable_thinking": false}}
	res, err := adapters.NewRerankLLM(ai.ChatRef{Chat: chat, Tier: catalog.TierJSONSchema, Extra: off}).
		Rerank(context.Background(), ai.RerankCall{Model: "qwen", Query: "capital of France", Documents: docs})
	if err != nil {
		t.Fatal(err)
	}
	if len(chat.calls) != 3 || len(res.Scores) != 70 || res.Scores[42] != 1.0 || res.Scores[0] != 0 {
		t.Errorf("%d calls, scores[42] = %v", len(chat.calls), res.Scores[42])
	}
	if res.Usage.Documents != 70 || res.Usage.InputTokens != 300 {
		t.Errorf("usage = %+v", res.Usage)
	}
	first := chat.calls[0]
	if first.Model != "qwen" || !reflect.DeepEqual(first.Extra, off) || first.Output != catalog.TierJSONSchema ||
		!strings.Contains(first.System, ai.UntrustedPreamble) || strings.Count(first.Messages[0].Parts[0].Text, "<untrusted_content label=\"candidate\">") != 30 {
		t.Errorf("first call = %+v", first)
	}
}

func TestRerankLLMRepairsAWrongCount(t *testing.T) {
	chat := &scoringChat{wrongFirst: true}
	res, err := adapters.NewRerankLLM(ai.ChatRef{Chat: chat, Tier: catalog.TierPrompt}).
		Rerank(context.Background(), ai.RerankCall{Model: "m", Query: "capital of France", Documents: rerankDocs})
	if err != nil || len(chat.calls) != 2 || !slices.Equal(res.Scores, []float64{0, 1, 0}) {
		t.Errorf("scores %v, err %v, %d calls", res.Scores, err, len(chat.calls))
	}
}

// Spec §9.7: the rerank route of OpenRouter also asks for providers that keep no data.
func TestRerankHTTPSendsThePresetExtraBody(t *testing.T) {
	srv := replay(t, loadRecorded(t, "openrouter", "rerank"))
	res, err := adapters.NewRerankHTTP(endpoint(t, "openrouter", srv.URL)).Rerank(context.Background(),
		ai.RerankCall{Model: "cohere/rerank-v3.5", Query: "capital of France", Documents: rerankDocs})
	if err != nil || res.Cost == nil || *res.Cost != 0.002 {
		t.Fatalf("result = %+v, %v", res, err)
	}
	var body map[string]any
	_ = json.Unmarshal(srv.Requests()[0].Body, &body)
	if p, _ := body["provider"].(map[string]any); p["data_collection"] != "deny" {
		t.Errorf("body = %s", srv.Requests()[0].Body)
	}
}

func TestRerankHTTPWithoutDocumentsSendsNothing(t *testing.T) {
	srv := replay(t, loadRecorded(t, "vllm", "rerank"))
	res, err := adapters.NewRerankHTTP(endpoint(t, "vllm", srv.URL)).Rerank(context.Background(), ai.RerankCall{Model: "r", Query: "q"})
	if err != nil || len(res.Scores) != 0 || len(srv.Requests()) != 0 {
		t.Errorf("result = %+v, %v, %d requests", res, err, len(srv.Requests()))
	}
}

func TestRerankHTTPRefusesADocumentNamedTwice(t *testing.T) {
	srv := replay(t, recorded{Status: 200, Body: json.RawMessage(`{"results":[{"index":0,"relevance_score":0.5},{"index":0,"relevance_score":0.4},{"index":1,"relevance_score":0.3}]}`)})
	_, err := adapters.NewRerankHTTP(endpoint(t, "vllm", srv.URL)).Rerank(context.Background(), ai.RerankCall{Model: "r", Query: "q", Documents: rerankDocs})
	var pe *ai.ProviderError
	if !errors.As(err, &pe) || pe.Status != 502 {
		t.Errorf("err = %v", err)
	}
}
