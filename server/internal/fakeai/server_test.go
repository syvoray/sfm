// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package fakeai_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"math"
	"net"
	"net/http"
	"reflect"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/syvoray/sfm/server/internal/ai"
	"github.com/syvoray/sfm/server/internal/ai/adapters"
	"github.com/syvoray/sfm/server/internal/ai/catalog"
	"github.com/syvoray/sfm/server/internal/ai/netguard"
	"github.com/syvoray/sfm/server/internal/fakeai"
)

func endpointFor(s *fakeai.Server) ai.Endpoint {
	p, _ := catalog.Default().Preset("openai-compatible")
	return ai.Endpoint{BaseURL: s.URL(), Header: http.Header{}, Client: netguard.Policy{}.NewClient(netguard.ClientOptions{}), Settings: p.Settings}
}

func userText(texts ...string) []ai.Message {
	parts := make([]ai.Part, len(texts))
	for i, s := range texts {
		parts[i] = ai.Part{Text: s}
	}
	return []ai.Message{{Role: "user", Parts: parts}}
}

func cosine(a, b []float32) float64 {
	var d float64
	for i := range a {
		d += float64(a[i]) * float64(b[i])
	}
	return d
}

func TestChatEchoesTheLastUserText(t *testing.T) {
	s := fakeai.New()
	defer s.Close()
	msgs := append([]ai.Message{{Role: "user", Parts: []ai.Part{{Text: "first"}}}, {Role: "assistant", Parts: []ai.Part{{Text: "ok"}}}},
		userText("Hello", "world")...)
	res, err := adapters.NewOpenAI(endpointFor(s)).Chat(context.Background(), ai.ChatCall{Model: fakeai.ChatModel, System: "Be brief.", Messages: msgs})
	if err != nil {
		t.Fatal(err)
	}
	if res.Text != "Hello\n\nworld" || res.FinishReason != ai.FinishStop || res.Model != fakeai.ChatModel ||
		res.Usage.InputTokens <= 0 || res.Usage.OutputTokens != ai.EstimateTokens("Hello\n\nworld") {
		t.Errorf("result = %+v", res)
	}
}

func TestChatRunsScripts(t *testing.T) {
	s := fakeai.New()
	defer s.Close()
	s.Script("greet", "Hi there")
	chat := adapters.NewOpenAI(endpointFor(s))
	res, _ := chat.Chat(context.Background(), ai.ChatCall{Model: fakeai.ChatModel, Messages: userText("Please FAKE:greet now")})
	if res.Text != "Hi there" {
		t.Errorf("scripted = %q", res.Text)
	}
	res, _ = chat.Chat(context.Background(), ai.ChatCall{Model: fakeai.ChatModel, Messages: userText("FAKE:unknown")})
	if res.Text != "FAKE:unknown" {
		t.Errorf("an unknown script must fall back to the echo: %q", res.Text)
	}
}

func TestChatReturnsAMinimalValidInstance(t *testing.T) {
	s := fakeai.New()
	defer s.Close()
	schema, _ := ai.CompileSchema(json.RawMessage(`{"type":"object","additionalProperties":false,"required":["name","age"],"properties":{"name":{"type":"string","minLength":1},"age":{"type":"integer","minimum":0}}}`))
	got, _, err := ai.StructuredChat(context.Background(), adapters.NewOpenAI(endpointFor(s)),
		ai.ChatCall{Model: fakeai.ChatModel, Messages: userText("Ana, 30")}, schema, catalog.TierJSONSchema)
	if err != nil || string(got) != `{"age":0,"name":"x"}` {
		t.Errorf("got %s, %v", got, err)
	}
}

func TestChatHonoursMaxTokens(t *testing.T) {
	s := fakeai.New()
	defer s.Close()
	res, err := adapters.NewOpenAI(endpointFor(s)).Chat(context.Background(),
		ai.ChatCall{Model: fakeai.ChatModel, MaxTokens: 2, Messages: userText("ação ação ação ação")})
	if err != nil || res.FinishReason != ai.FinishLength || len(res.Text) > 6 || !utf8.ValidString(res.Text) {
		t.Errorf("result = %+v, %v", res, err)
	}
}

func TestChatStreams(t *testing.T) {
	s := fakeai.New()
	defer s.Close()
	var deltas []string
	res, err := adapters.NewOpenAI(endpointFor(s)).ChatStream(context.Background(),
		ai.ChatCall{Model: fakeai.ChatModel, Messages: userText("one two three")}, func(d string) { deltas = append(deltas, d) })
	if err != nil || len(deltas) != 3 || strings.Join(deltas, "") != "one two three" || res.Text != "one two three" ||
		res.Usage.OutputTokens != ai.EstimateTokens("one two three") || res.FinishReason != ai.FinishStop {
		t.Errorf("deltas %q, result %+v, %v", deltas, res, err)
	}
}

