// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package adapters_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/syvoray/sfm/server/internal/ai"
	"github.com/syvoray/sfm/server/internal/ai/adapters"
)

// The final review's fixes of the adapters.

// sse serves body as an event stream (or as contentType) for every request, keeping the last body.
func sse(t *testing.T, contentType, body string) (*httptest.Server, *[]byte) {
	t.Helper()
	var mu sync.Mutex
	var last []byte
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		mu.Lock()
		last = b
		mu.Unlock()
		w.Header().Set("Content-Type", contentType)
		_, _ = io.WriteString(w, body)
	}))
	t.Cleanup(srv.Close)
	return srv, &last
}

func streamOpenAI(t *testing.T, contentType, body string) (ai.ChatResult, error) {
	t.Helper()
	srv, _ := sse(t, contentType, body)
	chat, err := adapters.New().Chat("openai", endpoint(t, "openai-compatible", srv.URL))
	if err != nil {
		t.Fatal(err)
	}
	return chat.ChatStream(context.Background(), ai.ChatCall{Model: "m", Messages: []ai.Message{{Role: "user", Parts: []ai.Part{{Text: "hi"}}}}}, func(string) {})
}

func wantBadGateway(t *testing.T, err error) {
	t.Helper()
	var pe *ai.ProviderError
	if !errors.As(err, &pe) || pe.Status != http.StatusBadGateway {
		t.Errorf("err = %v, want a 502 ProviderError", err)
	}
}

// A 200 that is not an event stream, or a stream that ends before the answer did, is not an answer.
func TestStreamThatIsNotAnAnswerIsAnError(t *testing.T) {
	t.Run("json completion", func(t *testing.T) {
		_, err := streamOpenAI(t, "application/json", `{"choices":[{"message":{"role":"assistant","content":"hello"},"finish_reason":"stop"}]}`)
		wantBadGateway(t, err)
	})
	t.Run("json error with 200", func(t *testing.T) {
		_, err := streamOpenAI(t, "application/json", `{"error":{"message":"model not loaded"}}`)
		wantBadGateway(t, err)
		if err == nil || !strings.Contains(err.Error(), "model not loaded") {
			t.Errorf("the error must carry what the server said: %v", err)
		}
	})
	t.Run("no events", func(t *testing.T) {
		_, err := streamOpenAI(t, "text/event-stream", ": keep-alive\n\n")
		wantBadGateway(t, err)
	})
	t.Run("ends early", func(t *testing.T) {
		_, err := streamOpenAI(t, "text/event-stream", "data: {\"choices\":[{\"delta\":{\"content\":\"hel\"}}]}\n\n")
		wantBadGateway(t, err)
	})
	t.Run("finish reason without DONE", func(t *testing.T) {
		res, err := streamOpenAI(t, "text/event-stream",
			"data: {\"choices\":[{\"delta\":{\"content\":\"hello\"}}]}\n\ndata: {\"choices\":[{\"delta\":{},\"finish_reason\":\"stop\"}]}\n\n")
		if err != nil || res.Text != "hello" {
			t.Errorf("res = %+v, %v", res, err)
		}
	})
	t.Run("anthropic without message_stop", func(t *testing.T) {
		srv, _ := sse(t, "text/event-stream", "event: message_start\ndata: {\"type\":\"message_start\",\"message\":{\"model\":\"c\",\"usage\":{\"input_tokens\":3}}}\n\n"+
			"event: content_block_delta\ndata: {\"type\":\"content_block_delta\",\"delta\":{\"type\":\"text_delta\",\"text\":\"hel\"}}\n\n")
		chat, err := adapters.New().Chat("anthropic", endpoint(t, "anthropic", srv.URL))
		if err != nil {
			t.Fatal(err)
		}
		_, err = chat.ChatStream(context.Background(), ai.ChatCall{Model: "c", Messages: []ai.Message{{Role: "user", Parts: []ai.Part{{Text: "hi"}}}}}, func(string) {})
		wantBadGateway(t, err)
	})
}

