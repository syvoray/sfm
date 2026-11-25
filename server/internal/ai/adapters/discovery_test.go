// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package adapters_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"testing"

	"github.com/syvoray/sfm/server/internal/ai"
	"github.com/syvoray/sfm/server/internal/ai/adapters"
	"github.com/syvoray/sfm/server/internal/ai/catalog"
)

func requestLines(srv *replayServer) []string {
	var out []string
	for _, r := range srv.Requests() {
		line := r.Method + " " + r.Path
		if r.Query != "" {
			line += "?" + r.Query
		}
		out = append(out, line)
	}
	return out
}

func mustJSON(t *testing.T, v any) []byte {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestRecordedDiscovery(t *testing.T) {
	cases := []struct {
		preset, suffix string
		recorded       []string
		requests       []string
		want           string
	}{
		{"openai", "", []string{"models"}, []string{"GET /models"},
			`[{"Name":"gpt-5-mini","Roles":null,"Profile":{}},{"Name":"text-embedding-3-small","Roles":null,"Profile":{}}]`},
		{"vllm", "/v1", []string{"models"}, []string{"GET /v1/models"},
			`[{"Name":"Qwen/Qwen3.8-27B","Roles":null,"Profile":{"chat":{"context_tokens":131072},"embed":{"max_input_tokens":131072}}},
			  {"Name":"Qwen/Qwen3-Embedding-8B","Roles":null,"Profile":{"chat":{"context_tokens":32768},"embed":{"max_input_tokens":32768}}}]`},
		{"llamacpp", "/v1", []string{"models", "props"}, []string{"GET /v1/models", "GET /props"},
			`[{"Name":"qwen3.8-27b","Roles":null,"Profile":{"chat":{"context_tokens":32768},"embed":{"max_input_tokens":32768}}}]`},
		{"ollama", "/v1", []string{"models", "show_chat", "show_embed"}, []string{"GET /v1/models", "POST /api/show", "POST /api/show"},
			`[{"Name":"qwen3.8:27b","Roles":["chat","vision"],"Profile":{"chat":{"context_tokens":262144,"images":true}}},
			  {"Name":"qwen3-embedding:8b","Roles":["embed"],"Profile":{"embed":{"dimension":4096,"max_input_tokens":32768}}}]`},
		{"lmstudio", "/v1", []string{"models", "models_native"}, []string{"GET /v1/models", "GET /api/v1/models"},
			`[{"Name":"qwen3.8-27b","Roles":["chat","vision"],"Profile":{"chat":{"context_tokens":16384,"images":true}}},
			  {"Name":"text-embedding-qwen3-embedding-8b","Roles":["embed"],"Profile":{"embed":{"max_input_tokens":32768}}}]`},
		{"openrouter", "", []string{"models"}, []string{"GET /models?output_modalities=all"},
			`[{"Name":"qwen/qwen3.8-27b","Roles":["chat","vision"],"Profile":{
				"chat":{"context_tokens":262144,"max_output_tokens":32768,"images":true,"structured_output":"json_schema"},
				"price":{"input_per_mtok":0.2,"output_per_mtok":0.8}}},
			  {"Name":"qwen/qwen3-embedding-8b","Roles":["embed"],"Profile":{
				"embed":{"max_input_tokens":32768},"price":{"input_per_mtok":0.01,"output_per_mtok":0}}}]`},
		{"anthropic", "", []string{"models", "models_page2"},
			[]string{"GET /v1/models?limit=1000", "GET /v1/models?after_id=claude-sonnet-5&limit=1000"},
			`[{"Name":"claude-sonnet-5","Roles":["chat","vision"],"Profile":{"chat":{
				"context_tokens":1000000,"max_output_tokens":128000,"images":true,"structured_output":"json_schema"}}},
			  {"Name":"claude-haiku-5","Roles":["chat","vision"],"Profile":{"chat":{
				"context_tokens":200000,"max_output_tokens":64000,"images":true,"structured_output":"json_schema",
				"reasoning":{"off":{"thinking":{"type":"disabled"}}}}}}]`},
	}
	for _, tc := range cases {
		t.Run(tc.preset, func(t *testing.T) {
			var rs []recorded
			for _, name := range tc.recorded {
				rs = append(rs, loadRecorded(t, tc.preset, name))
			}
			srv := replay(t, rs...)
			p, _ := catalog.Default().Preset(tc.preset)
			d, err := adapters.New().Discoverer(p.Discovery, endpoint(t, tc.preset, srv.URL+tc.suffix))
			if err != nil {
				t.Fatal(err)
			}
			got, err := d.Models(context.Background())
			if err != nil {
				t.Fatal(err)
			}
			assertJSONEqual(t, mustJSON(t, got), tc.want)
			if lines := requestLines(srv); !slices.Equal(lines, tc.requests) {
				t.Errorf("requests = %q, want %q", lines, tc.requests)
			}
		})
	}
}

func TestNamesMakesOneRequest(t *testing.T) {
	srv := replay(t, loadRecorded(t, "ollama", "models"))
	d, _ := adapters.New().Discoverer(catalog.DiscoveryOllama, endpoint(t, "ollama", srv.URL+"/v1"))
	names, err := d.Names(context.Background())
	if err != nil || !slices.Equal(names, []string{"qwen3.8:27b", "qwen3-embedding:8b"}) || len(srv.Requests()) != 1 {
		t.Errorf("names %v, err %v, %d requests", names, err, len(srv.Requests()))
	}
}

func TestOllamaShowFailureKeepsTheModel(t *testing.T) {
	notFound := recorded{Status: 404, Body: json.RawMessage(`{"error":"model 'qwen3.8:27b' not found"}`)}
	srv := replay(t, loadRecorded(t, "ollama", "models"), notFound, loadRecorded(t, "ollama", "show_embed"))
	d, _ := adapters.New().Discoverer(catalog.DiscoveryOllama, endpoint(t, "ollama", srv.URL+"/v1"))
	got, err := d.Models(context.Background())
	if err != nil || len(got) != 2 || got[0].Name != "qwen3.8:27b" || got[0].Roles != nil || !slices.Equal(got[1].Roles, []ai.Role{ai.RoleEmbed}) {
		t.Errorf("got %+v, %v", got, err)
	}
}

func TestLlamaCppWithoutPropsUsesTheTrainedContext(t *testing.T) {
	srv := replay(t, loadRecorded(t, "llamacpp", "models"), recorded{Status: 404, Text: "Not Found"})
	d, _ := adapters.New().Discoverer(catalog.DiscoveryLlamaCpp, endpoint(t, "llamacpp", srv.URL+"/v1"))
	got, err := d.Models(context.Background())
	if err != nil || len(got) != 1 || *got[0].Profile.Chat.ContextTokens != 262144 {
		t.Errorf("got %s, %v", mustJSON(t, got), err)
	}
}

func TestDiscoveryErrors(t *testing.T) {
	for _, method := range []string{catalog.DiscoveryNone, "magic"} {
		if _, err := adapters.New().Discoverer(method, ai.Endpoint{}); err == nil {
			t.Errorf("%s: want an error", method)
		}
	}
	srv := replay(t, recorded{Status: 401, Body: json.RawMessage(`{"error":{"message":"Invalid API key","type":"invalid_request_error","code":"invalid_api_key"}}`)})
	d, _ := adapters.New().Discoverer(catalog.DiscoveryOpenAI, endpoint(t, "openai", srv.URL))
	_, err := d.Names(context.Background())
	var pe *ai.ProviderError
	if !errors.As(err, &pe) || pe.Status != 401 || pe.Type != "invalid_api_key" {
		t.Errorf("err = %v", err)
	}
}

func TestOpenRouterDiscoveryEdges(t *testing.T) {
	srv := replay(t, recorded{Status: 200, Body: json.RawMessage(`{"data":[
		{"id":"a/varies","architecture":{"input_modalities":["text","audio"],"output_modalities":["text"]},
		 "pricing":{"prompt":"-1","completion":"0.000001"},"supported_parameters":["response_format"]},
		{"id":"b/old","context_length":8192,"architecture":{"modality":"text+image->text"},"pricing":{}},
		{"id":"c/bare","architecture":{"output_modalities":["text"]}}]}`)})
	d, _ := adapters.New().Discoverer(catalog.DiscoveryOpenRouter, endpoint(t, "openrouter", srv.URL))
	got, err := d.Models(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	assertJSONEqual(t, mustJSON(t, got), `[
		{"Name":"a/varies","Roles":["chat"],"Profile":{"chat":{"audio":true,"structured_output":"json_object"},"price":{"output_per_mtok":1}}},
		{"Name":"b/old","Roles":["chat","vision"],"Profile":{"chat":{"context_tokens":8192,"images":true}}},
		{"Name":"c/bare","Roles":["chat"],"Profile":{}}]`)
}

func TestAnthropicListingStopsAfterTwentyPages(t *testing.T) {
	var pages []recorded
	for i := 0; i < 25; i++ {
		id := fmt.Sprintf("m%d", i)
		pages = append(pages, recorded{Status: 200, Body: json.RawMessage(`{"data":[{"id":"` + id + `"}],"has_more":true,"last_id":"` + id + `"}`)})
	}
	srv := replay(t, pages...)
	d, _ := adapters.New().Discoverer(catalog.DiscoveryAnthropic, endpoint(t, "anthropic", srv.URL))
	names, err := d.Names(context.Background())
	if err != nil || len(names) != 20 || len(srv.Requests()) != 20 {
		t.Errorf("%d names, %d requests, %v", len(names), len(srv.Requests()), err)
	}
}

func TestLMStudioWithoutTheNativeListingKeepsTheNames(t *testing.T) {
	srv := replay(t, loadRecorded(t, "lmstudio", "models"), recorded{Status: 404, Text: "Unexpected endpoint"})
	d, _ := adapters.New().Discoverer(catalog.DiscoveryLMStudio, endpoint(t, "lmstudio", srv.URL+"/v1"))
	got, err := d.Models(context.Background())
	if err != nil || len(got) != 2 || got[0].Roles != nil || got[1].Name != "text-embedding-qwen3-embedding-8b" {
		t.Errorf("got %s, %v", mustJSON(t, got), err)
	}
}