func TestEmbeddingsAreDeterministicAndSimilarTextsAreClose(t *testing.T) {
	s := fakeai.New()
	defer s.Close()
	inputs := []string{"The cat is sleeping on the sofa.", "A cat sleeps on the couch.", "Quarterly revenue grew twelve percent in Brazil."}
	e := adapters.NewOpenAI(endpointFor(s))
	a, err := e.Embed(context.Background(), ai.EmbedCall{Model: fakeai.EmbedModel, Inputs: inputs})
	if err != nil {
		t.Fatal(err)
	}
	b, _ := e.Embed(context.Background(), ai.EmbedCall{Model: fakeai.EmbedModel, Inputs: inputs})
	if !reflect.DeepEqual(a.Vectors, b.Vectors) || len(a.Vectors) != 3 || len(a.Vectors[0]) != fakeai.Dimension {
		t.Fatalf("vectors = %d x %d, deterministic %v", len(a.Vectors), len(a.Vectors[0]), reflect.DeepEqual(a.Vectors, b.Vectors))
	}
	if n := cosine(a.Vectors[0], a.Vectors[0]); math.Abs(n-1) > 1e-6 {
		t.Errorf("norm² = %v", n)
	}
	if near, far := cosine(a.Vectors[0], a.Vectors[1]), cosine(a.Vectors[0], a.Vectors[2]); math.Abs(near-0.5443) > 1e-3 || far != 0 {
		t.Errorf("near %.4f, far %.4f; want 0.5443 and 0", near, far)
	}
}

func TestRerankScoresTheFractionOfQueryTerms(t *testing.T) {
	s := fakeai.New()
	defer s.Close()
	p, _ := catalog.Default().Preset("rerank-http")
	ep := endpointFor(s)
	ep.Settings = p.Settings
	res, err := adapters.NewRerankHTTP(ep).Rerank(context.Background(), ai.RerankCall{Model: fakeai.RerankModel,
		Query: "capital of France", Documents: []string{"Bananas are rich in potassium.", "Paris is the capital of France.", "Capital letters."}})
	if err != nil || !slices.Equal(res.Scores, []float64{0, 1, 1.0 / 3}) || res.Usage.Documents != 3 {
		t.Errorf("result = %+v, %v", res, err)
	}
}

func TestTranscriptionUsesScriptsByHash(t *testing.T) {
	s := fakeai.New()
	defer s.Close()
	wav := []byte("RIFF$\x00\x00\x00WAVEfmt fake audio")
	sum := sha256.Sum256(wav)
	s.ScriptAudio(hex.EncodeToString(sum[:]), "hello there")
	asr := adapters.NewOpenAI(endpointFor(s))
	if res, err := asr.Transcribe(context.Background(), ai.ASRCall{Model: fakeai.ASRModel, WAV: wav}); err != nil || res.Text != "hello there" {
		t.Errorf("scripted: %+v, %v", res, err)
	}
	if res, _ := asr.Transcribe(context.Background(), ai.ASRCall{Model: fakeai.ASRModel, WAV: []byte("other")}); res.Text != fakeai.DefaultTranscript {
		t.Errorf("default: %q", res.Text)
	}
}

func TestDownFailsOnlyThatRole(t *testing.T) {
	s := fakeai.New()
	defer s.Close()
	e := adapters.NewOpenAI(endpointFor(s))
	s.Down(ai.RoleChat, true)
	_, err := e.Chat(context.Background(), ai.ChatCall{Model: fakeai.ChatModel, Messages: userText("hi")})
	var pe *ai.ProviderError
	if !errors.As(err, &pe) || pe.Status != 503 || !pe.Retryable() {
		t.Errorf("down chat: %v", err)
	}
	if _, err := e.Embed(context.Background(), ai.EmbedCall{Model: fakeai.EmbedModel, Inputs: []string{"x"}}); err != nil {
		t.Errorf("embed must still work: %v", err)
	}
	s.Down(ai.RoleChat, false)
	if _, err := e.Chat(context.Background(), ai.ChatCall{Model: fakeai.ChatModel, Messages: userText("hi")}); err != nil {
		t.Errorf("back up: %v", err)
	}
}

