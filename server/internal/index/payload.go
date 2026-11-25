// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package index

import (
	"fmt"
	"path"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/qdrant/go-client/qdrant"

	"github.com/syvoray/sfm/server/internal/pipeline"
)

// ChunkFields are the file fields copied into every chunk point of the node. media_kind,
// category and captured_at are null while they are unknown: chunk points get these fields merged
// (SetPayload), so a value of an older version must be replaced, not left out.
func ChunkFields(d FileDoc, seq int64) map[string]any {
	p := map[string]any{
		"space_id": d.SpaceID.String(), "node_id": d.NodeID.String(), "name": clean(d.Name),
		"title": "", "extension": extension(d), "mime": clean(d.Version.MIME), "path": clean(d.Path),
		"folder_id": d.ParentID.String(), "ancestors": uuidStrings(d.Ancestors),
		"doc_type": "", "language": "", "tags": tagNames(d.Tags, ""),
		"trashed": d.Trashed, "has_notes": len(d.Notes) > 0,
		"created_at": rfc3339(d.CreatedAt), "updated_at": rfc3339(d.UpdatedAt), "seq": seq,
		"media_kind": nil, "category": nil, "captured_at": nil,
	}
	if a := d.Analysis; a != nil {
		p["title"], p["doc_type"], p["language"] = clean(a.Title), clean(a.DocType), clean(a.Language)
	}
	if d.MediaKind != "" {
		p["media_kind"] = clean(d.MediaKind)
	}
	if d.Category != "" {
		p["category"] = clean(d.Category)
	}
	if d.Probe != nil && d.Probe.CapturedAt != nil {
		p["captured_at"] = rfc3339(*d.Probe.CapturedAt)
	}
	return p
}

// FilePayload is the payload of the file point: every metadata field of spec §12.1. It replaces
// the point's payload whole, so a field that is unknown stays out.
func FilePayload(d FileDoc, card string, m Model, seq int64) map[string]any {
	p := ChunkFields(d, seq)
	for _, k := range []string{"media_kind", "category", "captured_at"} {
		if p[k] == nil {
			delete(p, k)
		}
	}
	p["size"], p["sha256"] = d.Version.Size, clean(d.Version.BlobSHA256)
	p["version_id"], p["version_no"] = d.Version.ID.String(), int64(d.Version.VersionNo)
	if d.Version.ClientMTime != nil {
		p["client_mtime"] = rfc3339(*d.Version.ClientMTime)
	}
	if d.TrashedAt != nil {
		p["trashed_at"] = rfc3339(*d.TrashedAt)
	}
	p["owner_id"], p["favorited_by"] = d.OwnerID.String(), uuidStrings(d.FavoritedBy)
	p["tags_user"], p["tags_ai"] = tagNames(d.Tags, "user"), tagNames(d.Tags, "ai")

	p["summary"], p["sensitivity"], p["analysis_model"] = "", "", ""
	p["entities"] = map[string]any{"people": []string{}, "organizations": []string{}, "places": []string{}, "products": []string{}}
	p["key_dates"], p["amounts"] = []map[string]any{}, []map[string]any{}
	if a := d.Analysis; a != nil {
		p["summary"], p["sensitivity"], p["analysis_model"] = clean(a.Summary), clean(a.Sensitivity), clean(a.Model)
		p["entities"] = map[string]any{
			"people": cleanAll(a.Entities.People), "organizations": cleanAll(a.Entities.Organizations),
			"places": cleanAll(a.Entities.Places), "products": cleanAll(a.Entities.Products),
		}
		dates := make([]map[string]any, 0, len(a.KeyDates))
		for _, k := range a.KeyDates {
			dates = append(dates, map[string]any{"date": clean(k.Date), "label": clean(k.Label)})
		}
		amounts := make([]map[string]any, 0, len(a.Amounts))
		for _, x := range a.Amounts {
			amounts = append(amounts, map[string]any{"value": x.Value, "currency": clean(x.Currency), "label": clean(x.Label)})
		}
		p["key_dates"], p["amounts"] = dates, amounts
		if a.SuggestedName != "" {
			p["suggested_name"] = clean(a.SuggestedName)
		}
	}
	if pr := d.Probe; pr != nil {
		if pr.DurationMS != nil {
			p["duration_ms"] = *pr.DurationMS
		}
		if pr.Width != nil {
			p["width"] = int64(*pr.Width)
		}
		if pr.Height != nil {
			p["height"] = int64(*pr.Height)
		}
		if pr.Pages != nil {
			p["pages"] = int64(*pr.Pages)
		}
		if pr.Latitude != nil && pr.Longitude != nil {
			p["location"] = map[string]any{"lat": *pr.Latitude, "lon": *pr.Longitude}
		}
	}
	p["notes_count"] = int64(len(d.Notes))
	if r := d.Run; r != nil {
		stages := make(map[string]any, len(r.Stages))
		for name, info := range r.Stages {
			stages[name] = string(info.State)
		}
		p["pipeline_status"], p["pipeline_stages"] = r.Status, stages
	}
	p["embed_model"], p["embed_dimension"] = clean(m.Family), int64(m.Dimension)
	p["schema_version"], p["card_text"] = int64(SchemaVersion), clean(card)
	return p
}

