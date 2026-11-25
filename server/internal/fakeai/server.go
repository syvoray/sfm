// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

// Package fakeai is a deterministic AI provider that speaks the OpenAI-compatible API: one model per
// role, answers computed from the request, scripts for the tests of other packages, and roles that
// can be taken down. It backs the development stack (`sfm fakeai`) and the tests; it is never a
// default of anything a user runs.
package fakeai

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"hash/fnv"
	"io"
	"math"
	"net"
	"net/http"
	"net/http/httptest"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/syvoray/sfm/server/internal/ai"
)

// The models the server lists, one per role, in the order of ai.Roles.
const (
	ChatModel   = "fake-chat"
	VisionModel = "fake-vision"
	ASRModel    = "fake-asr"
	EmbedModel  = "fake-embed"
	RerankModel = "fake-rerank"
)

const (
	Dimension         = 64                // embedding size
	Cutoff            = 0.2               // what the capability test calibrates for RerankModel (Task 17)
	DefaultTranscript = "fake transcript" // for audio without a registered transcript
)

var models = []struct {
	name string
	role ai.Role
}{{ChatModel, ai.RoleChat}, {VisionModel, ai.RoleVision}, {ASRModel, ai.RoleASR}, {EmbedModel, ai.RoleEmbed}, {RerankModel, ai.RoleRerank}}

// maxBody is the largest request the fake reads.
const maxBody = 64 << 20

// scriptRef finds FAKE:<name> in a request text.
var scriptRef = regexp.MustCompile(`FAKE:([A-Za-z0-9_.-]+)`)

// Server is one running fake provider.
type Server struct {
	mu      sync.Mutex
	scripts map[string]string
	audio   map[string]string
	down    map[ai.Role]bool
	url     string
	addr    string
	close   func()
}

// probeImageSHA256 is the hash of the image the capability test of vision sends.
var probeImageSHA256 = sha256.Sum256(ai.ProbeImageJPEG())

func newServer() *Server {
	s := &Server{scripts: map[string]string{}, audio: map[string]string{}, down: map[ai.Role]bool{}}
	speech := sha256.Sum256(ai.ProbeSpeechWAV())
	s.audio[hex.EncodeToString(speech[:])] = ai.ProbeSpeechText // the capability test of asr passes
	return s
}

// New listens on 127.0.0.1, any free port.
func New() *Server {
	s := newServer()
	ts := httptest.NewServer(s.handler())
	s.url, s.addr, s.close = ts.URL+"/v1", ts.Listener.Addr().String(), ts.Close
	return s
}

// Listen serves on addr, for `sfm fakeai`.
func Listen(addr string) (*Server, error) {
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return nil, err
	}
	s := newServer()
	srv := &http.Server{Handler: s.handler(), ReadHeaderTimeout: 10 * time.Second}
	go func() { _ = srv.Serve(ln) }()
	host, port, _ := net.SplitHostPort(ln.Addr().String())
	if ip := net.ParseIP(host); ip == nil || ip.IsUnspecified() {
		host = "127.0.0.1"
	}
	s.url, s.addr, s.close = "http://"+net.JoinHostPort(host, port)+"/v1", ln.Addr().String(), func() { _ = srv.Close() }
	return s, nil
}

// URL is the base URL of the OpenAI-compatible API, ending in "/v1": a connection's base_url.
func (s *Server) URL() string { return s.url }

// Addr is the address the server listens on.
func (s *Server) Addr() string { return s.addr }

// Close stops the server.
func (s *Server) Close() { s.close() }

// Script registers the chat reply for a request that mentions FAKE:<name>.
func (s *Server) Script(name, reply string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.scripts[name] = reply
}

// ScriptAudio registers the transcript of the audio file with that SHA-256 (lowercase hex).
func (s *Server) ScriptAudio(wavSHA256, text string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.audio[wavSHA256] = text
}

// Down makes the role's model answer 503 while down.
func (s *Server) Down(role ai.Role, down bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.down[role] = down
}

