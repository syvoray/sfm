// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package adapters

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net/url"
	"reflect"
	"slices"
	"strconv"
	"strings"

	"github.com/syvoray/sfm/server/internal/ai"
	"github.com/syvoray/sfm/server/internal/ai/catalog"
)

// NewDiscoverer returns the model listing of one discovery method. DiscoveryNone has no listing and,
// like an unknown method, is an error. Names makes exactly one request; Models may make more.
func NewDiscoverer(method string, ep ai.Endpoint) (ai.Discoverer, error) {
	switch method {
	case catalog.DiscoveryOpenAI:
		return openAIDiscovery{ep: ep}, nil
	case catalog.DiscoveryVLLM:
		return vllmDiscovery{ep: ep}, nil
	case catalog.DiscoveryLlamaCpp:
		return llamaCppDiscovery{ep: ep}, nil
	case catalog.DiscoveryOpenRouter:
		return openRouterDiscovery{ep: ep}, nil
	case catalog.DiscoveryAnthropic:
		return anthropicDiscovery{ep: ep}, nil
	case catalog.DiscoveryOllama:
		return ollamaDiscovery{ep: ep}, nil
	case catalog.DiscoveryLMStudio:
		return lmStudioDiscovery{ep: ep}, nil
	case catalog.DiscoveryNone:
		return nil, fmt.Errorf("adapters: discovery method %q has no model listing", method)
	}
	return nil, fmt.Errorf("adapters: unknown discovery method %q", method)
}

// --- shared ---------------------------------------------------------------------------------------

// modelList is GET /models of the OpenAI shape, with the extra fields vLLM and llama.cpp add.
type modelList struct {
	Data []struct {
		ID          string   `json:"id"`
		MaxModelLen *float64 `json:"max_model_len"` // vLLM
		Meta        *struct {
			NCtxTrain *float64 `json:"n_ctx_train"` // llama.cpp
		} `json:"meta"`
	} `json:"data"`
}

// UnmarshalJSON takes the OpenAI shape ({"object":"list","data":[...]}) and a bare array of models
// (Together's GET /v1/models).
func (l *modelList) UnmarshalJSON(b []byte) error {
	if b = bytes.TrimSpace(b); len(b) > 0 && b[0] == '[' {
		return json.Unmarshal(b, &l.Data)
	}
	type object modelList // no UnmarshalJSON: the plain decoding
	return json.Unmarshal(b, (*object)(l))
}

func listModels(ctx context.Context, ep ai.Endpoint) (modelList, error) {
	var l modelList
	err := getJSON(ctx, ep, "/models", &l)
	return l, err
}

func (l modelList) names() []string {
	out := make([]string, 0, len(l.Data))
	for _, m := range l.Data {
		if m.ID != "" {
			out = append(out, m.ID)
		}
	}
	return out
}

// rootOf is the endpoint of a local runtime's own routes: the base URL without a final /v1.
func rootOf(ep ai.Endpoint) ai.Endpoint {
	ep.BaseURL = strings.TrimSuffix(strings.TrimRight(ep.BaseURL, "/"), "/v1")
	return ep
}

// positive is a count from the listing, or nil when it is absent, not a number or not positive.
func positive(v any) *int {
	var f float64
	switch n := v.(type) {
	case float64:
		f = n
	case *float64:
		if n == nil {
			return nil
		}
		f = *n
	default:
		return nil
	}
	if f <= 0 || f > math.MaxInt32 || math.IsNaN(f) {
		return nil
	}
	i := int(f)
	return &i
}

func yes() *bool { t := true; return &t }

func str(s string) *string { return &s }

// draft collects one model's roles and profile; Roles and the sub-profiles appear only when set.
type draft struct {
	name    string
	roles   map[ai.Role]bool
	profile catalog.Profile
}

func newDraft(name string) *draft { return &draft{name: name, roles: map[ai.Role]bool{}} }

func (d *draft) role(r ai.Role) { d.roles[r] = true }

func (d *draft) chat() *catalog.ChatProfile {
	if d.profile.Chat == nil {
		d.profile.Chat = &catalog.ChatProfile{}
	}
	return d.profile.Chat
}