// ChunkPayload is ChunkFields plus the chunk's own fields.
func ChunkPayload(d FileDoc, c pipeline.Chunk, seq int64) map[string]any {
	p := ChunkFields(d, seq)
	for k, v := range chunkOwn(c) {
		p[k] = v
	}
	return p
}

// chunkOwn are the fields of a chunk point that come from the chunk itself.
func chunkOwn(c pipeline.Chunk) map[string]any {
	p := map[string]any{}
	p["kind"], p["ordinal"] = string(c.Kind), int64(c.Ordinal)
	p["heading"], p["text"] = clean(c.Heading), clean(c.Text)
	locator := map[string]any{}
	if c.Locator.Page != nil {
		locator["page"] = int64(*c.Locator.Page)
	}
	if c.Locator.StartMS != nil {
		locator["start_ms"] = *c.Locator.StartMS
	}
	if c.Locator.EndMS != nil {
		locator["end_ms"] = *c.Locator.EndMS
	}
	if c.Locator.NoteID != nil {
		locator["note_id"] = c.Locator.NoteID.String()
	}
	p["locator"] = locator
	switch {
	case c.VersionID != nil:
		p["version_id"] = c.VersionID.String()
	case c.NoteID != nil:
		p["note_id"] = c.NoteID.String()
	}
	return p
}

// CardChunkPayload is ChunkFields plus kind "card", ordinal 0, the card text and an empty locator.
func CardChunkPayload(d FileDoc, card string, seq int64) map[string]any {
	p := ChunkFields(d, seq)
	p["kind"], p["ordinal"], p["heading"], p["text"], p["locator"] = "card", int64(0), "", clean(card), map[string]any{}
	return p
}

// PayloadValues converts a payload for the Qdrant client, replacing invalid UTF-8 with U+FFFD.
// The client's NewValueMap panics on invalid UTF-8; this never does.
func PayloadValues(m map[string]any) (map[string]*qdrant.Value, error) {
	values, err := qdrant.TryValueMap(cleanMap(m))
	if err != nil {
		return nil, fmt.Errorf("index: payload: %w", err)
	}
	return values, nil
}

// cleanMap copies m with every string, in lists and nested maps too, made valid UTF-8.
func cleanMap(m map[string]any) map[string]any {
	out := make(map[string]any, len(m))
	for k, v := range m {
		out[clean(k)] = cleanValue(v)
	}
	return out
}

func cleanValue(v any) any {
	switch v := v.(type) {
	case string:
		return clean(v)
	case []string:
		return cleanAll(v)
	case map[string]any:
		return cleanMap(v)
	case []map[string]any:
		out := make([]map[string]any, len(v))
		for i, m := range v {
			out[i] = cleanMap(m)
		}
		return out
	case []any:
		out := make([]any, len(v))
		for i, x := range v {
			out[i] = cleanValue(x)
		}
		return out
	}
	return v
}

// cleanAll is clean of each string; never nil.
func cleanAll(ss []string) []string {
	out := make([]string, len(ss))
	for i, s := range ss {
		out[i] = clean(s)
	}
	return out
}

// extension is the probe's, or the name's (lowercase, without the dot).
func extension(d FileDoc) string {
	if d.Probe != nil && d.Probe.Extension != "" {
		return clean(d.Probe.Extension)
	}
	return clean(strings.ToLower(strings.TrimPrefix(path.Ext(d.Name), ".")))
}

func uuidStrings(ids []uuid.UUID) []string {
	out := make([]string, len(ids))
	for i, id := range ids {
		out[i] = id.String()
	}
	return out
}

func rfc3339(t time.Time) string { return t.UTC().Format(time.RFC3339) }
