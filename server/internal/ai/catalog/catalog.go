// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

// Package catalog holds what SFM knows about AI providers and models as data files embedded in the
// binary: the presets (one YAML file per provider or server) and the known model families. Adding a
// provider or a model is adding a file or a list entry. The package must not import package ai: ai
// imports catalog.
package catalog

import (
	"cmp"
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"net/url"
	"path"
	"regexp"
	"slices"
	"strings"
	"sync"

	"go.yaml.in/yaml/v4"
)

// The protocol adapters a preset can map a role to.
const (
	AdapterOpenAI     = "openai"
	AdapterAnthropic  = "anthropic"
	AdapterRerankHTTP = "rerank-http"
	AdapterRerankLLM  = "rerank-llm"
	AdapterASRChat    = "asr-chat"
)

// adapterRoles is what each adapter can serve.
var adapterRoles = map[string][]string{
	AdapterOpenAI:     {"chat", "vision", "embed", "asr"},
	AdapterAnthropic:  {"chat", "vision"},
	AdapterRerankHTTP: {"rerank"},
	AdapterRerankLLM:  {"rerank"},
	AdapterASRChat:    {"asr"},
}

// roleNames are the five AI roles, as package ai names them.
var roleNames = []string{"chat", "vision", "embed", "rerank", "asr"}

// AdapterServes reports whether adapter can serve role: openai serves chat, vision, embed and asr;
// anthropic serves chat and vision; rerank-http and rerank-llm serve rerank; asr-chat serves asr.
func AdapterServes(adapter, role string) bool {
	return slices.Contains(adapterRoles[adapter], role)
}

// Discovery methods: protocol variants a preset chooses, never preset names.
const (
	DiscoveryNone       = "none"
	DiscoveryOpenAI     = "openai"
	DiscoveryVLLM       = "vllm"
	DiscoveryLlamaCpp   = "llamacpp"
	DiscoveryOpenRouter = "openrouter"
	DiscoveryAnthropic  = "anthropic"
	DiscoveryOllama     = "ollama"
	DiscoveryLMStudio   = "lmstudio"
)

var discoveryMethods = []string{DiscoveryNone, DiscoveryOpenAI, DiscoveryVLLM, DiscoveryLlamaCpp,
	DiscoveryOpenRouter, DiscoveryAnthropic, DiscoveryOllama, DiscoveryLMStudio}

// Structured output tiers, spec §9.8, most reliable first.
const (
	TierJSONSchema = "json_schema"
	TierJSONObject = "json_object"
	TierPrompt     = "prompt"
)

// Preset is one file of presets/: how to reach a provider or server and what it serves.
type Preset struct {
	ID          string            `yaml:"id" json:"id"`
	Name        string            `yaml:"name" json:"name"`
	Tier        int               `yaml:"tier" json:"tier"`         // 1, 2, or 0 for the generic presets
	Kind        string            `yaml:"kind" json:"kind"`         // cloud | local (a hint; the address decides)
	BaseURL     string            `yaml:"base_url" json:"base_url"` // "" when the admin must type it
	Auth        string            `yaml:"auth" json:"auth"`         // none | bearer | header
	AuthHeader  string            `yaml:"auth_header" json:"auth_header,omitempty"`
	Headers     map[string]string `yaml:"headers" json:"headers,omitempty"` // fixed, sent on every request
	PrivacyNote string            `yaml:"privacy_note" json:"privacy_note,omitempty"`
	Notes       string            `yaml:"notes" json:"notes,omitempty"`
	Roles       map[string]string `yaml:"roles" json:"roles"` // role -> adapter
	Discovery   string            `yaml:"discovery" json:"discovery"`
	// ListSeconds: when the health path is not the model listing, list the models this often to notice
	// one that left (0 = never; the capability test and failing calls are what tell then).
	ListSeconds      int      `yaml:"list_seconds" json:"list_seconds,omitempty"`
	LoadOnDemand     bool     `yaml:"load_on_demand" json:"load_on_demand"`
	ColdStartSeconds int      `yaml:"cold_start_seconds" json:"cold_start_seconds,omitempty"`
	Settings         Settings `yaml:"settings" json:"settings"`
}

// Catalog is a validated set of presets and model families.
type Catalog struct {
	presets  []Preset // display order
	byID     map[string]int
	families []Family       // in the order of the files and of each file
	stems    map[string]int // stem -> index in families
}