func (d *draft) embed() *catalog.EmbedProfile {
	if d.profile.Embed == nil {
		d.profile.Embed = &catalog.EmbedProfile{}
	}
	return d.profile.Embed
}

func (d *draft) price() *catalog.Price {
	if d.profile.Price == nil {
		d.profile.Price = &catalog.Price{}
	}
	return d.profile.Price
}

// model is the result: roles in ai.Roles order, nil when the listing suggested none, and no
// sub-profile that holds nothing.
func (d *draft) model() ai.DiscoveredModel {
	if d.profile.Chat != nil && reflect.ValueOf(*d.profile.Chat).IsZero() {
		d.profile.Chat = nil
	}
	if d.profile.Embed != nil && reflect.ValueOf(*d.profile.Embed).IsZero() {
		d.profile.Embed = nil
	}
	if d.profile.Price != nil && reflect.ValueOf(*d.profile.Price).IsZero() {
		d.profile.Price = nil
	}
	var roles []ai.Role
	for _, r := range ai.Roles {
		if d.roles[r] {
			roles = append(roles, r)
		}
	}
	return ai.DiscoveredModel{Name: d.name, Roles: roles, Profile: d.profile}
}

func namesOnly(names []string) []ai.DiscoveredModel {
	out := make([]ai.DiscoveredModel, 0, len(names))
	for _, n := range names {
		out = append(out, ai.DiscoveredModel{Name: n})
	}
	return out
}

// --- openai: names only -----------------------------------------------------------------------------

type openAIDiscovery struct{ ep ai.Endpoint }

func (d openAIDiscovery) Names(ctx context.Context) ([]string, error) {
	l, err := listModels(ctx, d.ep)
	return l.names(), err
}

func (d openAIDiscovery) Models(ctx context.Context) ([]ai.DiscoveredModel, error) {
	l, err := listModels(ctx, d.ep)
	if err != nil {
		return nil, err
	}
	return namesOnly(l.names()), nil
}

// --- vllm: max_model_len, for chat and embedding alike (the listing does not say which) -----------

type vllmDiscovery struct{ ep ai.Endpoint }

func (d vllmDiscovery) Names(ctx context.Context) ([]string, error) {
	l, err := listModels(ctx, d.ep)
	return l.names(), err
}

func (d vllmDiscovery) Models(ctx context.Context) ([]ai.DiscoveredModel, error) {
	l, err := listModels(ctx, d.ep)
	if err != nil {
		return nil, err
	}
	out := make([]ai.DiscoveredModel, 0, len(l.Data))
	for _, m := range l.Data {
		if m.ID == "" {
			continue
		}
		dr := newDraft(m.ID)
		if n := positive(m.MaxModelLen); n != nil {
			dr.chat().ContextTokens = n
			window := *n
			dr.embed().MaxInputTokens = &window
		}
		out = append(out, dr.model())
	}
	return out, nil
}

// --- llamacpp: the trained context, or the smaller window the server started with -----------------

type llamaCppDiscovery struct{ ep ai.Endpoint }

func (d llamaCppDiscovery) Names(ctx context.Context) ([]string, error) {
	l, err := listModels(ctx, d.ep)
	return l.names(), err
}

func (d llamaCppDiscovery) Models(ctx context.Context) ([]ai.DiscoveredModel, error) {
	l, err := listModels(ctx, d.ep)
	if err != nil {
		return nil, err
	}
	if len(l.Data) == 0 {
		return []ai.DiscoveredModel{}, nil
	}
	var props struct {
		DefaultGenerationSettings struct {
			NCtx *float64 `json:"n_ctx"`
		} `json:"default_generation_settings"`
	}
	var started *int
	if err := getJSON(ctx, rootOf(d.ep), "/props", &props); err == nil {
		started = positive(props.DefaultGenerationSettings.NCtx)
	} else if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	out := make([]ai.DiscoveredModel, 0, len(l.Data))
	for _, m := range l.Data {
		if m.ID == "" {
			continue
		}
		dr := newDraft(m.ID)
		var window *int
		if m.Meta != nil {
			window = positive(m.Meta.NCtxTrain)
		}
		if started != nil && (window == nil || *started < *window) {
			n := *started
			window = &n
		}
		if window != nil {
			dr.chat().ContextTokens = window
			w := *window // the server's window bounds an embedding input as much as a prompt
			dr.embed().MaxInputTokens = &w
		}
		out = append(out, dr.model())
	}
	return out, nil
}

