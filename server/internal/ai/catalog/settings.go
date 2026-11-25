// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package catalog

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
)

// Settings are the protocol details of a preset; a connection's options override them (Merge).
// Empty fields mean the adapter's default, written next to each field.
type Settings struct {
	Health HealthSettings `yaml:"health" json:"health"`
	Chat   ChatSettings   `yaml:"chat" json:"chat"`
	Embed  EmbedSettings  `yaml:"embed" json:"embed"`
	Rerank RerankSettings `yaml:"rerank" json:"rerank"`
	ASR    ASRSettings    `yaml:"asr" json:"asr"`
}

// HealthSettings is how the health checker reaches a connection (Task 18). Path is joined to the
// base URL like every other path, or to the scheme and host alone when Root is set (a server whose
// /health lives outside its API prefix); "" means a plain TCP connection. Lists says that Path is
// the model listing of the preset's discovery method, so the checker also marks the models that
// left it; any other path only says the server is up.
type HealthSettings struct {
	Path  string `yaml:"path" json:"path,omitempty"`
	Root  bool   `yaml:"root" json:"root,omitempty"`
	Lists bool   `yaml:"lists" json:"lists,omitempty"`
}

// ChatSettings shape chat and vision requests.
type ChatSettings struct {
	Path             string                    `yaml:"path" json:"path,omitempty"`                           // /chat/completions; /v1/messages for anthropic
	MaxTokensField   string                    `yaml:"max_tokens_field" json:"max_tokens_field,omitempty"`   // max_tokens
	MaxTokens        int                       `yaml:"max_tokens" json:"max_tokens,omitempty"`               // 4096, when the use sets none
	Temperature      *bool                     `yaml:"temperature" json:"temperature,omitempty"`             // nil = send when the use sets one
	StructuredOutput string                    `yaml:"structured_output" json:"structured_output,omitempty"` // json_schema
	SchemaStrict     bool                      `yaml:"schema_strict" json:"schema_strict,omitempty"`
	SchemaStrip      []string                  `yaml:"schema_strip" json:"schema_strip,omitempty"`
	Reasoning        map[string]map[string]any `yaml:"reasoning" json:"reasoning,omitempty"` // off|low|medium|high -> body fragment
	ExtraBody        map[string]any            `yaml:"extra_body" json:"extra_body,omitempty"`
}

// EmbedSettings shape embedding requests.
type EmbedSettings struct {
	Path      string         `yaml:"path" json:"path,omitempty"`           // /embeddings
	MaxBatch  int            `yaml:"max_batch" json:"max_batch,omitempty"` // 32
	ExtraBody map[string]any `yaml:"extra_body" json:"extra_body,omitempty"`
}

// RerankSettings: a field name "-" means the field is not sent (model, top_n) or, for results_field,
// that the reply is a bare array.
type RerankSettings struct {
	Path           string         `yaml:"path" json:"path,omitempty"`                       // /rerank
	ModelField     string         `yaml:"model_field" json:"model_field,omitempty"`         // model
	DocumentsField string         `yaml:"documents_field" json:"documents_field,omitempty"` // documents
	TopNField      string         `yaml:"top_n_field" json:"top_n_field,omitempty"`         // top_n
	ResultsField   string         `yaml:"results_field" json:"results_field,omitempty"`     // results
	ScoreField     string         `yaml:"score_field" json:"score_field,omitempty"`         // relevance_score
	MaxDocs        int            `yaml:"max_docs" json:"max_docs,omitempty"`               // 64
	ExtraBody      map[string]any `yaml:"extra_body" json:"extra_body,omitempty"`
}

// ASRSettings shape transcription requests. ExtraBody is merged into a json body; with multipart each
// of its top-level fields is a form field (an object or a list as its JSON, as OpenRouter takes
// provider).
type ASRSettings struct {
	Path           string         `yaml:"path" json:"path,omitempty"`                         // /audio/transcriptions
	Body           string         `yaml:"body" json:"body,omitempty"`                         // multipart | json
	MaxClipSeconds int            `yaml:"max_clip_seconds" json:"max_clip_seconds,omitempty"` // 30
	MaxBytes       int            `yaml:"max_bytes" json:"max_bytes,omitempty"`               // 26214400
	ExtraBody      map[string]any `yaml:"extra_body" json:"extra_body,omitempty"`
}

// reasoningLevels are the keys of ChatSettings.Reasoning.
var reasoningLevels = []string{"off", "low", "medium", "high"}

