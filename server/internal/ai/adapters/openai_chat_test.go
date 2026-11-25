// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package adapters_test

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/syvoray/sfm/server/internal/ai"
	"github.com/syvoray/sfm/server/internal/ai/adapters"
	"github.com/syvoray/sfm/server/internal/ai/catalog"
)

func TestRecordedChat(t *testing.T) {
	for _, preset := range openAICompatible {
		t.Run(preset, func(t *testing.T) {
			srv := replay(t, loadRecorded(t, preset, "chat"))
			res, err := adapters.NewOpenAI(endpoint(t, preset, srv.URL)).Chat(context.Background(), personCall())
			if err != nil {
				t.Fatal(err)
			}
			if res.Text != wantPerson || res.FinishReason != ai.FinishStop || res.Usage.InputTokens != 52 || res.Usage.OutputTokens != 11 {
				t.Errorf("result = %+v", res)
			}
			req := srv.Requests()[0]
			if req.Method != "POST" || req.Path != "/chat/completions" || req.Header.Get("Authorization") != "Bearer test-key" {
				t.Errorf("request = %s %s auth %q", req.Method, req.Path, req.Header.Get("Authorization"))
			}
			var body map[string]any
			_ = json.Unmarshal(req.Body, &body)
			if rf, _ := body["response_format"].(map[string]any); rf["type"] != "json_schema" {
				t.Errorf("response_format = %v", body["response_format"])
			}
			switch preset {
			case "openrouter":
				if p, _ := body["provider"].(map[string]any); p["data_collection"] != "deny" {
					t.Errorf("openrouter must ask for data_collection deny: %s", req.Body)
				}
				if res.Cost == nil || *res.Cost != 0.000123 {
					t.Errorf("cost = %v", res.Cost)
				}
			case "openai":
				if body["store"] != false {
					t.Errorf("openai must send store false: %s", req.Body)
				}
			}
		})
	}
}

func TestRecordedUglyCases(t *testing.T) {
	schema, err := ai.CompileSchema(json.RawMessage(personSchema))
	if err != nil {
		t.Fatal(err)
	}
	for _, preset := range openAICompatible {
		t.Run(preset, func(t *testing.T) {
			ctx := context.Background()

			bad := replay(t, loadRecorded(t, preset, "invalid_json"))
			ep := endpoint(t, preset, bad.URL)
			if _, _, err := ai.StructuredChat(ctx, adapters.NewOpenAI(ep), personCall(), schema, catalog.TierJSONSchema); !errors.Is(err, ai.ErrInvalidOutput) {
				t.Errorf("invalid JSON three times: err = %v", err)
			}
			if n := len(bad.Requests()); n != 3 {
				t.Errorf("invalid JSON: %d requests, want 3", n)
			}

			fixed := replay(t, loadRecorded(t, preset, "invalid_json"), loadRecorded(t, preset, "chat"))
			got, _, err := ai.StructuredChat(ctx, adapters.NewOpenAI(endpoint(t, preset, fixed.URL)), personCall(), schema, catalog.TierJSONSchema)
			if err != nil || string(got) != wantPerson {
				t.Errorf("repaired: %s, %v", got, err)
			}

			cut := replay(t, loadRecorded(t, preset, "truncated"))
			res, err := adapters.NewOpenAI(endpoint(t, preset, cut.URL)).Chat(ctx, personCall())
			if err != nil || res.FinishReason != ai.FinishLength {
				t.Errorf("truncated: %+v, %v", res, err)
			}

			mixed := replay(t, loadRecorded(t, preset, "reasoning_mixed"))
			res, err = adapters.NewOpenAI(endpoint(t, preset, mixed.URL)).Chat(ctx, personCall())
			if err != nil || ai.StripReasoning(res.Text) != wantPerson {
				t.Errorf("reasoning mixed: %q, %v", res.Text, err)
			}
			if strings.Contains(res.Text, "<think>") == (res.Reasoning == "The user wants a person.") {
				t.Errorf("reasoning must be either inline or in its own field: text %q, reasoning %q", res.Text, res.Reasoning)
			}

			limited := replay(t, loadRecorded(t, preset, "rate_limited"))
			_, err = adapters.NewOpenAI(endpoint(t, preset, limited.URL)).Chat(ctx, personCall())
			var pe *ai.ProviderError
			if !errors.As(err, &pe) || pe.Status != 429 || pe.RetryAfter != 2*time.Second || !pe.Retryable() || pe.Message == "" {
				t.Errorf("429: %v", err)
			}
		})
	}
}