// --- openrouter: modalities, windows, structured output and prices from one listing --------------

type openRouterDiscovery struct{ ep ai.Endpoint }

type openRouterModel struct {
	ID            string   `json:"id"`
	ContextLength *float64 `json:"context_length"`
	Architecture  struct {
		Modality         string   `json:"modality"`
		InputModalities  []string `json:"input_modalities"`
		OutputModalities []string `json:"output_modalities"`
	} `json:"architecture"`
	Pricing struct {
		Prompt     string `json:"prompt"`
		Completion string `json:"completion"`
	} `json:"pricing"`
	TopProvider struct {
		MaxCompletionTokens *float64 `json:"max_completion_tokens"`
	} `json:"top_provider"`
	SupportedParameters []string `json:"supported_parameters"`
}

func (d openRouterDiscovery) list(ctx context.Context) ([]openRouterModel, error) {
	var l struct {
		Data []openRouterModel `json:"data"`
	}
	err := getJSON(ctx, d.ep, "/models?output_modalities=all", &l)
	return l.Data, err
}

func (d openRouterDiscovery) Names(ctx context.Context) ([]string, error) {
	models, err := d.list(ctx)
	if err != nil {
		return nil, err
	}
	names := make([]string, 0, len(models))
	for _, m := range models {
		if m.ID != "" {
			names = append(names, m.ID)
		}
	}
	return names, nil
}

func (d openRouterDiscovery) Models(ctx context.Context) ([]ai.DiscoveredModel, error) {
	models, err := d.list(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]ai.DiscoveredModel, 0, len(models))
	for _, m := range models {
		if m.ID == "" {
			continue
		}
		in, outputs := m.Architecture.InputModalities, m.Architecture.OutputModalities
		if len(in) == 0 && len(outputs) == 0 { // older entries: "text+image->text"
			if before, after, ok := strings.Cut(m.Architecture.Modality, "->"); ok {
				in, outputs = strings.Split(before, "+"), strings.Split(after, "+")
			}
		}
		dr := newDraft(m.ID)
		if slices.Contains(outputs, "embeddings") {
			dr.role(ai.RoleEmbed)
			if n := positive(m.ContextLength); n != nil {
				dr.embed().MaxInputTokens = n
			}
		}
		if slices.Contains(outputs, "text") {
			dr.role(ai.RoleChat)
			c := dr.chat()
			c.ContextTokens = positive(m.ContextLength)
			c.MaxOutputTokens = positive(m.TopProvider.MaxCompletionTokens)
			if slices.Contains(in, "image") {
				dr.role(ai.RoleVision)
				c.Images = yes()
			}
			if slices.Contains(in, "audio") {
				c.Audio = yes()
			}
			switch {
			case slices.Contains(m.SupportedParameters, "structured_outputs"):
				c.StructuredOutput = str(catalog.TierJSONSchema)
			case slices.Contains(m.SupportedParameters, "response_format"):
				c.StructuredOutput = str(catalog.TierJSONObject)
			}
		}
		if p := perMillion(m.Pricing.Prompt); p != nil {
			dr.price().InputPerMTok = p
		}
		if p := perMillion(m.Pricing.Completion); p != nil {
			dr.price().OutputPerMTok = p
		}
		out = append(out, dr.model())
	}
	return out, nil
}

// perMillion turns OpenRouter's dollars per token, as text, into dollars per million tokens, rounded
// to 6 places; absent, unreadable and negative prices (OpenRouter's -1 means "varies") give nil.
func perMillion(s string) *float64 {
	f, err := strconv.ParseFloat(strings.TrimSpace(s), 64)
	if err != nil || f < 0 || math.IsNaN(f) || math.IsInf(f, 0) {
		return nil
	}
	v := math.Round(f*1e6*1e6) / 1e6
	return &v
}

