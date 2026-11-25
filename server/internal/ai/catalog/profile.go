// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package catalog

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
)

// Profile is what the server knows about one model (spec §9.2). Every field is optional: nil means
// "not known at this layer". Every field carries the same name in its json and yaml tags.
type Profile struct {
	Chat   *ChatProfile   `json:"chat,omitempty" yaml:"chat"`
	Embed  *EmbedProfile  `json:"embed,omitempty" yaml:"embed"`
	Rerank *RerankProfile `json:"rerank,omitempty" yaml:"rerank"`
	ASR    *ASRProfile    `json:"asr,omitempty" yaml:"asr"`
	Price  *Price         `json:"price,omitempty" yaml:"price"`
}

// ChatProfile is what is known about a chat or vision model.
type ChatProfile struct {
	ContextTokens    *int                      `json:"context_tokens,omitempty" yaml:"context_tokens"`
	MaxOutputTokens  *int                      `json:"max_output_tokens,omitempty" yaml:"max_output_tokens"`
	Images           *bool                     `json:"images,omitempty" yaml:"images"`
	MaxImages        *int                      `json:"max_images,omitempty" yaml:"max_images"`
	MaxImageEdge     *int                      `json:"max_image_edge,omitempty" yaml:"max_image_edge"`
	Audio            *bool                     `json:"audio,omitempty" yaml:"audio"`
	StructuredOutput *string                   `json:"structured_output,omitempty" yaml:"structured_output"` // json_schema | json_object | prompt
	Temperature      *bool                     `json:"temperature,omitempty" yaml:"temperature"`             // false: never send one
	Reasoning        map[string]map[string]any `json:"reasoning,omitempty" yaml:"reasoning"`                 // off|low|medium|high -> body fragment
}

// EmbedProfile is what is known about an embedding model.
type EmbedProfile struct {
	Dimension      *int  `json:"dimension,omitempty" yaml:"dimension"` // native
	MaxInputTokens *int  `json:"max_input_tokens,omitempty" yaml:"max_input_tokens"`
	MaxBatch       *int  `json:"max_batch,omitempty" yaml:"max_batch"`
	Matryoshka     *bool `json:"matryoshka,omitempty" yaml:"matryoshka"`
	MinDimension   *int  `json:"min_dimension,omitempty" yaml:"min_dimension"`
	// OutputDimension, set in the manual profile, is the size Embed returns: vectors are truncated
	// to it and normalised again (spec §9.8). nil means the native dimension.
	OutputDimension *int           `json:"output_dimension,omitempty" yaml:"output_dimension"`
	QueryFormat     *string        `json:"query_format,omitempty" yaml:"query_format"`       // placeholders {task} and {text}; default "{text}"
	DocumentFormat  *string        `json:"document_format,omitempty" yaml:"document_format"` // default "{text}"
	Task            *string        `json:"task,omitempty" yaml:"task"`                       // default DefaultEmbedTask
	QueryParams     map[string]any `json:"query_params,omitempty" yaml:"query_params"`       // extra request fields for queries
	DocumentParams  map[string]any `json:"document_params,omitempty" yaml:"document_params"`
}

// RerankProfile is what is known about a rerank model.
type RerankProfile struct {
	MaxDocs *int     `json:"max_docs,omitempty" yaml:"max_docs"`
	Cutoff  *float64 `json:"cutoff,omitempty" yaml:"cutoff"` // calibrated by the capability test (Task 17)
}

// ASRProfile is what is known about a transcription model.
type ASRProfile struct {
	MaxClipSeconds *int `json:"max_clip_seconds,omitempty" yaml:"max_clip_seconds"`
}

// Price in US dollars.
type Price struct {
	InputPerMTok   *float64 `json:"input_per_mtok,omitempty" yaml:"input_per_mtok"`
	OutputPerMTok  *float64 `json:"output_per_mtok,omitempty" yaml:"output_per_mtok"`
	AudioPerMinute *float64 `json:"audio_per_minute,omitempty" yaml:"audio_per_minute"`
	Per1KDocuments *float64 `json:"per_1k_documents,omitempty" yaml:"per_1k_documents"`
}

// Where a value of a profile came from, from the weakest to the strongest.
const (
	SourceCatalog   = "catalog"
	SourceDiscovery = "discovery"
	SourceProbe     = "probe"
	SourceManual    = "manual"
)

// Layer is one source's profile of a model.
type Layer struct {
	Source  string
	Profile Profile
}

