// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package adapters_test

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/syvoray/sfm/server/internal/ai"
	"github.com/syvoray/sfm/server/internal/ai/catalog"
	"github.com/syvoray/sfm/server/internal/ai/netguard"
)

type recorded struct {
	Status int               `json:"status"`
	Header map[string]string `json:"header"`
	Body   json.RawMessage   `json:"body"`
	Text   string            `json:"text"`  // a raw body
	Lines  []string          `json:"lines"` // a raw body written one line at a time, each ending in "\n"
}

func loadRecorded(t *testing.T, preset, name string) recorded {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", preset+".json"))
	if err != nil {
		t.Fatal(err)
	}
	var all map[string]recorded
	if err := json.Unmarshal(b, &all); err != nil {
		t.Fatalf("%s.json: %v", preset, err)
	}
	r, ok := all[name]
	if !ok {
		t.Fatalf("%s.json has no case %q", preset, name)
	}
	return r
}

type capturedRequest struct {
	Method, Path, Query string
	Header              http.Header
	Body                []byte
}

type replayServer struct {
	*httptest.Server
	mu   sync.Mutex
	reqs []capturedRequest
}

func (s *replayServer) Requests() []capturedRequest {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.reqs)
}

// replay answers the i-th request with responses[i] (the last one repeats) and records every request.
func replay(t *testing.T, responses ...recorded) *replayServer {
	t.Helper()
	s := &replayServer{}
	s.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		s.mu.Lock()
		i := min(len(s.reqs), len(responses)-1)
		s.reqs = append(s.reqs, capturedRequest{r.Method, r.URL.Path, r.URL.RawQuery, r.Header.Clone(), b})
		s.mu.Unlock()
		rec := responses[i]
		for k, v := range rec.Header {
			w.Header().Set(k, v)
		}
		w.WriteHeader(rec.Status)
		switch {
		case rec.Lines != nil:
			_, _ = io.WriteString(w, strings.Join(rec.Lines, "\n")+"\n")
		case rec.Text != "":
			_, _ = io.WriteString(w, rec.Text)
		default:
			_, _ = w.Write(rec.Body)
		}
	}))
	t.Cleanup(s.Close)
	return s
}

// endpoint is what a connection of preset with key "test-key" gets, pointed at url.
func endpoint(t *testing.T, preset, url string) ai.Endpoint {
	t.Helper()
	p, ok := catalog.Default().Preset(preset)
	if !ok {
		t.Fatalf("no preset %s", preset)
	}
	h := http.Header{}
	for k, v := range p.Headers {
		h.Set(k, v)
	}
	switch p.Auth { // as the Service does (Task 15): a key goes as Bearer for bearer and none
	case "bearer", "none":
		h.Set("Authorization", "Bearer test-key")
	case "header":
		h.Set(p.AuthHeader, "test-key")
	}
	return ai.Endpoint{BaseURL: url, Header: h, Client: netguard.Policy{}.NewClient(netguard.ClientOptions{}), Settings: p.Settings}
}

func assertJSONEqual(t *testing.T, got []byte, want string) {
	t.Helper()
	var g, w any
	if err := json.Unmarshal(got, &g); err != nil {
		t.Fatalf("got is not JSON: %v\n%s", err, got)
	}
	if err := json.Unmarshal([]byte(want), &w); err != nil {
		t.Fatalf("want is not JSON: %v", err)
	}
	if !reflect.DeepEqual(g, w) {
		t.Errorf("JSON differs:\ngot  %s\nwant %s", got, want)
	}
}

const personSchema = `{"type":"object","additionalProperties":false,"required":["name","age"],"properties":{"name":{"type":"string","minLength":1},"age":{"type":"integer","minimum":0}}}`

func personCall() ai.ChatCall {
	return ai.ChatCall{Model: "m", System: "Extract the person.",
		Messages: []ai.Message{{Role: "user", Parts: []ai.Part{{Text: "Ana, 30"}}}},
		Output:   catalog.TierJSONSchema, Schema: json.RawMessage(personSchema)}
}

var openAICompatible = []string{"openrouter", "openai", "vllm", "llamacpp", "ollama", "lmstudio"}

const wantPerson = `{"name":"Ana","age":30}`
