// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package catalog_test

import (
	"encoding/json"
	"maps"
	"reflect"
	"slices"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/syvoray/sfm/server/internal/ai/catalog"
)

func TestEmbeddedCatalogLoads(t *testing.T) {
	if n := len(catalog.Default().Presets()); n != 24 {
		t.Errorf("presets = %d, want 24", n)
	}
}

// The table of spec §9.4, with transcription on Ollama as corrected after the local AI kit plan:
// what each tier-1 preset presumes. "rerank-llm" is "via chat".
func TestTierOnePresetsMatchTheSpecTable(t *testing.T) {
	want := map[string]map[string]string{
		"openrouter": {"chat": "openai", "vision": "openai", "embed": "openai", "rerank": "rerank-http", "asr": "openai"},
		"openai":     {"chat": "openai", "vision": "openai", "embed": "openai", "rerank": "rerank-llm", "asr": "openai"},
		"anthropic":  {"chat": "anthropic", "vision": "anthropic", "rerank": "rerank-llm"},
		"vllm":       {"chat": "openai", "vision": "openai", "embed": "openai", "rerank": "rerank-http", "asr": "openai"},
		"llamacpp":   {"chat": "openai", "vision": "openai", "embed": "openai", "rerank": "rerank-http"},
		"ollama":     {"chat": "openai", "vision": "openai", "embed": "openai", "rerank": "rerank-llm", "asr": "openai"},
		"lmstudio":   {"chat": "openai", "vision": "openai", "embed": "openai", "rerank": "rerank-llm"},
	}
	for id, roles := range want {
		p, ok := catalog.Default().Preset(id)
		if !ok {
			t.Errorf("preset %s is missing", id)
			continue
		}
		if p.Tier != 1 || !maps.Equal(p.Roles, roles) {
			t.Errorf("%s: tier %d, roles %v; want tier 1, roles %v", id, p.Tier, p.Roles, roles)
		}
	}
}

func TestTierTwoAndGenericPresets(t *testing.T) {
	var tier2, generic []string
	for _, p := range catalog.Default().Presets() {
		switch p.Tier {
		case 2:
			tier2 = append(tier2, p.ID)
		case 0:
			generic = append(generic, p.ID)
			if p.BaseURL != "" {
				t.Errorf("generic preset %s has a base URL", p.ID)
			}
		}
	}
	slices.Sort(tier2)
	wantTier2 := []string{"cohere", "deepinfra", "deepseek", "fireworks", "gemini", "groq", "infinity",
		"jina", "localai", "mistral", "tei", "together", "voyage", "whispercpp", "xai"}
	if !slices.Equal(tier2, wantTier2) {
		t.Errorf("tier 2 = %v\nwant %v", tier2, wantTier2)
	}
	if !slices.Equal(generic, []string{"openai-compatible", "rerank-http"}) {
		t.Errorf("generic = %v", generic)
	}
}

func TestPresetsAreOrderedByTier(t *testing.T) {
	rank := map[int]int{1: 0, 2: 1, 0: 2}
	ps := catalog.Default().Presets()
	for i := 1; i < len(ps); i++ {
		a, b := ps[i-1], ps[i]
		if rank[a.Tier] > rank[b.Tier] || (a.Tier == b.Tier && a.Name > b.Name) {
			t.Errorf("%s (tier %d) comes before %s (tier %d)", a.ID, a.Tier, b.ID, b.Tier)
		}
	}
}

// Spec §9.7: cloud presets ship with the most private option the provider offers.
func TestCloudPresetsAreHTTPSAndPrivate(t *testing.T) {
	for _, p := range catalog.Default().Presets() {
		if p.Kind == "cloud" && !strings.HasPrefix(p.BaseURL, "https://") {
			t.Errorf("%s: cloud preset over %q", p.ID, p.BaseURL)
		}
	}
	or, _ := catalog.Default().Preset("openrouter")
	provider, _ := or.Settings.Chat.ExtraBody["provider"].(map[string]any)
	if provider["data_collection"] != "deny" {
		t.Errorf("openrouter chat extra_body = %v, want provider.data_collection deny", or.Settings.Chat.ExtraBody)
	}
	oa, _ := catalog.Default().Preset("openai")
	if oa.Settings.Chat.ExtraBody["store"] != false {
		t.Errorf("openai chat extra_body = %v, want store false", oa.Settings.Chat.ExtraBody)
	}
}