// One event line, or a whole stream, past its limit ends the call instead of growing without end.
func TestStreamLinesAreBounded(t *testing.T) {
	_, err := streamOpenAI(t, "text/event-stream", "data: {\"choices\":[{\"delta\":{\"content\":\""+strings.Repeat("x", 2<<20)+"\"}}]}\n\n"+
		"data: {\"choices\":[{\"delta\":{},\"finish_reason\":\"stop\"}]}\n\n")
	wantBadGateway(t, err)
}

// Empty text parts are not sent to the Messages API (it refuses them), and parts keep their order.
func TestAnthropicBlocksSkipEmptyTextAndKeepTheOrder(t *testing.T) {
	srv, last := sse(t, "application/json", `{"model":"c","content":[{"type":"text","text":"ok"}],"stop_reason":"end_turn","usage":{"input_tokens":1,"output_tokens":1}}`)
	chat, err := adapters.New().Chat("anthropic", endpoint(t, "anthropic", srv.URL))
	if err != nil {
		t.Fatal(err)
	}
	call := ai.ChatCall{Model: "c", Messages: []ai.Message{
		{Role: "user", Parts: []ai.Part{{Text: "t=0s"}, {ImageJPEG: []byte{0xff, 0xd8}}, {Text: "t=5s"}, {ImageJPEG: []byte{0xff, 0xd9}}}},
		{Role: "assistant", Parts: []ai.Part{{Text: ""}, {Text: "{}"}}},
	}}
	if _, err := chat.Chat(context.Background(), call); err != nil {
		t.Fatal(err)
	}
	var body struct {
		Messages []struct {
			Content []map[string]any `json:"content"`
		} `json:"messages"`
	}
	if err := json.Unmarshal(*last, &body); err != nil {
		t.Fatal(err)
	}
	var kinds []string
	for _, b := range body.Messages[0].Content {
		kinds = append(kinds, b["type"].(string))
	}
	if strings.Join(kinds, " ") != "text image text image" || body.Messages[0].Content[0]["text"] != "t=0s" {
		t.Errorf("first message = %v", body.Messages[0].Content)
	}
	if len(body.Messages[1].Content) != 1 || body.Messages[1].Content[0]["text"] != "{}" {
		t.Errorf("second message = %v", body.Messages[1].Content)
	}
}

// failingChat answers its first n chat calls with three scores and fails the next one.
type failingChat struct {
	n, calls int
}

func (f *failingChat) Chat(context.Context, ai.ChatCall) (ai.ChatResult, error) {
	f.calls++
	if f.calls > f.n {
		return ai.ChatResult{}, &ai.ProviderError{Status: 503, Message: "down"}
	}
	scores := make([]int, 30)
	b, _ := json.Marshal(map[string]any{"scores": scores})
	return ai.ChatResult{Text: string(b), Usage: ai.Usage{InputTokens: 100, OutputTokens: 10}}, nil
}

func (f *failingChat) ChatStream(ctx context.Context, call ai.ChatCall, _ func(string)) (ai.ChatResult, error) {
	return f.Chat(ctx, call)
}

// What answered batches used comes back with the error of a later batch, so it is metered.
func TestRerankLLMKeepsTheUsageOfAnsweredBatches(t *testing.T) {
	r := adapters.NewRerankLLM(ai.ChatRef{Chat: &failingChat{n: 1}, Tier: "json_schema"})
	docs := make([]string, 40)
	for i := range docs {
		docs[i] = "doc"
	}
	res, err := r.Rerank(context.Background(), ai.RerankCall{Model: "m", Query: "q", Documents: docs})
	if err == nil || res.Scores != nil || res.Usage.InputTokens != 100 || res.Usage.OutputTokens != 10 {
		t.Errorf("res = %+v, %v", res, err)
	}
}

