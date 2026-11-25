// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package files_test

import (
	"slices"
	"testing"

	"github.com/google/uuid"

	"github.com/syvoray/sfm/server/internal/apperr"
	"github.com/syvoray/sfm/server/internal/auth"
	"github.com/syvoray/sfm/server/internal/changes"
	"github.com/syvoray/sfm/server/internal/files"
)

// childNames walks every page of a folder listing, limit items at a time.
func childNames(t *testing.T, f *fixture, p auth.Principal, folder uuid.UUID, sort string, limit int) []string {
	t.Helper()
	var names []string
	cursor := ""
	for range 20 {
		page, err := f.svc.Children(f.ctx, p, folder, sort, limit, cursor)
		if err != nil {
			t.Fatal(err)
		}
		for _, n := range page.Items {
			names = append(names, n.Name)
		}
		if page.NextCursor == "" {
			return names
		}
		cursor = page.NextCursor
	}
	t.Fatal("more than 20 pages")
	return nil
}

func TestChildrenSortsAndPages(t *testing.T) {
	f := newFixture(t)
	docs := f.folder(t, f.alice, f.aliceRoot, "docs")
	f.folder(t, f.alice, docs, "zeta")
	f.folder(t, f.alice, docs, "Alpha")
	f.put(t, f.alice, docs, "b.txt", "12345", "")
	f.put(t, f.alice, docs, "A.txt", "123", "")
	f.put(t, f.alice, docs, "c.txt", "1234567", "")
	gone, _ := f.put(t, f.alice, docs, "gone.txt", "x", "")
	if err := f.svc.Trash(f.ctx, f.alice, gone.ID); err != nil {
		t.Fatal(err)
	}

	cases := map[string][]string{
		"name":   {"Alpha", "zeta", "A.txt", "b.txt", "c.txt"}, // folders first, then by name without case
		"recent": {"Alpha", "zeta", "c.txt", "A.txt", "b.txt"}, // newest change first
		"size":   {"zeta", "Alpha", "c.txt", "b.txt", "A.txt"}, // largest first; folders tie and keep id order
		"":       {"Alpha", "zeta", "A.txt", "b.txt", "c.txt"}, // name is the default
	}
	for sort, want := range cases {
		for _, limit := range []int{2, 50} {
			if got := childNames(t, f, f.alice, docs, sort, limit); !slices.Equal(got, want) {
				t.Errorf("sort %q, limit %d: %v, want %v", sort, limit, got, want)
			}
		}
	}

	if _, err := f.svc.Children(f.ctx, f.alice, docs, "weird", 10, ""); codeOf(err) != "invalid_sort" {
		t.Errorf("unknown sort: %v", err)
	}
	if _, err := f.svc.Children(f.ctx, f.alice, docs, "name", 201, ""); codeOf(err) != "invalid_limit" {
		t.Errorf("limit 201: %v", err)
	}
	if _, err := f.svc.Children(f.ctx, f.alice, docs, "name", 10, "not-a-cursor"); codeOf(err) != "invalid_cursor" {
		t.Errorf("bad cursor: %v", err)
	}
	if _, err := f.svc.Children(f.ctx, f.bob, docs, "name", 10, ""); kindOf(err) != apperr.NotFound {
		t.Errorf("bob lists alice's folder: %v", err)
	}
	file, _ := f.put(t, f.alice, docs, "d.txt", "d", "")
	if _, err := f.svc.Children(f.ctx, f.alice, file.ID, "name", 10, ""); codeOf(err) != "not_a_folder" {
		t.Errorf("children of a file: %v", err)
	}
	if err := f.svc.Trash(f.ctx, f.alice, docs); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.Children(f.ctx, f.alice, docs, "name", 10, ""); kindOf(err) != apperr.NotFound {
		t.Errorf("children of a trashed folder: %v", err)
	}
}

