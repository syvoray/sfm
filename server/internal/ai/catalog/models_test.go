// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package catalog_test

import (
	"slices"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/syvoray/sfm/server/internal/ai/catalog"
)

func TestNormalizeModelName(t *testing.T) {
	cases := map[string]string{
		"Qwen/Qwen3-Embedding-8B":                   "qwen3-embedding-8b",
		"qwen3-embedding:8b":                        "qwen3-embedding-8b",
		"dengcao/Qwen3-Embedding-8B:Q4_K_M":         "qwen3-embedding-8b-q4-k-m",
		"hf.co/Qwen/Qwen3-Embedding-0.6B-GGUF:Q8_0": "qwen3-embedding-0.6b-gguf-q8-0",
		"nomic-embed-text:latest":                   "nomic-embed-text-latest",
		"Qwen/Qwen3.8-27B":                          "qwen3.8-27b",
		" My Model@v1 ":                             "my-model-v1",
	}
	for in, want := range cases {
		if got := catalog.NormalizeModelName(in); got != want {
			t.Errorf("NormalizeModelName(%q) = %q, want %q", in, got, want)
		}
	}
}

// Spec §9.4: the same model on vLLM, Ollama and OpenRouter gets the same profile.
func TestMatchFindsTheSameFamilyAcrossProviders(t *testing.T) {
	for _, n := range []string{"Qwen/Qwen3-Embedding-8B", "qwen3-embedding:8b", "qwen/qwen3-embedding-8b",
		"dengcao/Qwen3-Embedding-8B:Q4_K_M", "Qwen3-Embedding-8B-GGUF"} {
		f, ok := catalog.Default().Match(n)
		if !ok || f.Name != "qwen3-embedding-8b" {
			t.Errorf("Match(%q) = %q, %v", n, f.Name, ok)
		}
	}
	f, _ := catalog.Default().Match("qwen3-embedding:8b")
	if *f.Profile.Embed.Dimension != 4096 || *f.Profile.Embed.QueryFormat != "Instruct: {task}\nQuery:{text}" ||
		!slices.Equal(f.Roles, []string{"embed"}) {
		t.Errorf("profile = %+v roles %v", *f.Profile.Embed, f.Roles)
	}
	for _, n := range []string{"Qwen3-Embedding-80B", "text-embedding-3-largest", "my-model"} {
		if f, ok := catalog.Default().Match(n); ok {
			t.Errorf("Match(%q) = %q, want no match", n, f.Name)
		}
	}
}

func TestLongestStemWins(t *testing.T) {
	if f, _ := catalog.Default().Match("nomic-embed-text-v2-moe"); f.Name != "nomic-embed-text-v2" {
		t.Errorf("v2 matched %q", f.Name)
	}
	f, ok := catalog.Default().Match("nomic-embed-text:latest")
	if !ok || f.Name != "nomic-embed-text" || *f.Profile.Embed.Dimension != 768 {
		t.Errorf("v1.5 = %+v, %v", f, ok)
	}
}

func TestEveryFamilyIsValid(t *testing.T) {
	roles := map[string]bool{"chat": true, "vision": true, "asr": true, "embed": true, "rerank": true}
	fams := catalog.Default().Families()
	if len(fams) < 15 {
		t.Fatalf("only %d families", len(fams))
	}
	for _, f := range fams {
		for _, r := range f.Roles {
			if !roles[r] {
				t.Errorf("%s: role %q", f.Name, r)
			}
		}
		if e := f.Profile.Embed; e != nil && (e.Dimension == nil || *e.Dimension <= 0) {
			t.Errorf("%s: embedding family without a dimension", f.Name)
		}
	}
}

func TestLoadRejectsAStemUsedTwice(t *testing.T) {
	_, err := catalog.Load(fstest.MapFS{"models/a.yaml": {Data: []byte(
		"- { family: a, match: [same-stem], roles: [embed] }\n- { family: b, match: [same-stem], roles: [embed] }\n")}})
	if err == nil || !strings.Contains(err.Error(), "same-stem") {
		t.Errorf("err = %v", err)
	}
}

func TestLoadRejectsInvalidFamilies(t *testing.T) {
	cases := []struct{ name, data, wantErr string }{
		{"no name", "- { match: [a], roles: [embed] }\n", "no name"},
		{"name twice", "- { family: a, match: [a], roles: [chat] }\n- { family: a, match: [b], roles: [chat] }\n", "twice"},
		{"stem not normalized", "- { family: a, match: [Qwen/A], roles: [chat] }\n", "Qwen/A"},
		{"no stem", "- { family: a, match: [], roles: [chat] }\n", "match is empty"},
		{"unknown role", "- { family: a, match: [a], roles: [vision, sing] }\n", "sing"},
		{"embedding without dimension", "- { family: a, match: [a], roles: [embed], profile: { embed: { max_batch: 8 } } }\n", "dimension"},
		{"embedding with zero dimension", "- { family: a, match: [a], roles: [embed], profile: { embed: { dimension: 0 } } }\n", "dimension"},
		{"format without the text", "- { family: a, match: [a], roles: [embed], profile: { embed: { dimension: 8, query_format: \"q: {task}\" } } }\n", "{text}"},
		{"unknown reasoning level", "- { family: a, match: [a], roles: [chat], profile: { chat: { reasoning: { max: {} } } } }\n", "max"},
		{"unknown profile field", "- { family: a, match: [a], roles: [chat], profile: { chat: { context: 8 } } }\n", "context"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := catalog.Load(fstest.MapFS{"models/a.yaml": {Data: []byte(tc.data)}})
			if err == nil || !strings.Contains(err.Error(), tc.wantErr) || !strings.Contains(err.Error(), "models/a.yaml") {
				t.Errorf("err = %v, want one naming models/a.yaml and mentioning %q", err, tc.wantErr)
			}
		})
	}
}

// The catalog is shared by the whole process: what Match and Families return are copies.
func TestFamilyIsACopy(t *testing.T) {
	f, _ := catalog.Default().Match("qwen3-embedding:8b")
	*f.Profile.Embed.Dimension = 1
	*f.Profile.Embed.QueryFormat = "x {text}"
	f.Roles[0] = "chat"
	catalog.Default().Families()[0].Match[0] = "x"
	again, _ := catalog.Default().Match("qwen3-embedding:8b")
	if *again.Profile.Embed.Dimension != 4096 || *again.Profile.Embed.QueryFormat != "Instruct: {task}\nQuery:{text}" ||
		again.Roles[0] != "embed" {
		t.Errorf("the catalog changed: %+v roles %v", *again.Profile.Embed, again.Roles)
	}
	if first := catalog.Default().Families()[0]; first.Match[0] == "x" {
		t.Errorf("Families returned the catalog's own slices: %v", first.Match)
	}
}