// idPattern is what a preset id, and so its file name, looks like.
var idPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9-]*$`)

// Load reads presets/*.yaml and models/*.yaml (each a list of families) from fsys and validates every
// file; the error names the file. A missing directory holds nothing.
func Load(fsys fs.FS) (*Catalog, error) {
	c := &Catalog{byID: map[string]int{}, stems: map[string]int{}}
	err := eachYAML(fsys, "presets", func(name string, data []byte) error {
		p, err := parsePreset(strings.TrimSuffix(name, ".yaml"), data)
		if err == nil {
			c.presets = append(c.presets, p)
		}
		return err
	})
	if err != nil {
		return nil, err
	}
	if err := eachYAML(fsys, "models", func(_ string, data []byte) error { return c.addFamilies(data) }); err != nil {
		return nil, err
	}
	tierRank := map[int]int{1: 0, 2: 1, 0: 2}
	slices.SortFunc(c.presets, func(a, b Preset) int {
		return cmp.Or(cmp.Compare(tierRank[a.Tier], tierRank[b.Tier]), cmp.Compare(a.Name, b.Name),
			cmp.Compare(a.ID, b.ID))
	})
	for i, p := range c.presets {
		c.byID[p.ID] = i
	}
	return c, nil
}

// eachYAML calls fn with the name and contents of every .yaml file of dir, in name order; an error
// is returned naming the file.
func eachYAML(fsys fs.FS, dir string, fn func(name string, data []byte) error) error {
	entries, err := fs.ReadDir(fsys, dir)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("catalog: %w", err)
	}
	for _, e := range entries {
		if e.IsDir() || path.Ext(e.Name()) != ".yaml" {
			continue
		}
		file := dir + "/" + e.Name()
		data, err := fs.ReadFile(fsys, file)
		if err != nil {
			return fmt.Errorf("catalog: %w", err)
		}
		if err := fn(e.Name(), data); err != nil {
			return fmt.Errorf("catalog: %s: %w", file, err)
		}
	}
	return nil
}

func parsePreset(stem string, data []byte) (Preset, error) {
	var p Preset
	if err := yaml.Load(data, &p, yaml.WithKnownFields()); err != nil {
		return Preset{}, err
	}
	if err := p.validate(stem); err != nil {
		return Preset{}, err
	}
	return p, nil
}

func (p Preset) validate(stem string) error {
	if p.ID != stem {
		return fmt.Errorf("id %q differs from the file name", p.ID)
	}
	if !idPattern.MatchString(p.ID) {
		return fmt.Errorf("id %q must match %s", p.ID, idPattern)
	}
	if strings.TrimSpace(p.Name) == "" {
		return errors.New("name is empty")
	}
	if p.Tier < 0 || p.Tier > 2 {
		return fmt.Errorf("tier %d is not 0, 1 or 2", p.Tier)
	}
	if p.Kind != "cloud" && p.Kind != "local" {
		return fmt.Errorf("kind %q is not cloud or local", p.Kind)
	}
	switch p.Auth {
	case "none", "bearer":
	case "header":
		if p.AuthHeader == "" {
			return errors.New("auth header needs auth_header, the name of the header that carries the key")
		}
	default:
		return fmt.Errorf("auth %q is not none, bearer or header", p.Auth)
	}
	if err := p.validateBaseURL(); err != nil {
		return err
	}
	if err := p.validateRoles(); err != nil {
		return err
	}
	if !slices.Contains(discoveryMethods, p.Discovery) {
		return fmt.Errorf("discovery %q is not one of %s", p.Discovery, strings.Join(discoveryMethods, ", "))
	}
	if err := p.Settings.validate(); err != nil {
		return err
	}
	if p.Settings.Health.Lists && p.Discovery == DiscoveryNone {
		return errors.New("settings.health.lists needs a discovery method other than none")
	}
	if p.LoadOnDemand && p.ColdStartSeconds <= 0 {
		return errors.New("load_on_demand needs cold_start_seconds greater than zero")
	}
	return nil
}

func (p Preset) validateBaseURL() error {
	if p.BaseURL == "" {
		if p.Tier != 0 {
			return errors.New("base_url is empty; only a generic preset (tier 0) leaves it to the admin")
		}
		return nil
	}
	u, err := url.Parse(p.BaseURL)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return errors.New("base_url must be an http or https URL with a host")
	}
	if p.Kind == "cloud" && u.Scheme != "https" {
		return errors.New("base_url: a cloud preset must use https")
	}
	return nil
}

func (p Preset) validateRoles() error {
	if len(p.Roles) == 0 {
		return errors.New("roles is empty")
	}
	for _, role := range slices.Sorted(maps.Keys(p.Roles)) {
		adapter := p.Roles[role]
		if !slices.Contains(roleNames, role) {
			return fmt.Errorf("roles: unknown role %q (use %s)", role, strings.Join(roleNames, ", "))
		}
		if _, known := adapterRoles[adapter]; !known {
			return fmt.Errorf("roles.%s: unknown adapter %q", role, adapter)
		}
		if !AdapterServes(adapter, role) {
			return fmt.Errorf("roles.%s: adapter %s cannot serve %s", role, adapter, role)
		}
		if (adapter == AdapterRerankLLM || adapter == AdapterASRChat) && p.Roles["chat"] == "" {
			return fmt.Errorf("roles.%s: %s works through chat, and the preset has no chat role", role, adapter)
		}
	}
	return nil
}

//go:embed presets/*.yaml models/*.yaml
var embedded embed.FS

var defaultCatalog = sync.OnceValue(func() *Catalog {
	c, err := Load(embedded)
	if err != nil {
		panic(err)
	}
	return c
})

// Default is the catalog embedded in the binary. It panics on an invalid embedded file, which the
// tests of this package rule out.
func Default() *Catalog { return defaultCatalog() }

// Presets: tier 1, then tier 2, then the generic tier 0; by name inside a tier. Each is a copy the
// caller may change.
func (c *Catalog) Presets() []Preset {
	out := make([]Preset, len(c.presets))
	for i, p := range c.presets {
		out[i] = p.clone()
	}
	return out
}

// Preset returns a copy of the preset with that id.
func (c *Catalog) Preset(id string) (Preset, bool) {
	i, ok := c.byID[id]
	if !ok {
		return Preset{}, false
	}
	return c.presets[i].clone(), true
}

// clone copies p deeply enough that changing the copy's maps and slices leaves the catalog alone.
func (p Preset) clone() Preset {
	p.Headers = maps.Clone(p.Headers)
	p.Roles = maps.Clone(p.Roles)
	p.Settings = p.Settings.clone()
	return p
}
