// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package catalog

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"unicode"

	"go.yaml.in/yaml/v4"
)

// Family is a known model, matched by name whatever the provider calls it (spec §9.4).
type Family struct {
	Name    string   `yaml:"family"`
	Match   []string `yaml:"match"` // normalized name stems
	Roles   []string `yaml:"roles"`
	Profile Profile  `yaml:"profile"`
}

// NormalizeModelName lowercases, drops everything up to the last "/", turns runs of ':', '_', '@' and
// spaces into '-', collapses repeated '-' and trims '-' at both ends.
func NormalizeModelName(name string) string {
	s := strings.ToLower(name)
	if i := strings.LastIndexByte(s, '/'); i >= 0 {
		s = s[i+1:]
	}
	var b strings.Builder
	pending := false // a separator was seen since the last character written
	for _, r := range s {
		if r == ':' || r == '_' || r == '@' || r == '-' || unicode.IsSpace(r) {
			pending = true
			continue
		}
		if pending && b.Len() > 0 {
			b.WriteByte('-')
		}
		pending = false
		b.WriteRune(r)
	}
	return b.String()
}

// Match returns the family whose stem equals the normalized name or is a prefix of it followed by '-';
// the longest stem wins. The family is a copy the caller may change.
func (c *Catalog) Match(modelName string) (Family, bool) {
	name := NormalizeModelName(modelName)
	for end := len(name); end > 0; end = strings.LastIndexByte(name[:end], '-') {
		if i, ok := c.stems[name[:end]]; ok {
			return c.families[i].clone(), true
		}
	}
	return Family{}, false
}

// Families returns every known family, in the order of the files and of each file; each is a copy.
func (c *Catalog) Families() []Family {
	out := make([]Family, len(c.families))
	for i, f := range c.families {
		out[i] = f.clone()
	}
	return out
}

func (f Family) clone() Family {
	f.Match = slices.Clone(f.Match)
	f.Roles = slices.Clone(f.Roles)
	f.Profile = f.Profile.clone()
	return f
}

// addFamilies parses one file of models/ and adds its families to c.
func (c *Catalog) addFamilies(data []byte) error {
	var fams []Family
	if err := yaml.Load(data, &fams, yaml.WithKnownFields()); err != nil {
		return err
	}
	for _, f := range fams {
		if err := c.addFamily(f); err != nil {
			return err
		}
	}
	return nil
}

func (c *Catalog) addFamily(f Family) error {
	if strings.TrimSpace(f.Name) == "" {
		return errors.New("a family has no name")
	}
	if slices.ContainsFunc(c.families, func(g Family) bool { return g.Name == f.Name }) {
		return fmt.Errorf("family %q is listed twice", f.Name)
	}
	if len(f.Match) == 0 {
		return fmt.Errorf("family %s: match is empty, so no model name would ever find it", f.Name)
	}
	for _, stem := range f.Match {
		if stem == "" || NormalizeModelName(stem) != stem {
			return fmt.Errorf("family %s: stem %q is not normalized (it would be %q)", f.Name, stem, NormalizeModelName(stem))
		}
		if i, taken := c.stems[stem]; taken {
			return fmt.Errorf("family %s: stem %q is already in family %s", f.Name, stem, c.families[i].Name)
		}
	}
	for _, role := range f.Roles {
		if !slices.Contains(roleNames, role) {
			return fmt.Errorf("family %s: unknown role %q (use %s)", f.Name, role, strings.Join(roleNames, ", "))
		}
	}
	if e := f.Profile.Embed; e != nil && e.Dimension == nil {
		return fmt.Errorf("family %s: an embedding profile needs the native dimension", f.Name)
	}
	if err := f.Profile.validate(); err != nil {
		return fmt.Errorf("family %s: profile.%w", f.Name, err)
	}
	c.families = append(c.families, f)
	for _, stem := range f.Match {
		c.stems[stem] = len(c.families) - 1
	}
	return nil
}