func TestRecordedStream(t *testing.T) {
	for _, preset := range openAICompatible {
		t.Run(preset, func(t *testing.T) {
			srv := replay(t, loadRecorded(t, preset, "chat_stream"))
			var deltas []string
			res, err := adapters.NewOpenAI(endpoint(t, preset, srv.URL)).ChatStream(context.Background(), personCall(),
				func(d string) { deltas = append(deltas, d) })
			if err != nil {
				t.Fatal(err)
			}
			joined := strings.Join(deltas, "")
			if joined != res.Text || ai.StripReasoning(joined) != wantPerson || len(deltas) < 3 {
				t.Errorf("deltas %q, text %q", deltas, res.Text)
			}
			if res.Usage.InputTokens != 52 || res.Usage.OutputTokens != 11 || res.FinishReason != ai.FinishStop {
				t.Errorf("result = %+v", res)
			}
			var body map[string]any
			_ = json.Unmarshal(srv.Requests()[0].Body, &body)
			if body["stream"] != true {
				t.Errorf("stream flag missing: %s", srv.Requests()[0].Body)
			}
		})
	}
}

func TestRecordedProviderSpecifics(t *testing.T) {
	ctx := context.Background()
	refused := replay(t, loadRecorded(t, "openai", "refused"))
	res, err := adapters.NewOpenAI(endpoint(t, "openai", refused.URL)).Chat(ctx, personCall())
	if err != nil || res.FinishReason != ai.FinishRefusal || res.Refusal != "I can't help with that." {
		t.Errorf("refusal: %+v, %v", res, err)
	}
	loading := replay(t, loadRecorded(t, "llamacpp", "loading"))
	_, err = adapters.NewOpenAI(endpoint(t, "llamacpp", loading.URL)).Chat(ctx, personCall())
	var pe *ai.ProviderError
	if !errors.As(err, &pe) || pe.Status != 503 || pe.Message != "Loading model" || !pe.Retryable() {
		t.Errorf("loading: %v", err)
	}
}

