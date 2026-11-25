// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package adapters_test

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"testing"

	"github.com/syvoray/sfm/server/internal/ai"
	"github.com/syvoray/sfm/server/internal/ai/adapters"
)

func TestRecordedEmbed(t *testing.T) {
	for _, preset := range openAICompatible {
		t.Run(preset, func(t *testing.T) {
			srv := replay(t, loadRecorded(t, preset, "embed"))
			res, err := adapters.NewOpenAI(endpoint(t, preset, srv.URL)).Embed(context.Background(),
				ai.EmbedCall{Model: "m", Inputs: []string{"a", "b"}, Params: map[string]any{"dimensions": 3}})
			if err != nil {
				t.Fatal(err)
			}
			want := [][]float32{{0.6, 0.8, 0}, {0, 1, 0}}
			if !reflect.DeepEqual(res.Vectors, want) || res.Usage.InputTokens != 7 {
				t.Errorf("result = %+v", res)
			}
			req := srv.Requests()[0]
			if req.Path != "/embeddings" {
				t.Errorf("path = %s", req.Path)
			}
			var body map[string]any
			_ = json.Unmarshal(req.Body, &body)
			if body["model"] != "m" || body["encoding_format"] != "float" || body["dimensions"] != 3.0 ||
				!reflect.DeepEqual(body["input"], []any{"a", "b"}) {
				t.Errorf("body = %s", req.Body)
			}
			if preset == "openrouter" && (res.Cost == nil || *res.Cost != 0.000001) {
				t.Errorf("cost = %v", res.Cost)
			}
		})
	}
}

func TestEmbedCountMismatchIsAnError(t *testing.T) {
	srv := replay(t, recorded{Status: 200, Body: json.RawMessage(`{"data":[{"index":0,"embedding":[1,0]}]}`)})
	_, err := adapters.NewOpenAI(endpoint(t, "vllm", srv.URL)).Embed(context.Background(), ai.EmbedCall{Model: "m", Inputs: []string{"a", "b"}})
	var pe *ai.ProviderError
	if !errors.As(err, &pe) || pe.Status != 502 {
		t.Errorf("err = %v, want a 502 provider error", err)
	}
}

func TestEmbedWithoutIndexesKeepsTheInputOrder(t *testing.T) {
	srv := replay(t, recorded{Status: 200, Body: json.RawMessage(`{"data":[{"embedding":[1,0]},{"embedding":[0,1]}],"usage":{"total_tokens":4}}`)})
	res, err := adapters.NewOpenAI(endpoint(t, "tei", srv.URL)).Embed(context.Background(), ai.EmbedCall{Model: "m", Inputs: []string{"a", "b"}})
	if err != nil || !reflect.DeepEqual(res.Vectors, [][]float32{{1, 0}, {0, 1}}) || res.Usage.InputTokens != 4 {
		t.Errorf("result = %+v, %v", res, err)
	}
	if p := srv.Requests()[0].Path; p != "/v1/embeddings" {
		t.Errorf("path = %s, want the tei preset's", p)
	}
}

func TestEmbedRefusesARepeatedIndexOrAnEmptyVector(t *testing.T) {
	for _, body := range []string{
		`{"data":[{"index":0,"embedding":[1,0]},{"index":0,"embedding":[0,1]}]}`,
		`{"data":[{"index":0,"embedding":[1,0]},{"index":2,"embedding":[0,1]}]}`,
		`{"data":[{"index":0,"embedding":[1,0]},{"index":1,"embedding":[]}]}`,
	} {
		srv := replay(t, recorded{Status: 200, Body: json.RawMessage(body)})
		_, err := adapters.NewOpenAI(endpoint(t, "vllm", srv.URL)).Embed(context.Background(), ai.EmbedCall{Model: "m", Inputs: []string{"a", "b"}})
		var pe *ai.ProviderError
		if !errors.As(err, &pe) || pe.Status != 502 {
			t.Errorf("%s: err = %v", body, err)
		}
	}
}
