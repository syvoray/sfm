// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package search

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"time"

	"github.com/google/uuid"

	"github.com/syvoray/sfm/server/internal/ai"
	"github.com/syvoray/sfm/server/internal/analysis"
	"github.com/syvoray/sfm/server/internal/lexical"
)

// Taxonomy gives the category keys query understanding may infer. *analysis.Store satisfies it.
type Taxonomy interface {
	Taxonomy(ctx context.Context) ([]analysis.Category, error)
}

// MediaKinds are the values of media_kind.
var MediaKinds = []string{"document", "image", "audio", "video", "archive", "code", "data", "other"}

// dateFields are the date fields a query may be about.
var dateFields = []string{"captured_at", "created_at", "updated_at"}

// Known tags offered to query understanding.
const (
	understandTagsPerSpace = 50
	understandTagsTotal    = 100
)

const understandPrompt = `You turn a search query over a personal file library into filters.
Today is %s. Fill a field only when the query states it plainly:
- media_kinds: the kinds of file asked for ("photos" is image, "videos" is video, "spreadsheets" is data).
- categories and tags: only values from the lists in the schema.
- date_from and date_to (YYYY-MM-DD, date_to exclusive) for a period such as "in 2023" or "last month";
  date_field is captured_at when the query is about when a photo or video was taken, otherwise created_at.
Leave everything else out. Never guess.`

// understandSchema is the JSON Schema of the reply. categories and tags are offered as enums and
// left out when empty; additionalProperties is false.
func understandSchema(categories, tags []string) json.RawMessage {
	list := func(values []string) map[string]any {
		return map[string]any{"type": "array", "items": map[string]any{"type": "string", "enum": values}}
	}
	props := map[string]any{
		"media_kinds": list(MediaKinds),
		"date_field":  map[string]any{"type": "string", "enum": dateFields},
		"date_from":   map[string]any{"type": "string"},
		"date_to":     map[string]any{"type": "string"},
	}
	if len(categories) > 0 {
		props["categories"] = list(categories)
	}
	if len(tags) > 0 {
		props["tags"] = list(tags)
	}
	raw, _ := json.Marshal(map[string]any{"type": "object", "properties": props, "additionalProperties": false})
	return raw
}

// understanding is the reply of query understanding.
type understanding struct {
	MediaKinds []string `json:"media_kinds"`
	Categories []string `json:"categories"`
	Tags       []string `json:"tags"`
	DateField  string   `json:"date_field"`
	DateFrom   string   `json:"date_from"`
	DateTo     string   `json:"date_to"`
}

// parseUnderstanding keeps only valid values: known media kinds and categories, known tags (matched
// with lexical.Fold, returned as known), dates YYYY-MM-DD between 1900-01-01 and now plus one year,
// with from before to. The date field is captured_at, created_at or updated_at (created_at when
// absent). Categories and tags stop at the contract's bound (maxFilterValues each), the first ones
// kept. Anything else is dropped and a field with no valid value stays nil; it never fails.
func parseUnderstanding(raw json.RawMessage, categories, tags []string, now time.Time) Filters {
	var u understanding
	if err := json.Unmarshal(raw, &u); err != nil {
		return Filters{}
	}
	var f Filters
	for _, k := range u.MediaKinds {
		if slices.Contains(MediaKinds, k) && !slices.Contains(f.MediaKinds, k) {
			f.MediaKinds = append(f.MediaKinds, k)
		}
	}
	for _, c := range u.Categories {
		if len(f.Categories) < maxFilterValues && slices.Contains(categories, c) && !slices.Contains(f.Categories, c) {
			f.Categories = append(f.Categories, c)
		}
	}
	for _, t := range u.Tags {
		i := slices.IndexFunc(tags, func(known string) bool { return lexical.Fold(known) == lexical.Fold(t) })
		if len(f.Tags) < maxFilterValues && i >= 0 && !slices.Contains(f.Tags, tags[i]) {
			f.Tags = append(f.Tags, tags[i])
		}
	}
	f.Date = parseDates(u, now)
	return f
}