func TestOpenAIRequestShape(t *testing.T) {
	srv := replay(t, loadRecorded(t, "vllm", "chat"))
	ep := endpoint(t, "vllm", srv.URL)
	ep.Settings.Chat.SchemaStrip = []string{"minimum"}
	temp := 0.2
	_, err := adapters.NewOpenAI(ep).Chat(context.Background(), ai.ChatCall{
		Model: "qwen", System: "Describe.", MaxTokens: 256, Temperature: &temp,
		Extra:  map[string]any{"chat_template_kwargs": map[string]any{"enable_thinking": false}},
		Output: catalog.TierJSONSchema, Schema: json.RawMessage(personSchema),
		Messages: []ai.Message{
			{Role: "user", Parts: []ai.Part{{Text: "Who is this?"}, {ImageJPEG: []byte{0xff, 0xd8, 0xff}}, {AudioWAV: []byte("RIFF")}}},
			{Role: "assistant", Parts: []ai.Part{{Text: "Ana"}}},
			{Role: "user", Parts: []ai.Part{{Text: "Again."}, {Text: "Shorter."}}},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	assertJSONEqual(t, srv.Requests()[0].Body, `{
		"model": "qwen", "max_tokens": 256, "temperature": 0.2,
		"chat_template_kwargs": {"enable_thinking": false},
		"response_format": {"type": "json_schema", "json_schema": {"name": "response", "strict": false,
			"schema": {"type":"object","additionalProperties":false,"required":["name","age"],
				"properties":{"name":{"type":"string","minLength":1},"age":{"type":"integer"}}}}},
		"messages": [
			{"role": "system", "content": "Describe."},
			{"role": "user", "content": [
				{"type": "text", "text": "Who is this?"},
				{"type": "image_url", "image_url": {"url": "data:image/jpeg;base64,/9j/"}},
				{"type": "input_audio", "input_audio": {"data": "UklGRg==", "format": "wav"}}]},
			{"role": "assistant", "content": "Ana"},
			{"role": "user", "content": "Again.\n\nShorter."}
		]
	}`)
}

func TestOpenAIPresetFieldNames(t *testing.T) {
	srv := replay(t, loadRecorded(t, "openai", "chat"))
	call := personCall()
	call.MaxTokens = 100
	call.Output, call.Schema = catalog.TierJSONObject, nil
	if _, err := adapters.NewOpenAI(endpoint(t, "openai", srv.URL)).Chat(context.Background(), call); err != nil {
		t.Fatal(err)
	}
	var body map[string]any
	_ = json.Unmarshal(srv.Requests()[0].Body, &body)
	if body["max_completion_tokens"] != 100.0 || body["max_tokens"] != nil || body["temperature"] != nil {
		t.Errorf("body = %s", srv.Requests()[0].Body)
	}
	if rf, _ := body["response_format"].(map[string]any); rf["type"] != "json_object" {
		t.Errorf("response_format = %v", body["response_format"])
	}
}

func TestOpenAIStreamErrorEventIsAProviderError(t *testing.T) {
	srv := replay(t, recorded{Status: 200, Header: map[string]string{"Content-Type": "text/event-stream"},
		Text: "data: {\"choices\":[{\"index\":0,\"delta\":{\"content\":\"{\\\"na\"}}]}\n\ndata: {\"error\":{\"message\":\"Provider returned error\",\"code\":502}}\n\n"})
	var deltas []string
	_, err := adapters.NewOpenAI(endpoint(t, "openrouter", srv.URL)).ChatStream(context.Background(), personCall(),
		func(d string) { deltas = append(deltas, d) })
	var pe *ai.ProviderError
	if !errors.As(err, &pe) || pe.Status != 502 || pe.Message != "Provider returned error" {
		t.Errorf("err = %v", err)
	}
	if len(deltas) != 1 {
		t.Errorf("deltas = %q", deltas)
	}
}

func TestOpenAIAnswerWithoutChoicesIsAProviderError(t *testing.T) {
	srv := replay(t, recorded{Status: 200, Header: map[string]string{"Content-Type": "application/json"},
		Body: json.RawMessage(`{"error":{"message":"No endpoints found that support image input","code":404}}`)})
	_, err := adapters.NewOpenAI(endpoint(t, "openrouter", srv.URL)).Chat(context.Background(), personCall())
	var pe *ai.ProviderError
	if !errors.As(err, &pe) || pe.Status != 502 || pe.Message != "No endpoints found that support image input" {
		t.Errorf("err = %v", err)
	}
}

// The preset forbids temperature (openai: Settings.Chat.Temperature false) and a connection option
// gives the token limit when the call sets none.
func TestOpenAISettingsShapeTheBody(t *testing.T) {
	srv := replay(t, loadRecorded(t, "openai", "chat"))
	ep := endpoint(t, "openai", srv.URL)
	ep.Settings.Chat.MaxTokens = 2048
	temp := 0.7
	call := personCall()
	call.Temperature = &temp
	if _, err := adapters.NewOpenAI(ep).Chat(context.Background(), call); err != nil {
		t.Fatal(err)
	}
	var body map[string]any
	_ = json.Unmarshal(srv.Requests()[0].Body, &body)
	if body["temperature"] != nil || body["max_completion_tokens"] != 2048.0 {
		t.Errorf("body = %s", srv.Requests()[0].Body)
	}
}

func TestOpenAIReadsContentGivenAsParts(t *testing.T) {
	srv := replay(t, recorded{Status: 200, Header: map[string]string{"Content-Type": "application/json"},
		Body: json.RawMessage(`{"model":"m","choices":[{"finish_reason":"stop","message":{"role":"assistant",
			"content":[{"type":"text","text":"{\"name\":"},{"type":"text","text":"\"Ana\",\"age\":30}"}]}}]}`)})
	res, err := adapters.NewOpenAI(endpoint(t, "vllm", srv.URL)).Chat(context.Background(), personCall())
	if err != nil || res.Text != wantPerson {
		t.Errorf("text = %q, %v", res.Text, err)
	}
}
