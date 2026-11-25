// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package adapters

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"github.com/syvoray/sfm/server/internal/ai"
	"github.com/syvoray/sfm/server/internal/ai/catalog"
)

// Anthropic speaks the native Messages API (spec §5.5), without an SDK.
type Anthropic struct {
	ep ai.Endpoint
}

// NewAnthropic returns the adapter for ep.
func NewAnthropic(ep ai.Endpoint) *Anthropic { return &Anthropic{ep: ep} }

// errAudio: the Messages API takes no audio.
var errAudio = errors.New("anthropic: audio input is not supported")

// anthropicDefaultMaxTokens is max_tokens when neither the call nor the settings give one: the API
// requires the field.
const anthropicDefaultMaxTokens = 4096

func (a *Anthropic) path() string {
	if p := a.ep.Settings.Chat.Path; p != "" {
		return p
	}
	return "/v1/messages"
}

// Chat sends one message request and reads the whole reply.
func (a *Anthropic) Chat(ctx context.Context, call ai.ChatCall) (ai.ChatResult, error) {
	body, err := a.body(call)
	if err != nil {
		return ai.ChatResult{}, err
	}
	var reply struct {
		Model   string `json:"model"`
		Content []struct {
			Type     string `json:"type"`
			Text     string `json:"text"`
			Thinking string `json:"thinking"`
		} `json:"content"`
		StopReason string `json:"stop_reason"`
		Usage      struct {
			InputTokens  int `json:"input_tokens"`
			OutputTokens int `json:"output_tokens"`
		} `json:"usage"`
	}
	if err := postJSON(ctx, a.ep, a.path(), body, &reply); err != nil {
		return ai.ChatResult{}, err
	}
	var text, reasoning strings.Builder
	for _, block := range reply.Content {
		switch block.Type {
		case "text":
			text.WriteString(block.Text)
		case "thinking":
			reasoning.WriteString(block.Thinking)
		}
	}
	res := ai.ChatResult{
		Text: text.String(), Reasoning: reasoning.String(), Model: reply.Model,
		FinishReason: anthropicFinish(reply.StopReason),
		Usage:        ai.Usage{InputTokens: reply.Usage.InputTokens, OutputTokens: reply.Usage.OutputTokens},
	}
	if res.FinishReason == ai.FinishRefusal {
		res.Refusal = res.Text
	}
	return res, nil
}

// ChatStream sends one message request with stream on, handing every text delta to onDelta.
func (a *Anthropic) ChatStream(ctx context.Context, call ai.ChatCall, onDelta func(string)) (ai.ChatResult, error) {
	body, err := a.body(call)
	if err != nil {
		return ai.ChatResult{}, err
	}
	body["stream"] = true
	var (
		res             ai.ChatResult
		text, reasoning strings.Builder
		stopped         bool
	)
	end, err := postStream(ctx, a.ep, a.path(), body, func(event, data string) error {
		var ev struct {
			Type    string `json:"type"`
			Message struct {
				Model string `json:"model"`
				Usage struct {
					InputTokens int `json:"input_tokens"`
				} `json:"usage"`
			} `json:"message"`
			Delta struct {
				Type       string `json:"type"`
				Text       string `json:"text"`
				Thinking   string `json:"thinking"`
				StopReason string `json:"stop_reason"`
			} `json:"delta"`
			Usage struct {
				OutputTokens int `json:"output_tokens"`
			} `json:"usage"`
			Error struct {
				Type string `json:"type"`
			} `json:"error"`
		}
		if err := json.Unmarshal([]byte(data), &ev); err != nil {
			return ai.NewProviderError(http.StatusBadGateway, nil, []byte("a stream event is not JSON: "+data))
		}
		kind := ev.Type
		if kind == "" {
			kind = event
		}
		switch kind {
		case "message_start":
			res.Model = ev.Message.Model
			res.Usage.InputTokens = ev.Message.Usage.InputTokens
		case "content_block_delta":
			switch ev.Delta.Type {
			case "text_delta":
				if ev.Delta.Text != "" {
					text.WriteString(ev.Delta.Text)
					onDelta(ev.Delta.Text)
				}
			case "thinking_delta":
				reasoning.WriteString(ev.Delta.Thinking)
			}
		case "message_delta":
			if ev.Delta.StopReason != "" {
				res.FinishReason = anthropicFinish(ev.Delta.StopReason)
			}
			res.Usage.OutputTokens = ev.Usage.OutputTokens // cumulative
		case "message_stop":
			stopped = true
		case "error":
			return ai.NewProviderError(streamErrorStatus(ev.Error.Type), nil, []byte(data))
		}
		return nil
	})
	if err != nil {
		return ai.ChatResult{}, err
	}
	switch {
	case end.events == 0:
		return ai.ChatResult{}, badReply("the event stream carried no events")
	case !stopped && res.FinishReason == "":
		return ai.ChatResult{}, badReply("the event stream ended before the answer did")
	}
	res.Text, res.Reasoning = text.String(), reasoning.String()
	if res.FinishReason == ai.FinishRefusal {
		res.Refusal = res.Text
	}
	return res, nil
}

