// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package evalset

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strings"

	"github.com/syvoray/sfm/server/internal/ai"
)

// Bounds of what is read from the endpoint.
const (
	maxReplyBody = 8 << 20
	maxErrorBody = 512
)

// OpenAI is a Classifier for an OpenAI-compatible POST {BaseURL}/chat/completions, for this
// evaluation only (the server talks to models through the ai package). It sends the system prompt
// and the user text as two messages, temperature 0, and response_format json_schema with the
// request's schema ("json_object" and "none" are the other ResponseFormat values). From the reply
// it drops <think>...</think> blocks and a ```json fence before checking that it is JSON.
type OpenAI struct {
	BaseURL        string
	APIKey         string
	Model          string
	ResponseFormat string // "" means json_schema
	HTTP           *http.Client
}

var thinking = regexp.MustCompile(`(?s)<think>.*?</think>`)

func (o OpenAI) Classify(ctx context.Context, req ai.ChatRequest) (json.RawMessage, error) {
	var user strings.Builder
	for _, m := range req.Messages {
		for _, p := range m.Parts {
			user.WriteString(p.Text)
		}
	}
	body := map[string]any{
		"model":       o.Model,
		"temperature": 0,
		"messages": []map[string]string{
			{"role": "system", "content": req.System},
			{"role": "user", "content": user.String()},
		},
	}
	switch o.ResponseFormat {
	case "", "json_schema":
		body["response_format"] = map[string]any{
			"type": "json_schema", "json_schema": map[string]any{"name": "analysis", "schema": req.Schema},
		}
	case "json_object":
		body["response_format"] = map[string]any{"type": "json_object"}
	case "none":
	default:
		return nil, fmt.Errorf("evalset: unknown response format %q (json_schema, json_object or none)", o.ResponseFormat)
	}
	payload, err := json.Marshal(body)
	if err != nil {
		return nil, fmt.Errorf("evalset: encode the request: %w", err)
	}
	hreq, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(o.BaseURL, "/")+"/chat/completions", bytes.NewReader(payload))
	if err != nil {
		return nil, fmt.Errorf("evalset: %w", err)
	}
	hreq.Header.Set("Content-Type", "application/json")
	if o.APIKey != "" {
		hreq.Header.Set("Authorization", "Bearer "+o.APIKey)
	}
	client := o.HTTP
	if client == nil {
		client = http.DefaultClient
	}
	resp, err := client.Do(hreq)
	if err != nil {
		return nil, fmt.Errorf("evalset: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		snippet, _ := io.ReadAll(io.LimitReader(resp.Body, maxErrorBody))
		return nil, fmt.Errorf("evalset: the endpoint answered %d: %s", resp.StatusCode, strings.TrimSpace(string(snippet)))
	}
	var out struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxReplyBody)).Decode(&out); err != nil {
		return nil, fmt.Errorf("evalset: the reply does not decode: %w", err)
	}
	if len(out.Choices) == 0 {
		return nil, errors.New("evalset: the reply has no choice")
	}
	content := cleanContent(out.Choices[0].Message.Content)
	if !json.Valid([]byte(content)) {
		return nil, fmt.Errorf("evalset: the reply is not JSON: %.200s", content)
	}
	return json.RawMessage(content), nil
}

// cleanContent drops reasoning blocks and a Markdown code fence around the JSON.
func cleanContent(s string) string {
	s = strings.TrimSpace(thinking.ReplaceAllString(s, ""))
	if strings.HasPrefix(s, "```") {
		if i := strings.IndexByte(s, '\n'); i >= 0 {
			s = s[i+1:]
		}
		s = strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(s), "```"))
	}
	return s
}
