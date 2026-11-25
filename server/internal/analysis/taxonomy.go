// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package analysis

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"

	"github.com/syvoray/sfm/server/internal/apperr"
)

type Category struct {
	Key         string `json:"key"`
	Label       string `json:"label"`
	Description string `json:"description,omitempty"`
}

// DefaultTaxonomy is the spec §10 list, in this order. The descriptions go to the model; the apps
// translate the labels by key.
func DefaultTaxonomy() []Category {
	return []Category{
		{"finance", "Finance", "Money: bank statements, invoices, receipts, bills, taxes, insurance, investments."},
		{"legal", "Legal", "Contracts, agreements, deeds, court and notary papers, terms and policies."},
		{"identity", "Identity", "Identification: ID cards, passports, driving licences, birth and marriage certificates."},
		{"work", "Work", "Employment and professional work: projects, meetings, reports, résumés, payslips."},
		{"education", "Education", "Courses, classes, school and university material, diplomas, study notes."},
		{"health", "Health", "Medical records, exams, prescriptions, health insurance, fitness."},
		{"home", "Home", "The household: property, rent, utilities, appliances and their manuals, repairs."},
		{"travel", "Travel", "Trips: tickets, bookings, itineraries, visas, travel plans and photos."},
		{"personal", "Personal", "Private life: letters, diaries, family matters, personal photos and memories."},
		{"media", "Media", "Music, films, podcasts, books and other creative or entertainment content."},
		{"tech", "Technology", "Software, source code, technical documentation, configuration, devices."},
		{"reference", "Reference", "Guides, recipes, articles and other material kept for reference."},
		{"other", "Other", "Anything that fits none of the categories above."},
	}
}

// taxonomyKey is the settings key that holds the taxonomy, a JSON array of categories.
const taxonomyKey = "taxonomy"

// Taxonomy returns the stored taxonomy (settings key "taxonomy", a JSON array) or the default, in
// display order. Contract §4.11: the query understanding of P06 reads it, so this signature and
// Category.Key do not change.
func (s *Store) Taxonomy(ctx context.Context) ([]Category, error) {
	raw, err := s.st.Queries().GetSetting(ctx, taxonomyKey)
	if errors.Is(err, pgx.ErrNoRows) {
		return DefaultTaxonomy(), nil
	}
	if err != nil {
		return nil, fmt.Errorf("analysis: read the taxonomy: %w", err)
	}
	var cats []Category
	if err := json.Unmarshal(raw, &cats); err != nil {
		return nil, fmt.Errorf("analysis: stored taxonomy: %w", err)
	}
	return cats, nil
}

// ReplaceTaxonomy validates and stores cats, with labels and descriptions trimmed, and returns what
// it stored; existing analyses keep the keys they have.
func (s *Store) ReplaceTaxonomy(ctx context.Context, cats []Category) ([]Category, error) {
	clean := make([]Category, len(cats))
	for i, c := range cats {
		clean[i] = Category{Key: c.Key, Label: strings.TrimSpace(strings.ReplaceAll(c.Label, "\x00", "")),
			Description: strings.TrimSpace(strings.ReplaceAll(c.Description, "\x00", ""))}
	}
	if err := ValidateTaxonomy(clean); err != nil {
		return nil, err
	}
	raw, err := json.Marshal(clean)
	if err != nil {
		return nil, fmt.Errorf("analysis: encode the taxonomy: %w", err)
	}
	if err := s.st.Queries().UpsertTaxonomy(ctx, raw); err != nil {
		return nil, fmt.Errorf("analysis: store the taxonomy: %w", err)
	}
	return clean, nil
}

// Limits of a taxonomy.
const (
	maxCategories  = 40
	maxLabel       = 60
	maxDescription = 200
)

var categoryKey = regexp.MustCompile(`^[a-z][a-z0-9_]{0,31}$`)

// ValidateTaxonomy: 1 to 40 categories; unique keys matching ^[a-z][a-z0-9_]{0,31}$; labels of
// 1 to 60 runes; descriptions up to 200 runes. Otherwise apperr.Invalid "invalid_taxonomy".
// Surrounding space does not count.
func ValidateTaxonomy(cats []Category) error {
	bad := func(format string, args ...any) error {
		return apperr.New(apperr.Invalid, "invalid_taxonomy", fmt.Sprintf(format, args...))
	}
	if len(cats) == 0 || len(cats) > maxCategories {
		return bad("a taxonomy has 1 to %d categories, not %d", maxCategories, len(cats))
	}
	seen := make(map[string]bool, len(cats))
	for i, c := range cats {
		switch label := utf8.RuneCountInString(strings.TrimSpace(c.Label)); {
		case !categoryKey.MatchString(c.Key):
			return bad("category %d: the key %q must match %s", i+1, c.Key, categoryKey)
		case seen[c.Key]:
			return bad("category %d: the key %q appears twice", i+1, c.Key)
		case label == 0 || label > maxLabel:
			return bad("category %q: the label has 1 to %d characters", c.Key, maxLabel)
		case utf8.RuneCountInString(strings.TrimSpace(c.Description)) > maxDescription:
			return bad("category %q: the description has at most %d characters", c.Key, maxDescription)
		}
		seen[c.Key] = true
	}
	return nil
}
