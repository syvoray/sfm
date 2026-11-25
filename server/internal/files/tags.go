// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package files

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"golang.org/x/text/unicode/norm"

	"github.com/syvoray/sfm/server/internal/apperr"
	"github.com/syvoray/sfm/server/internal/auth"
	"github.com/syvoray/sfm/server/internal/changes"
	"github.com/syvoray/sfm/server/internal/store/db"
)

// Tag sources.
const (
	TagSourceUser = "user"
	TagSourceAI   = "ai"
)

const (
	maxTagChars    = 64
	maxTagsPerFile = 50
)

// TagCount is a tag of the catalogue with the number of live files carrying it.
type TagCount struct {
	Name  string
	Files int64
}

// cleanTag trims the name and puts it in NFC: 1 to 64 characters, no control character.
func cleanTag(name string) (string, error) {
	n := norm.NFC.String(strings.TrimSpace(name))
	if c := utf8.RuneCountInString(n); c < 1 || c > maxTagChars || !utf8.ValidString(n) || strings.ContainsFunc(n, unicode.IsControl) {
		return "", apperr.New(apperr.Invalid, "invalid_tag", "a tag has 1 to 64 characters and no control characters")
	}
	return n, nil
}

// wantedTag is a requested tag after cleaning, keyed by NameKey.
type wantedTag struct {
	name, key, source string
}

// SetFileTags is PUT /v1/files/{id}/tags: the visible tags of the file become exactly tags. An AI
// tag sent back as "ai" stays the AI's; any other tag sent becomes the user's. A visible AI tag
// left out becomes rejected (never re-applied); a user tag left out is deleted.
func (s *Service) SetFileTags(ctx context.Context, p auth.Principal, nodeID uuid.UUID, tags []Tag) (FileView, error) {
	wanted := make([]wantedTag, 0, len(tags))
	seen := map[string]bool{}
	for _, t := range tags {
		name, err := cleanTag(t.Name)
		if err != nil {
			return FileView{}, err
		}
		key := NameKey(name)
		if seen[key] {
			continue
		}
		seen[key] = true
		wanted = append(wanted, wantedTag{name: name, key: key, source: t.Source})
	}
	if len(wanted) > maxTagsPerFile {
		return FileView{}, apperr.New(apperr.Invalid, "too_many_tags", "a file has at most 50 tags")
	}
	n, err := s.Authorize(ctx, p, nodeID, AccessWrite)
	if err != nil {
		return FileView{}, err
	}
	if n.Kind != KindFile {
		return FileView{}, notAFile()
	}
	err = s.st.InTx(ctx, func(tx pgx.Tx, q *db.Queries) error {
		if err := lockSpace(ctx, q, n.SpaceID); err != nil {
			return err
		}
		if _, err := liveNode(ctx, q, nodeID); err != nil {
			return err
		}
		have, err := q.ListNodeTags(ctx, nodeID)
		if err != nil {
			return fmt.Errorf("files: tags of the file: %w", err)
		}
		current := map[string]db.ListNodeTagsRow{}
		for _, h := range have {
			current[h.NormalizedName] = h
		}
		for _, w := range wanted {
			tagID, err := upsertTag(ctx, q, n.SpaceID, w.name, w.key)
			if err != nil {
				return err
			}
			source := TagSourceUser
			if h, ok := current[w.key]; ok && h.Source == TagSourceAI && !h.Rejected && w.source == TagSourceAI {
				source = TagSourceAI
			}
			if err := q.UpsertNodeTag(ctx, db.UpsertNodeTagParams{NodeID: nodeID, TagID: tagID, Source: source}); err != nil {
				return fmt.Errorf("files: tag the file: %w", err)
			}
		}
		for key, h := range current {
			if seen[key] {
				continue
			}
			switch {
			case h.Source == TagSourceAI && !h.Rejected:
				err = q.RejectNodeTag(ctx, db.RejectNodeTagParams{NodeID: nodeID, TagID: h.TagID})
			case h.Source == TagSourceUser:
				err = q.DeleteNodeTag(ctx, db.DeleteNodeTagParams{NodeID: nodeID, TagID: h.TagID})
			}
			if err != nil {
				return fmt.Errorf("files: untag the file: %w", err)
			}
		}
		_, err = changes.Append(ctx, tx, n.SpaceID, nodeID, changes.TagsChanged)
		return err
	})
	if err != nil {
		return FileView{}, err
	}
	return s.File(ctx, p, nodeID)
}