const validPreset = `id: acme
name: Acme AI
tier: 2
kind: cloud
base_url: https://api.acme.example/v1
auth: bearer
roles: { chat: openai, rerank: rerank-llm }
discovery: openai
`

func TestAddingAPresetNeedsNoCode(t *testing.T) {
	c, err := catalog.Load(fstest.MapFS{"presets/acme.yaml": {Data: []byte(validPreset)}})
	if err != nil {
		t.Fatal(err)
	}
	p, ok := c.Preset("acme")
	if !ok || p.Name != "Acme AI" || p.Roles["rerank"] != "rerank-llm" {
		t.Errorf("preset = %+v, %v", p, ok)
	}
}

func TestLoadRejectsInvalidPresets(t *testing.T) {
	cases := []struct{ name, file, data, wantErr string }{
		{"unknown field", "acme.yaml", validPreset + "base_ulr: x\n", "base_ulr"},
		{"id differs from file name", "other.yaml", validPreset, "other.yaml"},
		{"unknown adapter", "acme.yaml", strings.Replace(validPreset, "chat: openai", "chat: gemini", 1), "gemini"},
		{"adapter on the wrong role", "acme.yaml", strings.Replace(validPreset, "chat: openai", "chat: rerank-http", 1), "rerank-http"},
		{"rerank via chat without chat", "acme.yaml", strings.Replace(validPreset, "chat: openai, ", "", 1), "rerank-llm"},
		{"cloud over http", "acme.yaml", strings.Replace(validPreset, "https://", "http://", 1), "https"},
		{"header auth without header", "acme.yaml", strings.Replace(validPreset, "auth: bearer", "auth: header", 1), "auth_header"},
		{"unknown reasoning level", "acme.yaml", validPreset + "settings:\n  chat:\n    reasoning:\n      max: {}\n", "max"},
		{"unknown discovery", "acme.yaml", strings.Replace(validPreset, "discovery: openai", "discovery: magic", 1), "magic"},
		{"on demand without timeout", "acme.yaml", validPreset + "load_on_demand: true\n", "cold_start_seconds"},
		{"relative health path", "acme.yaml", validPreset + "settings:\n  health: { path: models }\n", "health"},
		{"listing health without discovery", "acme.yaml", strings.Replace(validPreset, "discovery: openai", "discovery: none", 1) +
			"settings:\n  health: { path: /models, lists: true }\n", "lists"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := catalog.Load(fstest.MapFS{"presets/" + tc.file: {Data: []byte(tc.data)}})
			if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Errorf("err = %v, want one mentioning %q", err, tc.wantErr)
			}
		})
	}
}

func TestHealthSettings(t *testing.T) {
	cases := map[string]catalog.HealthSettings{
		"vllm":        {Path: "/models", Lists: true},
		"openrouter":  {Path: "/key"},
		"anthropic":   {Path: "/v1/models?limit=1"},
		"whispercpp":  {Path: "/health"},
		"tei":         {Path: "/health"},
		"rerank-http": {},
	}
	for id, want := range cases {
		p, _ := catalog.Default().Preset(id)
		if p.Settings.Health != want {
			t.Errorf("%s: health = %+v, want %+v", id, p.Settings.Health, want)
		}
	}
	vllm, _ := catalog.Default().Preset("vllm")
	got, err := vllm.Settings.Merge(json.RawMessage(`{"health":{"path":"/health","root":true,"lists":false}}`))
	if err != nil || got.Health != (catalog.HealthSettings{Path: "/health", Root: true}) {
		t.Errorf("a connection overrides the health check: %+v, %v", got.Health, err)
	}
}