func (s *Server) handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, "ok") })
	mux.HandleFunc("GET /v1/models", s.listModels)
	mux.HandleFunc("POST /v1/chat/completions", s.chat)
	mux.HandleFunc("POST /v1/embeddings", s.embeddings)
	mux.HandleFunc("POST /v1/rerank", s.rerank)
	mux.HandleFunc("POST /v1/audio/transcriptions", s.transcribe)
	return mux
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, status int, typ, message string) {
	writeJSON(w, status, map[string]any{"error": map[string]any{"message": message, "type": typ, "code": status}})
}

// model answers 404 for a model that is not one of the five and 503 for one whose role is down.
func (s *Server) model(w http.ResponseWriter, name string) bool {
	for _, m := range models {
		if m.name != name {
			continue
		}
		s.mu.Lock()
		down := s.down[m.role]
		s.mu.Unlock()
		if down {
			writeError(w, http.StatusServiceUnavailable, "unavailable_error", fmt.Sprintf("fakeai: %s is down", m.role))
			return false
		}
		return true
	}
	writeError(w, http.StatusNotFound, "not_found_error", fmt.Sprintf("model %q not found", name))
	return false
}

func decode(w http.ResponseWriter, r *http.Request, v any) bool {
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBody)).Decode(v); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request_error", "the request is not valid JSON: "+err.Error())
		return false
	}
	return true
}

func (s *Server) listModels(w http.ResponseWriter, _ *http.Request) {
	data := make([]map[string]any, 0, len(models))
	for _, m := range models {
		data = append(data, map[string]any{"id": m.name, "object": "model", "created": 0, "owned_by": "fakeai"})
	}
	writeJSON(w, http.StatusOK, map[string]any{"object": "list", "data": data})
}

func (s *Server) chat(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Model    string `json:"model"`
		Messages []struct {
			Role    string          `json:"role"`
			Content json.RawMessage `json:"content"`
		} `json:"messages"`
		MaxTokens           int  `json:"max_tokens"`
		MaxCompletionTokens int  `json:"max_completion_tokens"`
		Stream              bool `json:"stream"`
		ResponseFormat      *struct {
			Type       string `json:"type"`
			JSONSchema *struct {
				Schema json.RawMessage `json:"schema"`
			} `json:"json_schema"`
		} `json:"response_format"`
	}
	if !decode(w, r, &req) || !s.model(w, req.Model) {
		return
	}
	var all []string // every text of the request, in order
	lastUser, probeImage := "", false
	for _, m := range req.Messages {
		texts := contentTexts(m.Content)
		all = append(all, texts...)
		if m.Role == "user" {
			lastUser = strings.Join(texts, "\n\n")
		}
		probeImage = probeImage || hasProbeImage(m.Content)
	}
	reply, scripted := s.script(all)
	if !scripted && probeImage {
		reply, scripted = ai.ProbeImageNumber, true // the capability test of vision passes
	}
	if !scripted {
		reply = lastUser
		if rf := req.ResponseFormat; rf != nil && rf.Type == "json_schema" && rf.JSONSchema != nil {
			if inst, err := minimalInstance(rf.JSONSchema.Schema); err == nil {
				reply = string(inst)
			}
		}
	}
	limit := req.MaxTokens
	if limit <= 0 {
		limit = req.MaxCompletionTokens
	}
	finish := ai.FinishStop
	if limit > 0 && ai.EstimateTokens(reply) > limit {
		reply, finish = cutUTF8(reply, 3*limit), ai.FinishLength
	}
	usage := map[string]any{"prompt_tokens": ai.EstimateTokens(strings.Join(all, "\n")), "completion_tokens": ai.EstimateTokens(reply)}
	usage["total_tokens"] = usage["prompt_tokens"].(int) + usage["completion_tokens"].(int)
	if !req.Stream {
		writeJSON(w, http.StatusOK, map[string]any{
			"id": "fake-chat-1", "object": "chat.completion", "created": 0, "model": req.Model,
			"choices": []any{map[string]any{"index": 0, "finish_reason": finish,
				"message": map[string]any{"role": "assistant", "content": reply}}},
			"usage": usage,
		})
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.WriteHeader(http.StatusOK)
	flusher, _ := w.(http.Flusher)
	event := func(v any) {
		b, _ := json.Marshal(v)
		_, _ = fmt.Fprintf(w, "data: %s\n\n", b)
		if flusher != nil {
			flusher.Flush()
		}
	}
	chunk := func(delta map[string]any, finish any) map[string]any {
		return map[string]any{"id": "fake-chat-1", "object": "chat.completion.chunk", "model": req.Model,
			"choices": []any{map[string]any{"index": 0, "delta": delta, "finish_reason": finish}}}
	}
	for _, piece := range strings.SplitAfter(reply, " ") {
		if piece != "" {
			event(chunk(map[string]any{"content": piece}, nil))
		}
	}
	event(chunk(map[string]any{}, finish))
	event(map[string]any{"id": "fake-chat-1", "object": "chat.completion.chunk", "model": req.Model, "choices": []any{}, "usage": usage})
	_, _ = io.WriteString(w, "data: [DONE]\n\n")
}

