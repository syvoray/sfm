// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package adapters

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"strings"

	"github.com/syvoray/sfm/server/internal/ai"
	"github.com/syvoray/sfm/server/internal/ai/catalog"
)

// OpenAI speaks the OpenAI-compatible protocol for one endpoint.
type OpenAI struct {
	ep ai.Endpoint
}

// NewOpenAI returns the adapter for ep.
func NewOpenAI(ep ai.Endpoint) *OpenAI { return &OpenAI{ep: ep} }

// chatPath is the route of chat completions under the base URL.
func (o *OpenAI) chatPath() string {
	if p := o.ep.Settings.Chat.Path; p != "" {
		return p
	}
	return "/chat/completions"
}

// Chat sends one chat completion and reads the whole reply.
func (o *OpenAI) Chat(ctx context.Context, call ai.ChatCall) (ai.ChatResult, error) {
	body, err := o.chatBody(call)
	if err != nil {
		return ai.ChatResult{}, err
	}
	var raw json.RawMessage
	if err := postJSON(ctx, o.ep, o.chatPath(), body, &raw); err != nil {
		return ai.ChatResult{}, err
	}
	var reply chatReply
	if err := json.Unmarshal(raw, &reply); err != nil || len(reply.Choices) == 0 {
		// A 200 with an error object or no choices: the provider did not answer the request.
		return ai.ChatResult{}, ai.NewProviderError(http.StatusBadGateway, nil, raw)
	}
	choice := reply.Choices[0]
	res := ai.ChatResult{
		Text:         contentText(choice.Message.Content),
		Reasoning:    firstNonEmpty(choice.Message.Reasoning, choice.Message.ReasoningContent),
		FinishReason: choice.FinishReason,
		Refusal:      choice.Message.Refusal,
		Model:        reply.Model,
	}
	if res.Refusal != "" {
		res.FinishReason = ai.FinishRefusal
	}
	reply.Usage.fill(&res)
	return res, nil
}

// ChatStream sends one chat completion with stream on, handing every content delta to onDelta.
func (o *OpenAI) ChatStream(ctx context.Context, call ai.ChatCall, onDelta func(string)) (ai.ChatResult, error) {
	body, err := o.chatBody(call)
	if err != nil {
		return ai.ChatResult{}, err
	}
	body["stream"] = true
	body["stream_options"] = map[string]any{"include_usage": true}
	var (
		res       ai.ChatResult
		text      strings.Builder
		reasoning strings.Builder
	)
	end, err := postStream(ctx, o.ep, o.chatPath(), body, func(_, data string) error {
		var c chatChunk
		if err := json.Unmarshal([]byte(data), &c); err != nil {
			return ai.NewProviderError(http.StatusBadGateway, nil, []byte("a stream event is not JSON: "+data))
		}
		if len(c.Error) > 0 && string(c.Error) != "null" {
			return ai.NewProviderError(http.StatusBadGateway, nil, []byte(data))
		}
		if res.Model == "" {
			res.Model = c.Model
		}
		for _, ch := range c.Choices {
			if d := contentText(ch.Delta.Content); d != "" {
				text.WriteString(d)
				onDelta(d)
			}
			reasoning.WriteString(ch.Delta.Reasoning)
			reasoning.WriteString(ch.Delta.ReasoningContent)
			res.Refusal += ch.Delta.Refusal
			if ch.FinishReason != nil && *ch.FinishReason != "" {
				res.FinishReason = *ch.FinishReason
			}
		}
		c.Usage.fill(&res)
		return nil
	})
	if err != nil {
		return ai.ChatResult{}, err
	}
	switch {
	case end.events == 0:
		return ai.ChatResult{}, badReply("the event stream carried no events")
	case !end.done && res.FinishReason == "":
		return ai.ChatResult{}, badReply("the event stream ended before the answer did")
	}
	res.Text, res.Reasoning = text.String(), reasoning.String()
	if res.Refusal != "" {
		res.FinishReason = ai.FinishRefusal
	}
	return res, nil
}