// SetAITags replaces the node's AI tags with names, skipping rejected ones and names the user already applied.
// Invalid names are skipped: a model's output must not fail the analysis.
func (s *Service) SetAITags(ctx context.Context, nodeID uuid.UUID, names []string) error {
	var wanted []wantedTag
	seen := map[string]bool{}
	for _, name := range names {
		clean, err := cleanTag(name)
		if err != nil {
			continue
		}
		key := NameKey(clean)
		if seen[key] || len(wanted) == maxTagsPerFile {
			continue
		}
		seen[key] = true
		wanted = append(wanted, wantedTag{name: clean, key: key, source: TagSourceAI})
	}
	n, err := s.Node(ctx, nodeID)
	if err != nil {
		return err
	}
	return s.st.InTx(ctx, func(tx pgx.Tx, q *db.Queries) error {
		if err := lockSpace(ctx, q, n.SpaceID); err != nil {
			return err
		}
		have, err := q.ListNodeTags(ctx, nodeID)
		if err != nil {
			return fmt.Errorf("files: tags of the file: %w", err)
		}
		current := map[string]db.ListNodeTagsRow{}
		for _, h := range have {
			current[h.NormalizedName] = h
		}
		changed := false
		// The limit is on what the user sees: the user's tags and the AI's that stay take room
		// first, and new AI tags only get what is left.
		visible := 0
		for key, h := range current {
			if h.Source == TagSourceUser || (!h.Rejected && seen[key]) {
				visible++
			}
		}
		for _, w := range wanted {
			if _, ok := current[w.key]; ok {
				continue // rejected, the user's, or already the AI's: stays as it is
			}
			if visible >= maxTagsPerFile {
				break
			}
			visible++
			tagID, err := upsertTag(ctx, q, n.SpaceID, w.name, w.key)
			if err != nil {
				return err
			}
			if err := q.UpsertNodeTag(ctx, db.UpsertNodeTagParams{NodeID: nodeID, TagID: tagID, Source: TagSourceAI}); err != nil {
				return fmt.Errorf("files: tag the file: %w", err)
			}
			changed = true
		}
		for key, h := range current {
			// An AI tag the AI no longer proposes goes away; that is not a rejection.
			if !seen[key] && h.Source == TagSourceAI && !h.Rejected {
				if err := q.DeleteNodeTag(ctx, db.DeleteNodeTagParams{NodeID: nodeID, TagID: h.TagID}); err != nil {
					return fmt.Errorf("files: untag the file: %w", err)
				}
				changed = true
			}
		}
		if !changed {
			return nil
		}
		_, err = changes.Append(ctx, tx, n.SpaceID, nodeID, changes.TagsChanged)
		return err
	})
}

// Tags returns all the node's tags, rejected included.
func (s *Service) Tags(ctx context.Context, nodeID uuid.UUID) ([]Tag, error) {
	rows, err := s.st.Queries().ListNodeTags(ctx, nodeID)
	if err != nil {
		return nil, fmt.Errorf("files: tags: %w", err)
	}
	out := make([]Tag, 0, len(rows))
	for _, r := range rows {
		out = append(out, Tag{Name: r.Name, Source: r.Source, Rejected: r.Rejected})
	}
	return out, nil
}

// TopTags returns the names of the space's most used tags, on live files.
func (s *Service) TopTags(ctx context.Context, spaceID uuid.UUID, limit int) ([]string, error) {
	names, err := s.st.Queries().TopTags(ctx, db.TopTagsParams{SpaceID: spaceID, Limit: int32(limit)})
	if err != nil {
		return nil, fmt.Errorf("files: top tags: %w", err)
	}
	return names, nil
}

// CreateTag is POST /v1/tags. spaceID nil means the personal space. created is false when the
// catalogue already had the tag; its first spelling is kept.
func (s *Service) CreateTag(ctx context.Context, p auth.Principal, spaceID *uuid.UUID, name string) (tc TagCount, created bool, err error) {
	space, err := s.tagSpace(ctx, p, spaceID, AccessWrite)
	if err != nil {
		return TagCount{}, false, err
	}
	clean, err := cleanTag(name)
	if err != nil {
		return TagCount{}, false, err
	}
	key := NameKey(clean)
	id, err := uuid.NewV7()
	if err != nil {
		return TagCount{}, false, fmt.Errorf("files: tag id: %w", err)
	}
	q := s.st.Queries()
	row, err := q.UpsertTag(ctx, db.UpsertTagParams{ID: id, SpaceID: space, Name: clean, NormalizedName: key})
	if err != nil {
		return TagCount{}, false, fmt.Errorf("files: create tag: %w", err)
	}
	// The exact name sorts first among the names it prefixes.
	counts, err := q.ListTagCounts(ctx, db.ListTagCountsParams{SpaceID: space, NamePrefix: likeEscape(key), PageLimit: 1})
	if err != nil {
		return TagCount{}, false, fmt.Errorf("files: count tag: %w", err)
	}
	tc = TagCount{Name: row.Name}
	if len(counts) == 1 && counts[0].NormalizedName == key {
		tc.Files = counts[0].Files
	}
	return tc, row.Created, nil
}