func TestModelsAndHealth(t *testing.T) {
	s := fakeai.New()
	defer s.Close()
	d, _ := adapters.New().Discoverer(catalog.DiscoveryOpenAI, endpointFor(s))
	names, err := d.Names(context.Background())
	want := []string{fakeai.ChatModel, fakeai.VisionModel, fakeai.ASRModel, fakeai.EmbedModel, fakeai.RerankModel}
	if err != nil || !slices.Equal(names, want) {
		t.Errorf("names %v, %v", names, err)
	}
	_, err = adapters.NewOpenAI(endpointFor(s)).Chat(context.Background(), ai.ChatCall{Model: "nope", Messages: userText("hi")})
	var pe *ai.ProviderError
	if !errors.As(err, &pe) || pe.Status != 404 {
		t.Errorf("unknown model: %v", err)
	}
	resp, err := http.Get(strings.TrimSuffix(s.URL(), "/v1") + "/healthz")
	if err != nil || resp.StatusCode != 200 {
		t.Fatalf("healthz: %v %v", resp, err)
	}
	_ = resp.Body.Close()
}

func TestListenGivesAUsableURL(t *testing.T) {
	s, err := fakeai.Listen(":0")
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	_, port, err := net.SplitHostPort(s.Addr())
	if err != nil || s.URL() != "http://127.0.0.1:"+port+"/v1" {
		t.Errorf("URL %q, Addr %q", s.URL(), s.Addr())
	}
	d, _ := adapters.New().Discoverer(catalog.DiscoveryOpenAI, endpointFor(s))
	if names, err := d.Names(context.Background()); err != nil || len(names) != 5 {
		t.Errorf("names %v, %v", names, err)
	}
}

func TestTranscriptionTakesAJSONBodyToo(t *testing.T) {
	s := fakeai.New()
	defer s.Close()
	ep := endpointFor(s)
	ep.Settings.ASR.Body = "json"
	res, err := adapters.NewOpenAI(ep).Transcribe(context.Background(), ai.ASRCall{Model: fakeai.ASRModel, WAV: []byte("x")})
	if err != nil || res.Text != fakeai.DefaultTranscript {
		t.Errorf("result = %+v, %v", res, err)
	}
}

func TestRerankHonoursTopN(t *testing.T) {
	s := fakeai.New()
	defer s.Close()
	resp, err := http.Post(s.URL()+"/rerank", "application/json", strings.NewReader(
		`{"model":"fake-rerank","query":"capital of France","documents":["a","Paris is the capital of France.","capital"],"top_n":1}`))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	var out struct {
		Results []struct {
			Index int     `json:"index"`
			Score float64 `json:"relevance_score"`
		} `json:"results"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil || len(out.Results) != 1 || out.Results[0].Index != 1 {
		t.Errorf("results = %+v, %v", out.Results, err)
	}
}

func TestBadRequestsAndUnsupportedSchemas(t *testing.T) {
	s := fakeai.New()
	defer s.Close()
	resp, err := http.Post(s.URL()+"/chat/completions", "application/json", strings.NewReader(`{"model":`))
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != 400 {
		t.Errorf("malformed body: status %d", resp.StatusCode)
	}
	res, err := adapters.NewOpenAI(endpointFor(s)).Chat(context.Background(), ai.ChatCall{Model: fakeai.ChatModel,
		Messages: userText("echo me"), Output: catalog.TierJSONSchema, Schema: json.RawMessage(`{"$ref":"#/$defs/x","$defs":{"x":{"type":"string"}}}`)})
	if err != nil || res.Text != "echo me" {
		t.Errorf("a schema the fake cannot fill falls back to the echo: %q, %v", res.Text, err)
	}
}

func TestProbeFixturesAreRecognised(t *testing.T) {
	s := fakeai.New()
	defer s.Close()
	e := adapters.NewOpenAI(endpointFor(s))
	res, err := e.Chat(context.Background(), ai.ChatCall{Model: fakeai.VisionModel, Messages: []ai.Message{{Role: "user",
		Parts: []ai.Part{{Text: "What number is written in this image?"}, {ImageJPEG: ai.ProbeImageJPEG()}}}}})
	if err != nil || res.Text != ai.ProbeImageNumber {
		t.Errorf("image: %q, %v", res.Text, err)
	}
	tr, err := e.Transcribe(context.Background(), ai.ASRCall{Model: fakeai.ASRModel, WAV: ai.ProbeSpeechWAV()})
	if err != nil || tr.Text != ai.ProbeSpeechText {
		t.Errorf("speech: %q, %v", tr.Text, err)
	}
}