// keyedPaths are the maps of a profile that merge key by key; every other field is one value.
var keyedPaths = map[string]bool{"chat.reasoning": true, "embed.query_params": true, "embed.document_params": true}

// Overlay lays the layers over each other in order (later wins: catalog, discovery, probe, manual) and
// reports where every value of the result came from, keyed by its dotted JSON path
// ("chat.context_tokens"). chat.reasoning, embed.query_params and embed.document_params merge key by
// key ("chat.reasoning.off").
func Overlay(layers ...Layer) (Profile, map[string]string) {
	leaves := map[string]flatLeaf{}
	sources := map[string]string{}
	for _, l := range layers {
		for _, lf := range flatten(l.Profile) {
			leaves[lf.path()] = lf
			sources[lf.path()] = l.Source
		}
	}
	tree := map[string]map[string]any{}
	for _, lf := range leaves {
		section := tree[lf.section]
		if section == nil {
			section = map[string]any{}
			tree[lf.section] = section
		}
		if lf.key == "" {
			section[lf.field] = lf.value
			continue
		}
		keyed, _ := section[lf.field].(map[string]any)
		if keyed == nil {
			keyed = map[string]any{}
			section[lf.field] = keyed
		}
		keyed[lf.key] = lf.value
	}
	var out Profile
	if raw, err := json.Marshal(tree); err == nil {
		_ = json.Unmarshal(raw, &out) // the tree came from Profiles, so it fits one
	}
	return out, sources
}

// flatLeaf is one value a profile sets: a field of a section, or one key of a keyed map.
type flatLeaf struct {
	section, field, key string
	value               any
}

func (lf flatLeaf) path() string {
	if lf.key == "" {
		return lf.section + "." + lf.field
	}
	return lf.section + "." + lf.field + "." + lf.key
}

// flatten lists the values a profile sets, through its JSON: one per field, or one per key of a
// keyed map. A null value sets nothing.
func flatten(p Profile) []flatLeaf {
	raw, err := json.Marshal(p)
	if err != nil {
		return nil
	}
	var tree map[string]map[string]any
	if err := json.Unmarshal(raw, &tree); err != nil {
		return nil
	}
	var out []flatLeaf
	for section, fields := range tree {
		for field, value := range fields {
			if keyed, ok := value.(map[string]any); ok && keyedPaths[section+"."+field] {
				for key, v := range keyed {
					if v != nil {
						out = append(out, flatLeaf{section, field, key, v})
					}
				}
				continue
			}
			if value != nil {
				out = append(out, flatLeaf{section, field, "", value})
			}
		}
	}
	return out
}

// DefaultEmbedTask is the {task} of a query format when the profile names none.
const DefaultEmbedTask = "Given a web search query, retrieve relevant passages that answer the query"

// Format applies QueryFormat (kind "query") or DocumentFormat (kind "document") to text in one pass:
// {task} becomes Task or DefaultEmbedTask, {text} becomes text, and nothing inside text is expanded.
func (e EmbedProfile) Format(kind, text string) string {
	format := "{text}"
	switch kind {
	case "query":
		format = deref(e.QueryFormat, format)
	case "document":
		format = deref(e.DocumentFormat, format)
	}
	return strings.NewReplacer("{task}", deref(e.Task, DefaultEmbedTask), "{text}", text).Replace(format)
}

// FormatVersion is "fmt-" plus the first 8 hex digits of the SHA-256 of the canonical JSON of the
// query format, document format, task and both param maps, with defaults filled in. It changes only
// when the formatting changes (contract §4.10, EmbedModel.FormatVersion).
func (e EmbedProfile) FormatVersion() string {
	canonical := struct {
		QueryFormat    string         `json:"query_format"`
		DocumentFormat string         `json:"document_format"`
		Task           string         `json:"task"`
		QueryParams    map[string]any `json:"query_params"`
		DocumentParams map[string]any `json:"document_params"`
	}{
		QueryFormat:    deref(e.QueryFormat, "{text}"),
		DocumentFormat: deref(e.DocumentFormat, "{text}"),
		Task:           deref(e.Task, DefaultEmbedTask),
		QueryParams:    nonNil(e.QueryParams),
		DocumentParams: nonNil(e.DocumentParams),
	}
	// encoding/json writes map keys in order, so the bytes are canonical.
	raw, err := json.Marshal(canonical)
	if err != nil {
		raw = []byte(fmt.Sprint(canonical))
	}
	sum := sha256.Sum256(raw)
	return "fmt-" + hex.EncodeToString(sum[:4])
}