// script is the reply registered under the first FAKE:<name> of the request, if any.
func (s *Server) script(texts []string) (string, bool) {
	for _, t := range texts {
		if m := scriptRef.FindStringSubmatch(t); m != nil {
			s.mu.Lock()
			reply, ok := s.scripts[m[1]]
			s.mu.Unlock()
			return reply, ok
		}
	}
	return "", false
}

// contentTexts reads the texts of a message content: a string, or the text parts of a list.
func contentTexts(raw json.RawMessage) []string {
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return []string{s}
	}
	var parts []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	}
	if json.Unmarshal(raw, &parts) != nil {
		return nil
	}
	var out []string
	for _, p := range parts {
		if p.Type == "text" {
			out = append(out, p.Text)
		}
	}
	return out
}

// hasProbeImage reports whether a message content carries the capability test's image.
func hasProbeImage(raw json.RawMessage) bool {
	var parts []struct {
		Type     string `json:"type"`
		ImageURL struct {
			URL string `json:"url"`
		} `json:"image_url"`
	}
	if json.Unmarshal(raw, &parts) != nil {
		return false
	}
	for _, p := range parts {
		_, data, ok := strings.Cut(p.ImageURL.URL, ";base64,")
		if p.Type != "image_url" || !ok {
			continue
		}
		if b, err := base64.StdEncoding.DecodeString(data); err == nil && sha256.Sum256(b) == probeImageSHA256 {
			return true
		}
	}
	return false
}

func (s *Server) embeddings(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Model string          `json:"model"`
		Input json.RawMessage `json:"input"`
	}
	if !decode(w, r, &req) || !s.model(w, req.Model) {
		return
	}
	var inputs []string
	if json.Unmarshal(req.Input, &inputs) != nil {
		var one string
		if json.Unmarshal(req.Input, &one) != nil {
			writeError(w, http.StatusBadRequest, "invalid_request_error", "input must be a string or a list of strings")
			return
		}
		inputs = []string{one}
	}
	data := make([]any, len(inputs))
	for i, text := range inputs {
		data[i] = map[string]any{"object": "embedding", "index": i, "embedding": embedding(text)}
	}
	n := ai.EstimateTokens(strings.Join(inputs, "\n"))
	writeJSON(w, http.StatusOK, map[string]any{"object": "list", "model": req.Model, "data": data,
		"usage": map[string]any{"prompt_tokens": n, "total_tokens": n}})
}