// ListTags is GET /v1/tags: the catalogue of a space by name, with the number of live files.
func (s *Service) ListTags(ctx context.Context, p auth.Principal, spaceID *uuid.UUID, prefix string, limit int, cursorText string) (Page[TagCount], error) {
	limit, err := pageLimit(limit)
	if err != nil {
		return Page[TagCount]{}, err
	}
	c, _, err := decodeCursor(cursorText, "tags")
	if err != nil {
		return Page[TagCount]{}, err
	}
	space, err := s.tagSpace(ctx, p, spaceID, AccessRead)
	if err != nil {
		return Page[TagCount]{}, err
	}
	rows, err := s.st.Queries().ListTagCounts(ctx, db.ListTagCountsParams{
		SpaceID: space, NamePrefix: likeEscape(NameKey(prefix)), AfterName: c.Text, PageLimit: int32(limit + 1),
	})
	if err != nil {
		return Page[TagCount]{}, fmt.Errorf("files: list tags: %w", err)
	}
	var page Page[TagCount]
	if len(rows) > limit {
		rows = rows[:limit]
		page.NextCursor = cursor{Order: "tags", Text: rows[len(rows)-1].NormalizedName}.encode()
	}
	page.Items = make([]TagCount, 0, len(rows))
	for _, r := range rows {
		page.Items = append(page.Items, TagCount{Name: r.Name, Files: r.Files})
	}
	return page, nil
}

// SetFavorite is PUT and DELETE /v1/files/{id}/favorite. favorite_changed only when the state changes.
func (s *Service) SetFavorite(ctx context.Context, p auth.Principal, nodeID uuid.UUID, on bool) error {
	n, err := s.Authorize(ctx, p, nodeID, AccessRead)
	if err != nil {
		return err
	}
	if n.TrashedAt != nil {
		return nodeNotFound()
	}
	if n.Kind != KindFile {
		return notAFile()
	}
	return s.st.InTx(ctx, func(tx pgx.Tx, q *db.Queries) error {
		var rows int64
		var err error
		if on {
			rows, err = q.AddFavorite(ctx, db.AddFavoriteParams{UserID: p.UserID, NodeID: nodeID})
		} else {
			rows, err = q.RemoveFavorite(ctx, db.RemoveFavoriteParams{UserID: p.UserID, NodeID: nodeID})
		}
		if err != nil {
			return fmt.Errorf("files: favorite: %w", err)
		}
		if rows == 0 {
			return nil
		}
		_, err = changes.Append(ctx, tx, n.SpaceID, nodeID, changes.FavoriteChanged)
		return err
	})
}

// FavoritedBy returns the users who marked the node as a favorite.
func (s *Service) FavoritedBy(ctx context.Context, nodeID uuid.UUID) ([]uuid.UUID, error) {
	ids, err := s.st.Queries().ListFavoritedBy(ctx, nodeID)
	if err != nil {
		return nil, fmt.Errorf("files: favorited by: %w", err)
	}
	return ids, nil
}

// tagSpace resolves the space of a tag request: nil is the personal space; otherwise the
// principal must be a member (and not a viewer, for writes). space_not_found otherwise.
func (s *Service) tagSpace(ctx context.Context, p auth.Principal, spaceID *uuid.UUID, need Access) (uuid.UUID, error) {
	if spaceID == nil {
		return s.PersonalSpace(ctx, p.UserID)
	}
	role, err := s.st.Queries().GetMemberRole(ctx, db.GetMemberRoleParams{SpaceID: *spaceID, UserID: p.UserID})
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && need == AccessWrite && role == "viewer") {
		return uuid.Nil, spaceNotFound()
	}
	if err != nil {
		return uuid.Nil, fmt.Errorf("files: member role: %w", err)
	}
	return *spaceID, nil
}

// upsertTag puts a tag in the catalogue (keeping its first spelling) and returns its id.
func upsertTag(ctx context.Context, q *db.Queries, spaceID uuid.UUID, name, key string) (uuid.UUID, error) {
	id, err := uuid.NewV7()
	if err != nil {
		return uuid.Nil, fmt.Errorf("files: tag id: %w", err)
	}
	row, err := q.UpsertTag(ctx, db.UpsertTagParams{ID: id, SpaceID: spaceID, Name: name, NormalizedName: key})
	if err != nil {
		return uuid.Nil, fmt.Errorf("files: tag catalogue: %w", err)
	}
	return row.ID, nil
}

// likeEscape makes s match literally in a LIKE pattern (backslash is PostgreSQL's escape).
func likeEscape(s string) string {
	return strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(s)
}

func notAFile() error { return apperr.New(apperr.Invalid, "not_a_file", "this works on files only") }