// --- anthropic: the capabilities of every model, page by page -------------------------------------

// anthropicReasoning is the reasoning fragments a model's capabilities call for: off disables thinking
// where the model allows it; a level of effort the model lacks (or every level, without effort) gets
// an empty fragment, so the preset's output_config.effort is not sent and the model's default
// applies; off goes with low, the level the preset gives it.
func anthropicReasoning(disableThinking bool, effort *anthropicEffort) map[string]map[string]any {
	r := map[string]map[string]any{}
	if effort != nil {
		for level, s := range map[string]*supported{"low": effort.Low, "medium": effort.Medium, "high": effort.High} {
			if !effort.Supported || s == nil || !s.Supported {
				r[level] = map[string]any{}
			}
		}
		if _, noLow := r["low"]; noLow {
			r["off"] = map[string]any{}
		}
	}
	if disableThinking {
		r["off"] = map[string]any{"thinking": map[string]any{"type": "disabled"}}
	}
	return r
}

type anthropicDiscovery struct{ ep ai.Endpoint }

// anthropicMaxPages bounds the listing: 20 pages of 1000 models.
const anthropicMaxPages = 20

type anthropicModel struct {
	ID             string   `json:"id"`
	MaxInputTokens *float64 `json:"max_input_tokens"`
	MaxTokens      *float64 `json:"max_tokens"`
	Capabilities   *struct {
		ImageInput        *supported `json:"image_input"`
		StructuredOutputs *supported `json:"structured_outputs"`
		Thinking          *struct {
			Types map[string]supported `json:"types"`
		} `json:"thinking"`
		Effort *anthropicEffort `json:"effort"`
	} `json:"capabilities"`
}

// anthropicEffort is the effort capability: supported at all, and per level.
type anthropicEffort struct {
	Supported bool       `json:"supported"`
	Low       *supported `json:"low"`
	Medium    *supported `json:"medium"`
	High      *supported `json:"high"`
}

type supported struct {
	Supported bool `json:"supported"`
}

func (d anthropicDiscovery) list(ctx context.Context) ([]anthropicModel, error) {
	var all []anthropicModel
	after := ""
	for page := 0; page < anthropicMaxPages; page++ {
		q := url.Values{"limit": {"1000"}}
		if after != "" {
			q.Set("after_id", after)
		}
		var resp struct {
			Data    []anthropicModel `json:"data"`
			HasMore bool             `json:"has_more"`
			LastID  string           `json:"last_id"`
		}
		if err := getJSON(ctx, d.ep, "/v1/models?"+q.Encode(), &resp); err != nil {
			return nil, err
		}
		all = append(all, resp.Data...)
		if !resp.HasMore || resp.LastID == "" || resp.LastID == after {
			break
		}
		after = resp.LastID
	}
	return all, nil
}

func (d anthropicDiscovery) Names(ctx context.Context) ([]string, error) {
	models, err := d.list(ctx)
	if err != nil {
		return nil, err
	}
	names := make([]string, 0, len(models))
	for _, m := range models {
		if m.ID != "" {
			names = append(names, m.ID)
		}
	}
	return names, nil
}

func (d anthropicDiscovery) Models(ctx context.Context) ([]ai.DiscoveredModel, error) {
	models, err := d.list(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]ai.DiscoveredModel, 0, len(models))
	for _, m := range models {
		if m.ID == "" {
			continue
		}
		dr := newDraft(m.ID)
		dr.role(ai.RoleChat)
		c := dr.chat()
		c.ContextTokens = positive(m.MaxInputTokens)
		c.MaxOutputTokens = positive(m.MaxTokens)
		if caps := m.Capabilities; caps != nil {
			if caps.ImageInput != nil {
				images := caps.ImageInput.Supported
				c.Images = &images
				if images {
					dr.role(ai.RoleVision)
				}
			}
			if caps.StructuredOutputs != nil {
				c.StructuredOutput = str(catalog.TierPrompt)
				if caps.StructuredOutputs.Supported {
					c.StructuredOutput = str(catalog.TierJSONSchema)
				}
			}
			if r := anthropicReasoning(caps.Thinking != nil && caps.Thinking.Types["disabled"].Supported, caps.Effort); len(r) > 0 {
				c.Reasoning = r
			}
		}
		out = append(out, dr.model())
	}
	return out, nil
}

