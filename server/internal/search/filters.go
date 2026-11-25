// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package search

import (
	"github.com/google/uuid"
	"github.com/qdrant/go-client/qdrant"
	"google.golang.org/protobuf/types/known/timestamppb"
)

// qdrantFilter is the filter of every query: the readable spaces, not in the trash, and the
// request's filters.
func qdrantFilter(spaces []uuid.UUID, f Filters) *qdrant.Filter {
	ids := make([]string, len(spaces))
	for i, s := range spaces {
		ids[i] = s.String()
	}
	must := []*qdrant.Condition{qdrant.NewMatchKeywords("space_id", ids...), qdrant.NewMatchBool("trashed", false)}
	if f.FolderID != nil {
		must = append(must, qdrant.NewMatch("ancestors", f.FolderID.String()))
	}
	for _, kw := range []struct {
		field  string
		values []string
	}{{"media_kind", f.MediaKinds}, {"category", f.Categories}, {"mime", f.MIME}} {
		if len(kw.values) > 0 {
			must = append(must, qdrant.NewMatchKeywords(kw.field, kw.values...))
		}
	}
	for _, tag := range f.Tags {
		must = append(must, qdrant.NewMatch("tags", tag))
	}
	if f.Language != "" {
		must = append(must, qdrant.NewMatch("language", f.Language))
	}
	if f.HasNotes != nil {
		must = append(must, qdrant.NewMatchBool("has_notes", *f.HasNotes))
	}
	if d := f.Date; d != nil && (d.From != nil || d.To != nil) {
		r := &qdrant.DatetimeRange{}
		if d.From != nil {
			r.Gte = timestamppb.New(*d.From)
		}
		if d.To != nil {
			r.Lt = timestamppb.New(*d.To)
		}
		must = append(must, qdrant.NewDatetimeRange(d.Field, r))
	}
	return &qdrant.Filter{Must: must}
}