// parseDates is the date range of a reply, or nil when it has none or any part is not valid.
func parseDates(u understanding, now time.Time) *DateRange {
	if u.DateFrom == "" && u.DateTo == "" {
		return nil
	}
	field := u.DateField
	if field == "" {
		field = "created_at"
	}
	if !slices.Contains(dateFields, field) {
		return nil
	}
	lowest, highest := time.Date(1900, 1, 1, 0, 0, 0, 0, time.UTC), now.AddDate(1, 0, 0)
	parse := func(s string) (*time.Time, bool) {
		if s == "" {
			return nil, true
		}
		t, err := time.Parse("2006-01-02", s)
		if err != nil || t.Before(lowest) || t.After(highest) {
			return nil, false
		}
		return &t, true
	}
	from, ok := parse(u.DateFrom)
	if !ok {
		return nil
	}
	to, ok := parse(u.DateTo)
	if !ok || (from != nil && to != nil && !from.Before(*to)) {
		return nil
	}
	return &DateRange{Field: field, From: from, To: to}
}

// merge returns the filters to apply (an explicit field wins over an inferred one) and the inferred
// fields that were actually applied.
func merge(explicit, inferred Filters) (applied, used Filters) {
	applied = explicit
	if len(explicit.MediaKinds) == 0 && len(inferred.MediaKinds) > 0 {
		applied.MediaKinds, used.MediaKinds = inferred.MediaKinds, inferred.MediaKinds
	}
	if len(explicit.Categories) == 0 && len(inferred.Categories) > 0 {
		applied.Categories, used.Categories = inferred.Categories, inferred.Categories
	}
	if len(explicit.Tags) == 0 && len(inferred.Tags) > 0 {
		applied.Tags, used.Tags = inferred.Tags, inferred.Tags
	}
	if explicit.Date == nil && inferred.Date != nil {
		applied.Date, used.Date = inferred.Date, inferred.Date
	}
	return applied, used
}

// understand starts query understanding and returns how to wait for it: the inferred filters, or
// none when the deadline passes or anything fails (without a notice). The wait is timed as
// "understand".
func (s *Service) understand(ctx context.Context, query string, spaces []uuid.UUID, timings map[string]time.Duration) func() Filters {
	uctx, cancel := context.WithTimeout(ctx, s.o.UnderstandTimeout)
	done := make(chan Filters, 1)
	go func() {
		f, err := s.infer(uctx, query, spaces)
		if err != nil {
			s.d.Logger.Debug("search: query understanding gave nothing", "error", err.Error())
		}
		done <- f
	}()
	var waited bool
	var inferred Filters
	return func() Filters {
		if waited {
			return inferred
		}
		waited = true
		at := s.o.Now()
		select {
		case inferred = <-done:
		case <-uctx.Done():
		}
		cancel()
		timings["understand"] = s.o.Now().Sub(at)
		return inferred
	}
}

// infer asks the chat role for the filters a query states, offering the known categories and tags.
func (s *Service) infer(ctx context.Context, query string, spaces []uuid.UUID) (Filters, error) {
	var tags []string
	for _, sp := range spaces {
		if len(tags) >= understandTagsTotal {
			break
		}
		top, err := s.d.Files.TopTags(ctx, sp, understandTagsPerSpace)
		if err != nil {
			return Filters{}, fmt.Errorf("search: known tags: %w", err)
		}
		for _, t := range top {
			if len(tags) < understandTagsTotal && !slices.Contains(tags, t) {
				tags = append(tags, t)
			}
		}
	}
	var categories []string
	if s.d.Taxonomy != nil {
		cats, err := s.d.Taxonomy.Taxonomy(ctx)
		if err != nil {
			return Filters{}, fmt.Errorf("search: taxonomy: %w", err)
		}
		for _, c := range cats {
			categories = append(categories, c.Key)
		}
	}
	now := s.o.Now()
	resp, err := s.d.AI.Chat(ctx, ai.RoleChat, ai.ChatRequest{
		Use: ai.UseQuery, System: fmt.Sprintf(understandPrompt, now.Format("2006-01-02")),
		Messages: []ai.Message{{Role: "user", Parts: []ai.Part{{Text: query}}}},
		Schema:   understandSchema(categories, tags),
	})
	if err != nil {
		return Filters{}, err
	}
	return parseUnderstanding(resp.JSON, categories, tags, now), nil
}