// body is the request of spec §9.8 in the Messages shape.
func (a *Anthropic) body(call ai.ChatCall) (map[string]any, error) {
	s := a.ep.Settings.Chat
	messages := make([]map[string]any, 0, len(call.Messages))
	for _, m := range call.Messages {
		blocks, err := anthropicBlocks(m.Parts)
		if err != nil {
			return nil, err
		}
		messages = append(messages, map[string]any{"role": m.Role, "content": blocks})
	}
	maxTokens := call.MaxTokens
	if maxTokens <= 0 {
		maxTokens = s.MaxTokens
	}
	if maxTokens <= 0 {
		maxTokens = anthropicDefaultMaxTokens
	}
	body := map[string]any{"model": call.Model, "max_tokens": maxTokens, "messages": messages}
	if call.System != "" {
		body["system"] = call.System
	}
	// Settings.Chat.Temperature false: the version the preset pins refuses temperature on every model.
	if call.Temperature != nil && (s.Temperature == nil || *s.Temperature) {
		body["temperature"] = *call.Temperature
	}
	if call.Output == catalog.TierJSONSchema { // json_object has no equivalent: the prompt carries the schema
		schema := call.Schema
		if len(s.SchemaStrip) > 0 {
			stripped, err := ai.StripKeywords(schema, s.SchemaStrip)
			if err != nil {
				return nil, err
			}
			schema = stripped
		}
		body["output_config"] = map[string]any{"format": map[string]any{"type": "json_schema", "schema": schema}}
	}
	deepMerge(body, s.ExtraBody)
	deepMerge(body, call.Extra) // output_config.effort lands next to output_config.format
	return body, nil
}

// anthropicBlocks keeps the parts in their order (a frame's label stays next to its frame) and drops
// empty texts, which the Messages API refuses.
func anthropicBlocks(parts []ai.Part) ([]map[string]any, error) {
	blocks := make([]map[string]any, 0, len(parts))
	for _, p := range parts {
		switch {
		case len(p.AudioWAV) > 0:
			return nil, errAudio
		case len(p.ImageJPEG) > 0:
			blocks = append(blocks, map[string]any{"type": "image", "source": map[string]any{
				"type": "base64", "media_type": "image/jpeg", "data": base64.StdEncoding.EncodeToString(p.ImageJPEG)}})
		case p.Text != "":
			blocks = append(blocks, map[string]any{"type": "text", "text": p.Text})
		}
	}
	return blocks, nil
}

// anthropicFinish maps stop_reason to the Finish constants; anything else passes as it is.
func anthropicFinish(reason string) string {
	switch reason {
	case "end_turn", "stop_sequence":
		return ai.FinishStop
	case "max_tokens", "model_context_window_exceeded":
		return ai.FinishLength
	case "refusal":
		return ai.FinishRefusal
	}
	return reason
}

// streamErrorStatus is the HTTP status an error event stands for.
func streamErrorStatus(errorType string) int {
	switch errorType {
	case "overloaded_error":
		return 529
	case "rate_limit_error":
		return http.StatusTooManyRequests
	}
	return http.StatusInternalServerError
}