// terms are the words of a text: runs of letters and digits, in lower case.
func terms(text string) []string {
	return strings.FieldsFunc(strings.ToLower(text), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
}

// embedding: every term adds 1 at its FNV-1a hash modulo Dimension; the vector is normalised, and a
// text without terms is e0.
func embedding(text string) []float32 {
	v := make([]float64, Dimension)
	words := terms(text)
	for _, t := range words {
		h := fnv.New32a()
		_, _ = h.Write([]byte(t))
		v[h.Sum32()%Dimension]++
	}
	if len(words) == 0 {
		v[0] = 1
	}
	var norm float64
	for _, x := range v {
		norm += x * x
	}
	norm = math.Sqrt(norm)
	out := make([]float32, Dimension)
	for i, x := range v {
		out[i] = float32(x / norm)
	}
	return out
}

func (s *Server) rerank(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Model     string   `json:"model"`
		Query     string   `json:"query"`
		Documents []string `json:"documents"`
		TopN      int      `json:"top_n"`
	}
	if !decode(w, r, &req) || !s.model(w, req.Model) {
		return
	}
	query := distinct(terms(req.Query))
	type result struct {
		index int
		score float64
	}
	results := make([]result, len(req.Documents))
	for i, doc := range req.Documents {
		have := map[string]bool{}
		for _, t := range terms(doc) {
			have[t] = true
		}
		hits := 0
		for _, t := range query {
			if have[t] {
				hits++
			}
		}
		results[i] = result{index: i}
		if len(query) > 0 {
			results[i].score = float64(hits) / float64(len(query))
		}
	}
	slices.SortStableFunc(results, func(a, b result) int {
		switch {
		case a.score > b.score:
			return -1
		case a.score < b.score:
			return 1
		}
		return a.index - b.index
	})
	if req.TopN > 0 && req.TopN < len(results) {
		results = results[:req.TopN]
	}
	out := make([]any, len(results))
	for i, res := range results {
		out[i] = map[string]any{"index": res.index, "relevance_score": res.score,
			"document": map[string]any{"text": req.Documents[res.index]}}
	}
	n := ai.EstimateTokens(req.Query + "\n" + strings.Join(req.Documents, "\n"))
	writeJSON(w, http.StatusOK, map[string]any{"model": req.Model, "results": out, "usage": map[string]any{"total_tokens": n}})
}

func distinct(words []string) []string {
	seen := map[string]bool{}
	out := words[:0:0]
	for _, w := range words {
		if !seen[w] {
			seen[w] = true
			out = append(out, w)
		}
	}
	return out
}

func (s *Server) transcribe(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxBody)
	var model string
	var audio []byte
	if strings.HasPrefix(r.Header.Get("Content-Type"), "application/json") {
		var req struct {
			Model      string `json:"model"`
			InputAudio struct {
				Data string `json:"data"`
			} `json:"input_audio"`
		}
		if !decode(w, r, &req) {
			return
		}
		b, err := base64.StdEncoding.DecodeString(req.InputAudio.Data)
		if err != nil {
			writeError(w, http.StatusBadRequest, "invalid_request_error", "input_audio.data is not base64")
			return
		}
		model, audio = req.Model, b
	} else {
		if err := r.ParseMultipartForm(maxBody); err != nil {
			writeError(w, http.StatusBadRequest, "invalid_request_error", "the request is not multipart: "+err.Error())
			return
		}
		f, _, err := r.FormFile("file")
		if err != nil {
			writeError(w, http.StatusBadRequest, "invalid_request_error", "the request has no file")
			return
		}
		defer func() { _ = f.Close() }()
		b, err := io.ReadAll(f)
		if err != nil {
			writeError(w, http.StatusBadRequest, "invalid_request_error", "the file could not be read")
			return
		}
		model, audio = r.FormValue("model"), b
	}
	if !s.model(w, model) {
		return
	}
	sum := sha256.Sum256(audio)
	s.mu.Lock()
	text, ok := s.audio[hex.EncodeToString(sum[:])]
	s.mu.Unlock()
	if !ok {
		text = DefaultTranscript
	}
	writeJSON(w, http.StatusOK, map[string]any{"text": text})
}

// cutUTF8 returns s cut to at most n bytes without splitting a character.
func cutUTF8(s string, n int) string {
	if len(s) <= n {
		return s
	}
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n]
}