// A folder listing carries, for each file, the view a file list shows, as Hydrate builds it.
func TestChildrenCarryFileViews(t *testing.T) {
	f := newFixture(t)
	docs := f.folder(t, f.alice, f.aliceRoot, "docs")
	sub := f.folder(t, f.alice, docs, "sub")
	a, av := f.put(t, f.alice, docs, "a.pdf", "%PDF-1.7 aaaa", "")
	if err := f.svc.SetMediaKind(f.ctx, av.ID, "document"); err != nil {
		t.Fatal(err)
	}
	if err := f.svc.SetFavorite(f.ctx, f.alice, a.ID, true); err != nil {
		t.Fatal(err)
	}
	page, err := f.svc.Children(f.ctx, f.alice, docs, "name", 50, "")
	if err != nil || len(page.Items) != 2 {
		t.Fatalf("children = %+v, %v", page.Items, err)
	}
	if folder := page.Items[0]; folder.ID != sub || folder.File != nil {
		t.Errorf("a folder carries no file view: %+v", folder)
	}
	got := page.Items[1].File
	if got == nil || got.ID != a.ID || got.VersionID != av.ID || got.Path != "/docs/a.pdf" || got.MediaKind == nil ||
		*got.MediaKind != "document" || !got.Favorite || got.ContentURL == "" {
		t.Fatalf("file view = %+v", got)
	}
	views, err := f.svc.Hydrate(f.ctx, f.alice, []uuid.UUID{a.ID})
	if err != nil || len(views) != 1 || got.Size != views[0].Size || got.SHA256 != views[0].SHA256 || got.Name != views[0].Name {
		t.Errorf("listing view %+v differs from Hydrate's %+v (%v)", *got, views, err)
	}
}

func TestTrashedListsWhatTheUserTrashedNewestFirst(t *testing.T) {
	f := newFixture(t)
	docs := f.folder(t, f.alice, f.aliceRoot, "Docs")
	f.put(t, f.alice, docs, "inside.txt", "i", "")
	b, _ := f.put(t, f.alice, f.aliceRoot, "b.txt", "b", "")
	if err := f.svc.Trash(f.ctx, f.alice, docs); err != nil {
		t.Fatal(err)
	}
	if err := f.svc.Trash(f.ctx, f.alice, b.ID); err != nil {
		t.Fatal(err)
	}
	page, err := f.svc.Trashed(f.ctx, f.alice, 50, "")
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, n := range page.Items {
		names = append(names, n.Name)
		if n.TrashedAt == nil {
			t.Errorf("%s has no trashed_at", n.Name)
		}
	}
	if !slices.Equal(names, []string{"b.txt", "Docs"}) || page.NextCursor != "" {
		t.Errorf("trash = %v (next %q), want [b.txt Docs]: content of a trashed folder is not listed", names, page.NextCursor)
	}
	if page, _ := f.svc.Trashed(f.ctx, f.bob, 50, ""); len(page.Items) != 0 {
		t.Errorf("bob's trash = %+v", page.Items)
	}
}

func fileNames(t *testing.T, f *fixture, p auth.Principal, lp files.ListFilesParams) []string {
	t.Helper()
	var names []string
	for range 20 {
		page, err := f.svc.ListFiles(f.ctx, p, lp)
		if err != nil {
			t.Fatal(err)
		}
		for _, v := range page.Items {
			names = append(names, v.Name)
		}
		if page.NextCursor == "" {
			return names
		}
		lp.Cursor = page.NextCursor
	}
	t.Fatal("more than 20 pages")
	return nil
}