func TestMergeOverridesOnlyWhatIsGiven(t *testing.T) {
	base, _ := catalog.Default().Preset("vllm")
	got, err := base.Settings.Merge(json.RawMessage(`{"rerank":{"path":"/v2/rerank"},"chat":{"reasoning":{"off":null}}}`))
	if err != nil {
		t.Fatal(err)
	}
	if got.Rerank.Path != "/v2/rerank" {
		t.Errorf("rerank.path = %q", got.Rerank.Path)
	}
	if _, ok := got.Chat.Reasoning["off"]; ok {
		t.Error("a null must remove the key")
	}
	if _, ok := got.Chat.Reasoning["low"]; !ok {
		t.Error("keys not mentioned must stay")
	}
	if base.Settings.Rerank.Path == "/v2/rerank" {
		t.Error("Merge changed the preset")
	}
	if _, err := base.Settings.Merge(json.RawMessage(`{"rerank":{"pth":"/x"}}`)); err == nil {
		t.Error("an unknown option must be an error")
	}
	if same, err := base.Settings.Merge(nil); err != nil || !reflect.DeepEqual(same, base.Settings) {
		t.Errorf("empty options: %v, %v", same, err)
	}
}

// The catalog is shared by the whole process: what Preset and Presets return are copies.
func TestPresetIsACopy(t *testing.T) {
	or, _ := catalog.Default().Preset("openrouter")
	or.Roles["chat"] = "anthropic"
	or.Settings.Chat.ExtraBody["provider"].(map[string]any)["data_collection"] = "allow"
	or.Settings.Chat.Reasoning["low"]["reasoning"].(map[string]any)["effort"] = "high"
	ps := catalog.Default().Presets()
	ps[0].Roles["chat"] = "x"
	again, _ := catalog.Default().Preset("openrouter")
	if again.Roles["chat"] != "openai" {
		t.Errorf("roles changed: %v", again.Roles)
	}
	if again.Settings.Chat.ExtraBody["provider"].(map[string]any)["data_collection"] != "deny" {
		t.Errorf("extra_body changed: %v", again.Settings.Chat.ExtraBody)
	}
	if again.Settings.Chat.Reasoning["low"]["reasoning"].(map[string]any)["effort"] != "low" {
		t.Errorf("reasoning changed: %v", again.Settings.Chat.Reasoning)
	}
	if first := catalog.Default().Presets()[0]; first.Roles["chat"] == "x" {
		t.Errorf("Presets returned the catalog's own maps: %v", first.Roles)
	}
}

func TestMergeRejectsWhatAPresetFileCouldNotSay(t *testing.T) {
	base, _ := catalog.Default().Preset("vllm")
	for _, options := range []string{
		`{"chat":{"structured_output":"xml"}}`,
		`{"chat":{"reasoning":{"max":{}}}}`,
		`{"asr":{"body":"xml"}}`,
		`{"health":{"path":"health"}}`,
		`{"chat":{"max_tokens":"many"}}`,
		`{"bogus":null}`,
		`[1]`,
		`"chat"`,
	} {
		if _, err := base.Settings.Merge(json.RawMessage(options)); err == nil {
			t.Errorf("%s: want an error", options)
		}
	}
}

func TestMergeKeepsNoNullInsideANewObject(t *testing.T) {
	base, _ := catalog.Default().Preset("vllm")
	got, err := base.Settings.Merge(json.RawMessage(`{"embed":{"extra_body":{"dimensions":null,"truncate":"END"}}}`))
	if err != nil {
		t.Fatal(err)
	}
	if !maps.Equal(got.Embed.ExtraBody, map[string]any{"truncate": "END"}) {
		t.Errorf("embed.extra_body = %v, want only truncate", got.Embed.ExtraBody)
	}
}

func TestLoadWithoutPresetsDirectory(t *testing.T) {
	c, err := catalog.Load(fstest.MapFS{})
	if err != nil || len(c.Presets()) != 0 {
		t.Errorf("empty fs: %v presets, err %v", c.Presets(), err)
	}
}

func TestLoadRejectsSettingsThatCannotBeJSON(t *testing.T) {
	_, err := catalog.Load(fstest.MapFS{"presets/acme.yaml": {Data: []byte(validPreset +
		"settings:\n  chat:\n    extra_body: { a: { true: x } }\n")}})
	if err == nil || !strings.Contains(err.Error(), "presets/acme.yaml") || !strings.Contains(err.Error(), "JSON") {
		t.Errorf("err = %v, want one naming the file and JSON", err)
	}
}