// chatBody is the request of spec §9.8 in the OpenAI shape.
func (o *OpenAI) chatBody(call ai.ChatCall) (map[string]any, error) {
	s := o.ep.Settings.Chat
	body := map[string]any{"model": call.Model, "messages": openAIMessages(call)}
	maxTokens := call.MaxTokens
	if maxTokens <= 0 {
		maxTokens = s.MaxTokens // a connection option; otherwise the provider's own default
	}
	if maxTokens > 0 {
		field := s.MaxTokensField
		if field == "" {
			field = "max_tokens"
		}
		body[field] = maxTokens
	}
	// Settings.Chat.Temperature false: the provider refuses the field, whatever the use asks.
	if call.Temperature != nil && (s.Temperature == nil || *s.Temperature) {
		body["temperature"] = *call.Temperature
	}
	switch call.Output {
	case catalog.TierJSONSchema:
		schema := call.Schema
		if len(s.SchemaStrip) > 0 {
			stripped, err := ai.StripKeywords(schema, s.SchemaStrip)
			if err != nil {
				return nil, err
			}
			schema = stripped
		}
		body["response_format"] = map[string]any{"type": "json_schema", "json_schema": map[string]any{
			"name": "response", "schema": schema, "strict": s.SchemaStrict}}
	case catalog.TierJSONObject:
		body["response_format"] = map[string]any{"type": "json_object"}
	}
	deepMerge(body, s.ExtraBody)
	deepMerge(body, call.Extra)
	return body, nil
}

// openAIMessages: the system prompt first, then every message in order.
func openAIMessages(call ai.ChatCall) []map[string]any {
	out := make([]map[string]any, 0, len(call.Messages)+1)
	if call.System != "" {
		out = append(out, map[string]any{"role": "system", "content": call.System})
	}
	for _, m := range call.Messages {
		out = append(out, map[string]any{"role": m.Role, "content": openAIContent(m.Parts)})
	}
	return out
}

// openAIContent: text alone goes as one string (parts joined by a blank line); with an image or audio,
// a list of parts.
func openAIContent(parts []ai.Part) any {
	media := false
	for _, p := range parts {
		if len(p.ImageJPEG) > 0 || len(p.AudioWAV) > 0 {
			media = true
		}
	}
	if !media {
		texts := make([]string, 0, len(parts))
		for _, p := range parts {
			texts = append(texts, p.Text)
		}
		return strings.Join(texts, "\n\n")
	}
	list := make([]map[string]any, 0, len(parts))
	for _, p := range parts {
		switch {
		case len(p.ImageJPEG) > 0:
			list = append(list, map[string]any{"type": "image_url", "image_url": map[string]any{
				"url": "data:image/jpeg;base64," + base64.StdEncoding.EncodeToString(p.ImageJPEG)}})
		case len(p.AudioWAV) > 0:
			list = append(list, map[string]any{"type": "input_audio", "input_audio": map[string]any{
				"data": base64.StdEncoding.EncodeToString(p.AudioWAV), "format": "wav"}})
		default:
			list = append(list, map[string]any{"type": "text", "text": p.Text})
		}
	}
	return list
}

type chatReply struct {
	Model   string `json:"model"`
	Choices []struct {
		FinishReason string `json:"finish_reason"`
		Message      struct {
			Content          json.RawMessage `json:"content"`
			Refusal          string          `json:"refusal"`
			Reasoning        string          `json:"reasoning"`
			ReasoningContent string          `json:"reasoning_content"`
		} `json:"message"`
	} `json:"choices"`
	Usage *openAIUsage `json:"usage"`
}

type chatChunk struct {
	Model   string `json:"model"`
	Choices []struct {
		Delta struct {
			Content          json.RawMessage `json:"content"`
			Refusal          string          `json:"refusal"`
			Reasoning        string          `json:"reasoning"`
			ReasoningContent string          `json:"reasoning_content"`
		} `json:"delta"`
		FinishReason *string `json:"finish_reason"`
	} `json:"choices"`
	Usage *openAIUsage    `json:"usage"`
	Error json.RawMessage `json:"error"`
}

type openAIUsage struct {
	PromptTokens     int      `json:"prompt_tokens"`
	CompletionTokens int      `json:"completion_tokens"`
	Cost             *float64 `json:"cost"` // OpenRouter, US dollars
}

// fill copies the usage into res; nil (no usage in this reply or event) changes nothing.
func (u *openAIUsage) fill(res *ai.ChatResult) {
	if u == nil {
		return
	}
	res.Usage.InputTokens, res.Usage.OutputTokens = u.PromptTokens, u.CompletionTokens
	if u.Cost != nil {
		c := *u.Cost
		res.Cost = &c
	}
}

// contentText reads a content field: a string, a list of {"type":"text","text":...} parts, or null.
func contentText(raw json.RawMessage) string {
	if len(raw) == 0 || string(raw) == "null" {
		return ""
	}
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s
	}
	var parts []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	}
	if json.Unmarshal(raw, &parts) != nil {
		return ""
	}
	var b strings.Builder
	for _, p := range parts {
		if p.Type == "" || p.Type == "text" || p.Type == "output_text" {
			b.WriteString(p.Text)
		}
	}
	return b.String()
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if v != "" {
			return v
		}
	}
	return ""
}
