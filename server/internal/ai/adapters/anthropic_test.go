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

func TestRecordedAnthropicChat(t *testing.T) {
	srv := replay(t, loadRecorded(t, "anthropic", "chat"))
	call := personCall()
	call.Extra = map[string]any{"output_config": map[string]any{"effort": "low"}}
	res, err := adapters.NewAnthropic(endpoint(t, "anthropic", srv.URL)).Chat(context.Background(), call)
	if err != nil {
		t.Fatal(err)
	}
	if res.Text != wantPerson || res.FinishReason != ai.FinishStop || res.Usage.InputTokens != 52 || res.Usage.OutputTokens != 11 || res.Model != "claude-sonnet-5" {
		t.Errorf("result = %+v", res)
	}
	req := srv.Requests()[0]
	if req.Path != "/v1/messages" || req.Header.Get("Authorization") != "Bearer test-key" || req.Header.Get("anthropic-version") != "2026-10-21" {
		t.Errorf("request = %s, headers %v", req.Path, req.Header)
	}
	assertJSONEqual(t, req.Body, `{
		"model": "m", "max_tokens": 4096, "system": "Extract the person.",
		"messages": [{"role": "user", "content": [{"type": "text", "text": "Ana, 30"}]}],
		"output_config": {"effort": "low", "format": {"type": "json_schema", "schema":
			{"type":"object","additionalProperties":false,"required":["name","age"],
			 "properties":{"name":{"type":"string"},"age":{"type":"integer"}}}}}
	}`)
}

func TestRecordedAnthropicUglyCases(t *testing.T) {
	ctx := context.Background()
	schema, _ := ai.CompileSchema(json.RawMessage(personSchema))
	run := func(name string) (ai.ChatResult, error) {
		srv := replay(t, loadRecorded(t, "anthropic", name))
		return adapters.NewAnthropic(endpoint(t, "anthropic", srv.URL)).Chat(ctx, personCall())
	}

	bad := replay(t, loadRecorded(t, "anthropic", "invalid_json"))
	if _, _, err := ai.StructuredChat(ctx, adapters.NewAnthropic(endpoint(t, "anthropic", bad.URL)), personCall(), schema, catalog.TierJSONSchema); !errors.Is(err, ai.ErrInvalidOutput) || len(bad.Requests()) != 3 {
		t.Errorf("invalid JSON: %v after %d requests", err, len(bad.Requests()))
	}
	if res, err := run("truncated"); err != nil || res.FinishReason != ai.FinishLength {
		t.Errorf("truncated: %+v, %v", res, err)
	}
	if res, err := run("reasoning_mixed"); err != nil || res.Text != wantPerson || res.Reasoning != "The user wants a person." {
		t.Errorf("reasoning mixed: %+v, %v", res, err)
	}
	if res, err := run("refused"); err != nil || res.FinishReason != ai.FinishRefusal || res.Refusal != "I can't help with that." {
		t.Errorf("refused: %+v, %v", res, err)
	}
	var pe *ai.ProviderError
	if _, err := run("rate_limited"); !errors.As(err, &pe) || pe.Status != 429 || pe.Type != "rate_limit_error" || pe.RetryAfter != 2*time.Second {
		t.Errorf("429: %v", err)
	}
	if _, err := run("overloaded"); !errors.As(err, &pe) || pe.Status != 529 || pe.Type != "overloaded_error" || !pe.Retryable() {
		t.Errorf("529: %v", err)
	}
}

func TestRecordedAnthropicStream(t *testing.T) {
	srv := replay(t, loadRecorded(t, "anthropic", "chat_stream"))
	var deltas []string
	res, err := adapters.NewAnthropic(endpoint(t, "anthropic", srv.URL)).ChatStream(context.Background(), personCall(),
		func(d string) { deltas = append(deltas, d) })
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(deltas, "") != wantPerson || res.Text != wantPerson || res.Reasoning != "The user wants a person." ||
		res.Usage.InputTokens != 52 || res.Usage.OutputTokens != 11 || res.FinishReason != ai.FinishStop {
		t.Errorf("deltas %q, result %+v", deltas, res)
	}

	broken := replay(t, loadRecorded(t, "anthropic", "stream_error"))
	_, err = adapters.NewAnthropic(endpoint(t, "anthropic", broken.URL)).ChatStream(context.Background(), personCall(), func(string) {})
	var pe *ai.ProviderError
	if !errors.As(err, &pe) || pe.Status != 529 || !pe.Retryable() {
		t.Errorf("mid-stream error: %v", err)
	}
}

// The parts keep their order (the final review: an interleaved frame label stays next to its frame;
// the plan had the images first).
func TestAnthropicKeepsThePartOrderAndRefusesAudio(t *testing.T) {
	srv := replay(t, loadRecorded(t, "anthropic", "chat"))
	a := adapters.NewAnthropic(endpoint(t, "anthropic", srv.URL))
	_, err := a.Chat(context.Background(), ai.ChatCall{Model: "m", Messages: []ai.Message{
		{Role: "user", Parts: []ai.Part{{ImageJPEG: []byte{0xff, 0xd8, 0xff}}, {Text: "What number is this?"}}}}})
	if err != nil {
		t.Fatal(err)
	}
	assertJSONEqual(t, srv.Requests()[0].Body, `{"model":"m","max_tokens":4096,"messages":[{"role":"user","content":[
		{"type":"image","source":{"type":"base64","media_type":"image/jpeg","data":"/9j/"}},
		{"type":"text","text":"What number is this?"}]}]}`)

	_, err = a.Chat(context.Background(), ai.ChatCall{Model: "m", Messages: []ai.Message{
		{Role: "user", Parts: []ai.Part{{AudioWAV: []byte("RIFF")}}}}})
	if err == nil || !strings.Contains(err.Error(), "audio") || len(srv.Requests()) != 1 {
		t.Errorf("audio: %v, %d requests", err, len(srv.Requests()))
	}
}

func TestAnthropicSettingsShapeTheBody(t *testing.T) {
	srv := replay(t, loadRecorded(t, "anthropic", "chat"))
	ep := endpoint(t, "anthropic", srv.URL)
	ep.Settings.Chat.MaxTokens = 1000
	temp := 0.3
	call := personCall()
	call.Temperature = &temp
	call.Output, call.Schema = catalog.TierJSONObject, nil
	if _, err := adapters.NewAnthropic(ep).Chat(context.Background(), call); err != nil {
		t.Fatal(err)
	}
	var body map[string]any
	_ = json.Unmarshal(srv.Requests()[0].Body, &body)
	if body["temperature"] != nil || body["max_tokens"] != 1000.0 || body["output_config"] != nil {
		t.Errorf("body = %s", srv.Requests()[0].Body)
	}
}

func TestAnthropicStreamErrorStatuses(t *testing.T) {
	for errType, status := range map[string]int{"rate_limit_error": 429, "api_error": 500} {
		srv := replay(t, recorded{Status: 200, Header: map[string]string{"Content-Type": "text/event-stream"},
			Lines: []string{"event: error", `data: {"type":"error","error":{"type":"` + errType + `","message":"m"}}`, ""}})
		_, err := adapters.NewAnthropic(endpoint(t, "anthropic", srv.URL)).ChatStream(context.Background(), personCall(), func(string) {})
		var pe *ai.ProviderError
		if !errors.As(err, &pe) || pe.Status != status || pe.Type != errType {
			t.Errorf("%s: err = %v, want status %d", errType, err, status)
		}
	}
}