// --- ollama: /api/show for every model -------------------------------------------------------------

type ollamaDiscovery struct{ ep ai.Endpoint }

func (d ollamaDiscovery) Names(ctx context.Context) ([]string, error) {
	l, err := listModels(ctx, d.ep)
	return l.names(), err
}

func (d ollamaDiscovery) Models(ctx context.Context) ([]ai.DiscoveredModel, error) {
	l, err := listModels(ctx, d.ep)
	if err != nil {
		return nil, err
	}
	root := rootOf(d.ep)
	out := make([]ai.DiscoveredModel, 0, len(l.Data))
	for _, name := range l.names() {
		var show struct {
			ModelInfo    map[string]any `json:"model_info"`
			Capabilities []string       `json:"capabilities"`
		}
		if err := postJSON(ctx, root, "/api/show", map[string]any{"model": name}, &show); err != nil {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			out = append(out, ai.DiscoveredModel{Name: name}) // the listing still has it
			continue
		}
		dr := newDraft(name)
		embedding := slices.Contains(show.Capabilities, "embedding")
		if slices.Contains(show.Capabilities, "completion") {
			dr.role(ai.RoleChat)
		}
		if slices.Contains(show.Capabilities, "vision") {
			dr.role(ai.RoleVision)
			dr.chat().Images = yes()
		}
		if embedding {
			dr.role(ai.RoleEmbed)
		}
		arch, _ := show.ModelInfo["general.architecture"].(string)
		if arch != "" {
			window := positive(show.ModelInfo[arch+".context_length"])
			if embedding {
				dr.embed().MaxInputTokens = window
				dr.embed().Dimension = positive(show.ModelInfo[arch+".embedding_length"])
			} else if window != nil {
				dr.chat().ContextTokens = window
			}
		}
		out = append(out, dr.model())
	}
	return out, nil
}

// --- lmstudio: the native listing, matched by key ----------------------------------------------------

type lmStudioDiscovery struct{ ep ai.Endpoint }

func (d lmStudioDiscovery) Names(ctx context.Context) ([]string, error) {
	l, err := listModels(ctx, d.ep)
	return l.names(), err
}

func (d lmStudioDiscovery) Models(ctx context.Context) ([]ai.DiscoveredModel, error) {
	l, err := listModels(ctx, d.ep)
	if err != nil {
		return nil, err
	}
	names := l.names()
	var native struct {
		Models []struct {
			Type             string   `json:"type"`
			Key              string   `json:"key"`
			MaxContextLength *float64 `json:"max_context_length"`
			Capabilities     *struct {
				Vision bool `json:"vision"`
			} `json:"capabilities"`
			LoadedInstances []struct {
				Config struct {
					ContextLength *float64 `json:"context_length"`
				} `json:"config"`
			} `json:"loaded_instances"`
		} `json:"models"`
	}
	if err := getJSON(ctx, rootOf(d.ep), "/api/v1/models", &native); err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return namesOnly(names), nil
	}
	out := make([]ai.DiscoveredModel, 0, len(names))
	for _, name := range names {
		dr := newDraft(name)
		for _, m := range native.Models {
			if m.Key != name {
				continue
			}
			switch m.Type {
			case "llm":
				dr.role(ai.RoleChat)
				if m.Capabilities != nil && m.Capabilities.Vision {
					dr.role(ai.RoleVision)
					dr.chat().Images = yes()
				}
				window := positive(m.MaxContextLength)
				if len(m.LoadedInstances) > 0 {
					if loaded := positive(m.LoadedInstances[0].Config.ContextLength); loaded != nil {
						window = loaded
					}
				}
				if window != nil {
					dr.chat().ContextTokens = window
				}
			case "embedding":
				dr.role(ai.RoleEmbed)
				if n := positive(m.MaxContextLength); n != nil {
					dr.embed().MaxInputTokens = n
				}
			}
			break
		}
		out = append(out, dr.model())
	}
	return out, nil
}