func deref[T any](p *T, def T) T {
	if p == nil {
		return def
	}
	return *p
}

func nonNil(m map[string]any) map[string]any {
	if m == nil {
		return map[string]any{}
	}
	return m
}

// Validate checks what holds for any profile, a manual one included: known reasoning levels and
// structured output tiers, positive sizes, and formats that keep the text.
func (p Profile) Validate() error { return p.validate() }

// validate is Validate.
func (p Profile) validate() error {
	if c := p.Chat; c != nil {
		for _, level := range slices.Sorted(maps.Keys(c.Reasoning)) {
			if !slices.Contains(reasoningLevels, level) {
				return fmt.Errorf("chat.reasoning: unknown level %q (use %s)", level, strings.Join(reasoningLevels, ", "))
			}
		}
		if s := c.StructuredOutput; s != nil && *s != TierJSONSchema && *s != TierJSONObject && *s != TierPrompt {
			return fmt.Errorf("chat.structured_output %q is not one of %s, %s, %s", *s, TierJSONSchema, TierJSONObject, TierPrompt)
		}
	}
	if e := p.Embed; e != nil {
		if n := e.Dimension; n != nil && *n <= 0 {
			return errors.New("embed.dimension must be greater than zero")
		}
		if n := e.OutputDimension; n != nil && *n <= 0 {
			return errors.New("embed.output_dimension must be greater than zero")
		}
		if f := e.QueryFormat; f != nil && !strings.Contains(*f, "{text}") {
			return errors.New("embed.query_format must contain {text}")
		}
		if f := e.DocumentFormat; f != nil && !strings.Contains(*f, "{text}") {
			return errors.New("embed.document_format must contain {text}")
		}
	}
	if _, err := json.Marshal(p); err != nil {
		return errors.New("the profile cannot be written as JSON")
	}
	return nil
}

// clone copies every pointer and map of p.
func (p Profile) clone() Profile {
	if p.Chat != nil {
		c := *p.Chat
		c.ContextTokens, c.MaxOutputTokens = clonePtr(c.ContextTokens), clonePtr(c.MaxOutputTokens)
		c.Images, c.MaxImages, c.MaxImageEdge = clonePtr(c.Images), clonePtr(c.MaxImages), clonePtr(c.MaxImageEdge)
		c.Audio, c.StructuredOutput, c.Temperature = clonePtr(c.Audio), clonePtr(c.StructuredOutput), clonePtr(c.Temperature)
		if c.Reasoning != nil {
			r := make(map[string]map[string]any, len(c.Reasoning))
			for level, fragment := range c.Reasoning {
				r[level] = cloneMap(fragment)
			}
			c.Reasoning = r
		}
		p.Chat = &c
	}
	if p.Embed != nil {
		e := *p.Embed
		e.Dimension, e.MaxInputTokens, e.MaxBatch = clonePtr(e.Dimension), clonePtr(e.MaxInputTokens), clonePtr(e.MaxBatch)
		e.Matryoshka, e.MinDimension, e.OutputDimension = clonePtr(e.Matryoshka), clonePtr(e.MinDimension), clonePtr(e.OutputDimension)
		e.QueryFormat, e.DocumentFormat, e.Task = clonePtr(e.QueryFormat), clonePtr(e.DocumentFormat), clonePtr(e.Task)
		e.QueryParams, e.DocumentParams = cloneMap(e.QueryParams), cloneMap(e.DocumentParams)
		p.Embed = &e
	}
	if p.Rerank != nil {
		r := RerankProfile{MaxDocs: clonePtr(p.Rerank.MaxDocs), Cutoff: clonePtr(p.Rerank.Cutoff)}
		p.Rerank = &r
	}
	if p.ASR != nil {
		a := ASRProfile{MaxClipSeconds: clonePtr(p.ASR.MaxClipSeconds)}
		p.ASR = &a
	}
	if p.Price != nil {
		pr := Price{InputPerMTok: clonePtr(p.Price.InputPerMTok), OutputPerMTok: clonePtr(p.Price.OutputPerMTok),
			AudioPerMinute: clonePtr(p.Price.AudioPerMinute), Per1KDocuments: clonePtr(p.Price.Per1KDocuments)}
		p.Price = &pr
	}
	return p
}

func clonePtr[T any](p *T) *T {
	if p == nil {
		return nil
	}
	v := *p
	return &v
}