// validate checks the rules that hold for settings on their own, in a preset file or after Merge.
func (s Settings) validate() error {
	if p := s.Health.Path; p != "" && !strings.HasPrefix(p, "/") {
		return errors.New("settings.health.path must be empty or start with /")
	}
	switch s.Chat.StructuredOutput {
	case "", TierJSONSchema, TierJSONObject, TierPrompt:
	default:
		return fmt.Errorf("settings.chat.structured_output %q is not one of %s, %s, %s",
			s.Chat.StructuredOutput, TierJSONSchema, TierJSONObject, TierPrompt)
	}
	for _, level := range slices.Sorted(maps.Keys(s.Chat.Reasoning)) {
		if !slices.Contains(reasoningLevels, level) {
			return fmt.Errorf("settings.chat.reasoning: unknown level %q (use %s)", level, strings.Join(reasoningLevels, ", "))
		}
	}
	switch s.ASR.Body {
	case "", "multipart", "json":
	default:
		return fmt.Errorf("settings.asr.body %q is not multipart or json", s.ASR.Body)
	}
	// Settings end up in JSON request bodies; YAML can hold what JSON cannot, such as a map with
	// numbers for keys.
	if _, err := json.Marshal(s); err != nil {
		return fmt.Errorf("settings cannot be written as JSON: %w", err)
	}
	return nil
}

// Merge returns s with a connection's options applied: objects merge key by key, a null removes the
// key, anything else replaces. An unknown field is an error, and so is a result that breaks a rule
// of the preset files (a structured output tier, a reasoning level, an ASR body or a health path).
func (s Settings) Merge(options json.RawMessage) (Settings, error) {
	options = bytes.TrimSpace(options)
	if len(options) == 0 || string(options) == "{}" || string(options) == "null" {
		return s, nil
	}
	var patch map[string]any
	if err := json.Unmarshal(options, &patch); err != nil {
		return Settings{}, errors.New("catalog: the options must be a JSON object")
	}
	// The options alone, decoded strictly, catch an unknown field even where a null removes it.
	if err := decodeStrict(options, &Settings{}); err != nil {
		return Settings{}, fmt.Errorf("catalog: options: %w", err)
	}
	var tree map[string]any
	raw, err := json.Marshal(s)
	if err == nil {
		err = json.Unmarshal(raw, &tree)
	}
	if err != nil {
		return Settings{}, fmt.Errorf("catalog: settings: %w", err)
	}
	mergeInto(tree, patch)
	merged, err := json.Marshal(tree)
	if err != nil {
		return Settings{}, fmt.Errorf("catalog: options: %w", err)
	}
	var out Settings
	if err := decodeStrict(merged, &out); err != nil {
		return Settings{}, fmt.Errorf("catalog: options: %w", err)
	}
	if err := out.validate(); err != nil {
		return Settings{}, fmt.Errorf("catalog: options: %w", err)
	}
	return out, nil
}

func decodeStrict(data []byte, v any) error {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	return dec.Decode(v)
}

// mergeInto applies patch to dst: a null removes the key, an object merges into the object at the
// same key (or into a new one, so a null inside it never lands as a value), anything else replaces.
func mergeInto(dst, patch map[string]any) {
	for k, v := range patch {
		if v == nil {
			delete(dst, k)
			continue
		}
		if obj, ok := v.(map[string]any); ok {
			sub, ok := dst[k].(map[string]any)
			if !ok {
				sub = map[string]any{}
				dst[k] = sub
			}
			mergeInto(sub, obj)
			continue
		}
		dst[k] = v
	}
}

// clone copies the maps, slices and pointers of s.
func (s Settings) clone() Settings {
	if t := s.Chat.Temperature; t != nil {
		v := *t
		s.Chat.Temperature = &v
	}
	s.Chat.SchemaStrip = slices.Clone(s.Chat.SchemaStrip)
	if s.Chat.Reasoning != nil {
		r := make(map[string]map[string]any, len(s.Chat.Reasoning))
		for level, fragment := range s.Chat.Reasoning {
			r[level] = cloneMap(fragment)
		}
		s.Chat.Reasoning = r
	}
	s.Chat.ExtraBody = cloneMap(s.Chat.ExtraBody)
	s.Embed.ExtraBody = cloneMap(s.Embed.ExtraBody)
	s.Rerank.ExtraBody = cloneMap(s.Rerank.ExtraBody)
	return s
}

func cloneMap(m map[string]any) map[string]any {
	if m == nil {
		return nil
	}
	out := make(map[string]any, len(m))
	for k, v := range m {
		out[k] = cloneValue(v)
	}
	return out
}

func cloneValue(v any) any {
	switch v := v.(type) {
	case map[string]any:
		return cloneMap(v)
	case map[any]any: // YAML's map when a key is not a string
		out := make(map[any]any, len(v))
		for k, e := range v {
			out[k] = cloneValue(e)
		}
		return out
	case []any:
		out := make([]any, len(v))
		for i, e := range v {
			out[i] = cloneValue(e)
		}
		return out
	}
	return v
}