// OpenRouter's transcription route takes the same provider routing as chat: data_collection deny.
func TestOpenRouterTranscriptionCarriesThePrivacySetting(t *testing.T) {
	srv, last := sse(t, "application/json", `{"text":"hello"}`)
	asr, err := adapters.New().ASR("openai", endpoint(t, "openrouter", srv.URL), ai.ChatRef{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := asr.Transcribe(context.Background(), ai.ASRCall{Model: "openai/whisper-large-v3", WAV: []byte("RIFF")}); err != nil {
		t.Fatal(err)
	}
	var body struct {
		Provider struct {
			DataCollection string `json:"data_collection"`
		} `json:"provider"`
	}
	if err := json.Unmarshal(*last, &body); err != nil || body.Provider.DataCollection != "deny" {
		t.Errorf("body = %s, %v", *last, err)
	}
}

// A listing that is a bare JSON array (Together's GET /v1/models) lists the same models.
func TestBareArrayModelListing(t *testing.T) {
	srv, _ := sse(t, "application/json", `[{"id":"a","object":"model"},{"id":"b","object":"model"}]`)
	d, err := adapters.NewDiscoverer("openai", endpoint(t, "together", srv.URL))
	if err != nil {
		t.Fatal(err)
	}
	if names, err := d.Names(context.Background()); err != nil || strings.Join(names, " ") != "a b" {
		t.Errorf("names = %v, %v", names, err)
	}
}

// Voyage takes encoding_format null (or base64), not "float".
func TestVoyageEmbeddingsSendNoFloatFormat(t *testing.T) {
	srv, last := sse(t, "application/json", `{"data":[{"index":0,"embedding":[0.1,0.2]}],"usage":{"total_tokens":2}}`)
	emb, err := adapters.New().Embed("openai", endpoint(t, "voyage", srv.URL))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := emb.Embed(context.Background(), ai.EmbedCall{Model: "voyage-3.5", Inputs: []string{"x"}}); err != nil {
		t.Fatal(err)
	}
	var body map[string]any
	if err := json.Unmarshal(*last, &body); err != nil || body["encoding_format"] == "float" {
		t.Errorf("body = %s, %v", *last, err)
	}
}

// discovered lists the models of a server that answers paths with fixed bodies.
func discovered(t *testing.T, method, preset string, bodies map[string]string) map[string]ai.DiscoveredModel {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, ok := bodies[r.URL.Path]
		if !ok {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, b)
	}))
	t.Cleanup(srv.Close)
	base := srv.URL
	if preset == "llamacpp" {
		base += "/v1"
	}
	d, err := adapters.NewDiscoverer(method, endpoint(t, preset, base))
	if err != nil {
		t.Fatal(err)
	}
	list, err := d.Models(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]ai.DiscoveredModel{}
	for _, m := range list {
		out[m.Name] = m
	}
	return out
}

// llama.cpp's window is the embedding model's input window too.
func TestLlamaCppDiscoverySetsTheEmbedInputWindow(t *testing.T) {
	got := discovered(t, "llamacpp", "llamacpp", map[string]string{
		"/v1/models": `{"object":"list","data":[{"id":"qwen3-embedding","meta":{"n_ctx_train":32768}}]}`,
		"/props":     `{"default_generation_settings":{"n_ctx":8192}}`,
	})
	e := got["qwen3-embedding"].Profile.Embed
	if e == nil || e.MaxInputTokens == nil || *e.MaxInputTokens != 8192 {
		t.Errorf("embed = %+v", e)
	}
}

// A model without effort, or without one of its levels, gets an empty fragment for those levels, so the
// preset's output_config.effort is not sent; off disables thinking where the model allows it.
func TestAnthropicDiscoveryReadsTheEffortCapability(t *testing.T) {
	got := discovered(t, "anthropic", "anthropic", map[string]string{"/v1/models": `{"data":[
		{"id":"no-effort","capabilities":{"effort":{"supported":false},"thinking":{"supported":true,"types":{"disabled":{"supported":true}}}}},
		{"id":"no-low","capabilities":{"effort":{"supported":true,"low":{"supported":false},"medium":{"supported":true},"high":{"supported":true}},"thinking":{"supported":true,"types":{"disabled":{"supported":false}}}}}
	],"has_more":false}`})
	none := got["no-effort"].Profile.Chat
	if none == nil || len(none.Reasoning["low"]) != 0 || len(none.Reasoning["high"]) != 0 || none.Reasoning["high"] == nil ||
		none.Reasoning["off"]["thinking"] == nil {
		t.Errorf("no-effort reasoning = %v", none)
	}
	noLow := got["no-low"].Profile.Chat
	if noLow == nil || noLow.Reasoning["low"] == nil || len(noLow.Reasoning["low"]) != 0 || noLow.Reasoning["medium"] != nil {
		t.Errorf("no-low reasoning = %v", noLow)
	}
}