func TestListFilesFiltersAndSorts(t *testing.T) {
	f := newFixture(t)
	docs := f.folder(t, f.alice, f.aliceRoot, "Docs")
	a, av := f.put(t, f.alice, docs, "a.pdf", "%PDF-1.7 aaaa", "")                     // 13 bytes
	_, bv := f.put(t, f.alice, f.aliceRoot, "b.png", "\x89PNG\r\n\x1a\n bbbbbbbb", "") // 17 bytes
	c, _ := f.put(t, f.alice, f.aliceRoot, "c.txt", "c", "")                           // 1 byte
	f.put(t, f.bob, f.bobRoot, "bob.txt", "bob", "")
	gone, _ := f.put(t, f.alice, f.aliceRoot, "gone.txt", "g", "")
	if err := f.svc.Trash(f.ctx, f.alice, gone.ID); err != nil {
		t.Fatal(err)
	}
	if err := f.svc.SetMediaKind(f.ctx, bv.ID, "image"); err != nil {
		t.Fatal(err)
	}
	finance := "finance"
	if err := f.svc.SetCategory(f.ctx, av.ID, &finance); err != nil {
		t.Fatal(err)
	}
	if err := f.svc.SetFavorite(f.ctx, f.alice, c.ID, true); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.SetFileTags(f.ctx, f.alice, a.ID, []files.Tag{{Name: "Aluguel"}}); err != nil {
		t.Fatal(err)
	}

	cases := []struct {
		name string
		lp   files.ListFilesParams
		want []string
	}{
		{"recent is the default", files.ListFilesParams{}, []string{"c.txt", "b.png", "a.pdf"}},
		{"by name, one per page", files.ListFilesParams{Sort: "name", Limit: 1}, []string{"a.pdf", "b.png", "c.txt"}},
		{"by size", files.ListFilesParams{Sort: "size", Limit: 2}, []string{"b.png", "a.pdf", "c.txt"}},
		{"media kind", files.ListFilesParams{MediaKind: "image"}, []string{"b.png"}},
		{"media kind nobody has yet", files.ListFilesParams{MediaKind: "video"}, nil},
		{"category", files.ListFilesParams{Category: "finance"}, []string{"a.pdf"}},
		{"tag, any case", files.ListFilesParams{Tag: "ALUGUEL"}, []string{"a.pdf"}},
		{"favorites", files.ListFilesParams{FavoritesOnly: true}, []string{"c.txt"}},
	}
	for _, tc := range cases {
		if got := fileNames(t, f, f.alice, tc.lp); !slices.Equal(got, tc.want) {
			t.Errorf("%s: %v, want %v", tc.name, got, tc.want)
		}
	}
	if got := fileNames(t, f, f.bob, files.ListFilesParams{}); !slices.Equal(got, []string{"bob.txt"}) {
		t.Errorf("bob sees %v", got)
	}
	if _, err := f.svc.ListFiles(f.ctx, f.alice, files.ListFilesParams{MediaKind: "sound"}); codeOf(err) != "invalid_media_kind" {
		t.Errorf("unknown media kind: %v", err)
	}
	bobSpace, _ := f.svc.PersonalSpace(f.ctx, f.bob.UserID)
	if _, err := f.svc.ListFiles(f.ctx, f.alice, files.ListFilesParams{SpaceID: &bobSpace}); kindOf(err) != apperr.NotFound {
		t.Errorf("alice lists bob's space: %v", err)
	}
	if err := f.svc.SetMediaKind(f.ctx, bv.ID, "sound"); err == nil {
		t.Error("SetMediaKind must refuse a kind outside the list")
	}
}

// The index (P06) follows only the change log: media kind and category must reach it.
func TestSetMediaKindAndCategoryLogTheChange(t *testing.T) {
	f := newFixture(t)
	n, v := f.put(t, f.alice, f.aliceRoot, "a.pdf", "%PDF-1.7 aaaa", "")
	head := f.head(t)
	if err := f.svc.SetMediaKind(f.ctx, v.ID, "document"); err != nil {
		t.Fatal(err)
	}
	finance := "finance"
	if err := f.svc.SetCategory(f.ctx, v.ID, &finance); err != nil {
		t.Fatal(err)
	}
	if got, want := f.opsAfter(t, head), []string{op(changes.NodeUpdated, n.ID), op(changes.NodeUpdated, n.ID)}; !slices.Equal(got, want) {
		t.Fatalf("change log = %v, want %v", got, want)
	}
	head = f.head(t)
	if err := f.svc.SetMediaKind(f.ctx, v.ID, "document"); err != nil { // probe and analyze may run twice
		t.Fatal(err)
	}
	if err := f.svc.SetCategory(f.ctx, v.ID, &finance); err != nil {
		t.Fatal(err)
	}
	if got := f.opsAfter(t, head); len(got) != 0 {
		t.Errorf("setting the same values logged %v", got)
	}
	if err := f.svc.SetCategory(f.ctx, v.ID, nil); err != nil {
		t.Fatal(err)
	}
	if got := f.opsAfter(t, head); !slices.Equal(got, []string{op(changes.NodeUpdated, n.ID)}) {
		t.Errorf("clearing the category logged %v", got)
	}
	unknown := uuid.MustParse("018f3b5e-7c1a-7000-8000-0000000000f7")
	if err := f.svc.SetMediaKind(f.ctx, unknown, "image"); codeOf(err) != "version_not_found" {
		t.Errorf("SetMediaKind of an unknown version: %v", err)
	}
	if err := f.svc.SetCategory(f.ctx, unknown, &finance); codeOf(err) != "version_not_found" {
		t.Errorf("SetCategory of an unknown version: %v", err)
	}
}
