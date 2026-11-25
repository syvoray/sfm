// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package catalog_test

import (
	"maps"
	"reflect"
	"regexp"
	"testing"

	"github.com/syvoray/sfm/server/internal/ai/catalog"
)

func ptr[T any](v T) *T { return &v }

func TestOverlayOrderAndSources(t *testing.T) {
	got, src := catalog.Overlay(
		catalog.Layer{Source: catalog.SourceCatalog, Profile: catalog.Profile{Embed: &catalog.EmbedProfile{
			Dimension: ptr(4096), QueryFormat: ptr("Instruct: {task}\nQuery:{text}"), Matryoshka: ptr(true)}}},
		catalog.Layer{Source: catalog.SourceDiscovery, Profile: catalog.Profile{
			Chat: &catalog.ChatProfile{ContextTokens: ptr(131072)}, Embed: &catalog.EmbedProfile{Dimension: ptr(4096)}}},
		catalog.Layer{Source: catalog.SourceProbe, Profile: catalog.Profile{
			Chat: &catalog.ChatProfile{ContextTokens: ptr(32768), StructuredOutput: ptr("json_schema")}}},
		catalog.Layer{Source: catalog.SourceManual, Profile: catalog.Profile{
			Chat:  &catalog.ChatProfile{Reasoning: map[string]map[string]any{"off": {"x": true}}},
			Embed: &catalog.EmbedProfile{QueryFormat: ptr("q: {text}")}}},
	)
	if *got.Chat.ContextTokens != 32768 || *got.Embed.Dimension != 4096 || *got.Embed.QueryFormat != "q: {text}" ||
		!*got.Embed.Matryoshka || got.Chat.Reasoning["off"]["x"] != true {
		t.Errorf("profile = %+v %+v", *got.Chat, *got.Embed)
	}
	want := map[string]string{
		"chat.context_tokens": "probe", "chat.structured_output": "probe", "chat.reasoning.off": "manual",
		"embed.dimension": "discovery", "embed.query_format": "manual", "embed.matryoshka": "catalog",
	}
	if !maps.Equal(src, want) {
		t.Errorf("sources = %v\nwant %v", src, want)
	}
}

func TestOverlayMergesReasoningKeyByKey(t *testing.T) {
	got, src := catalog.Overlay(
		catalog.Layer{Source: catalog.SourceDiscovery, Profile: catalog.Profile{Chat: &catalog.ChatProfile{
			Reasoning: map[string]map[string]any{"off": {"a": 1.0}, "low": {"b": 2.0}}}}},
		catalog.Layer{Source: catalog.SourceManual, Profile: catalog.Profile{Chat: &catalog.ChatProfile{
			Reasoning: map[string]map[string]any{"off": {"c": 3.0}}}}},
	)
	if !reflect.DeepEqual(got.Chat.Reasoning, map[string]map[string]any{"off": {"c": 3.0}, "low": {"b": 2.0}}) {
		t.Errorf("reasoning = %v", got.Chat.Reasoning)
	}
	if src["chat.reasoning.off"] != "manual" || src["chat.reasoning.low"] != "discovery" {
		t.Errorf("sources = %v", src)
	}
}

func TestEmbedFormat(t *testing.T) {
	qwen := catalog.EmbedProfile{QueryFormat: ptr("Instruct: {task}\nQuery:{text}")}
	if got := qwen.Format("query", "rent 2023"); got != "Instruct: Given a web search query, retrieve relevant passages that answer the query\nQuery:rent 2023" {
		t.Errorf("query = %q", got)
	}
	if got := qwen.Format("document", "rent 2023"); got != "rent 2023" {
		t.Errorf("document = %q", got)
	}
	qwen.Task = ptr("Find contracts")
	if got := qwen.Format("query", "x"); got != "Instruct: Find contracts\nQuery:x" {
		t.Errorf("custom task = %q", got)
	}
	if got := qwen.Format("query", "a {task} b {text}"); got != "Instruct: Find contracts\nQuery:a {task} b {text}" {
		t.Errorf("placeholders inside the text were expanded: %q", got)
	}
	nomic := catalog.EmbedProfile{QueryFormat: ptr("search_query: {text}"), DocumentFormat: ptr("search_document: {text}")}
	if nomic.Format("query", "x") != "search_query: x" || nomic.Format("document", "x") != "search_document: x" {
		t.Error("nomic prefixes")
	}
}

func TestFormatVersionChangesOnlyWithFormatting(t *testing.T) {
	a := catalog.EmbedProfile{Dimension: ptr(4096), QueryFormat: ptr("Instruct: {task}\nQuery:{text}")}
	if !regexp.MustCompile(`^fmt-[0-9a-f]{8}$`).MatchString(a.FormatVersion()) {
		t.Fatalf("version = %q", a.FormatVersion())
	}
	b := a
	b.Dimension = ptr(1024)
	b.MaxBatch = ptr(8)
	if b.FormatVersion() != a.FormatVersion() {
		t.Error("dimension and batch size are not formatting")
	}
	c := a
	c.QueryFormat = ptr("q: {text}")
	if c.FormatVersion() == a.FormatVersion() {
		t.Error("a new query format must change the version")
	}
	if (catalog.EmbedProfile{}).FormatVersion() != (catalog.EmbedProfile{QueryFormat: ptr("{text}"), DocumentFormat: ptr("{text}"),
		Task: ptr(catalog.DefaultEmbedTask)}).FormatVersion() {
		t.Error("unset values and their explicit defaults must give the same version")
	}
}

// nil means "not known at this layer", inside a keyed map too.
func TestOverlayIgnoresWhatALayerDoesNotKnow(t *testing.T) {
	got, src := catalog.Overlay(
		catalog.Layer{Source: catalog.SourceCatalog, Profile: catalog.Profile{Chat: &catalog.ChatProfile{
			Images: ptr(false), Reasoning: map[string]map[string]any{"off": {"a": 1.0}}}}},
		catalog.Layer{Source: catalog.SourceManual, Profile: catalog.Profile{Chat: &catalog.ChatProfile{
			Reasoning: map[string]map[string]any{"off": nil}}, Embed: &catalog.EmbedProfile{}}},
	)
	if got.Chat.Images == nil || *got.Chat.Images || got.Chat.Reasoning["off"]["a"] != 1.0 || got.Embed != nil {
		t.Errorf("profile = %+v, embed %+v", *got.Chat, got.Embed)
	}
	if !maps.Equal(src, map[string]string{"chat.images": "catalog", "chat.reasoning.off": "catalog"}) {
		t.Errorf("sources = %v", src)
	}
}

// An empty reasoning fragment survives the overlay, so a discovered "send nothing at this level"
// (a model without effort) overrides the preset's fragment.
func TestOverlayKeepsAnEmptyReasoningFragment(t *testing.T) {
	p, src := catalog.Overlay(
		catalog.Layer{Source: catalog.SourceCatalog, Profile: catalog.Profile{Chat: &catalog.ChatProfile{Reasoning: map[string]map[string]any{"low": {"effort": "low"}}}}},
		catalog.Layer{Source: catalog.SourceDiscovery, Profile: catalog.Profile{Chat: &catalog.ChatProfile{Reasoning: map[string]map[string]any{"low": {}}}}},
	)
	if p.Chat == nil || p.Chat.Reasoning["low"] == nil || len(p.Chat.Reasoning["low"]) != 0 || src["chat.reasoning.low"] != catalog.SourceDiscovery {
		t.Errorf("profile = %+v, sources %v", p.Chat, src)
	}
}
