// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package files_test

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/syvoray/sfm/server/internal/apperr"
	"github.com/syvoray/sfm/server/internal/changes"
	"github.com/syvoray/sfm/server/internal/files"
	"github.com/syvoray/sfm/server/internal/store/db"
)

func TestSetFileTagsConfirmsRejectsAndKeepsAITags(t *testing.T) {
	f := newFixture(t)
	n, _ := f.put(t, f.alice, f.aliceRoot, "lease.pdf", "x", "")
	if err := f.svc.SetAITags(f.ctx, n.ID, []string{"Rent", "Contract", "2023"}); err != nil {
		t.Fatal(err)
	}
	head := f.head(t)

	// The user keeps Rent as the AI's, confirms contract, removes 2023 and adds Home.
	v, err := f.svc.SetFileTags(f.ctx, f.alice, n.ID, []files.Tag{{Name: "Rent", Source: "ai"}, {Name: "contract"}, {Name: "Home"}})
	if err != nil {
		t.Fatal(err)
	}
	want := []files.Tag{{Name: "Contract", Source: "user"}, {Name: "Home", Source: "user"}, {Name: "Rent", Source: "ai"}}
	if !slices.Equal(v.Tags, want) {
		t.Errorf("visible tags = %+v, want %+v (the catalogue keeps its first spelling)", v.Tags, want)
	}
	all, _ := f.svc.Tags(f.ctx, n.ID)
	if !slices.Contains(all, files.Tag{Name: "2023", Source: "ai", Rejected: true}) {
		t.Errorf("all tags = %+v; the removed AI tag must stay as rejected", all)
	}
	if got := f.opsAfter(t, head); !slices.Equal(got, []string{op(changes.TagsChanged, n.ID)}) {
		t.Errorf("change log = %v", got)
	}

	// Re-analysis: 2023 stays rejected, Home stays the user's, Rent is dropped, Lease is new.
	if err := f.svc.SetAITags(f.ctx, n.ID, []string{"2023", "Lease", "home"}); err != nil {
		t.Fatal(err)
	}
	v, _ = f.svc.File(f.ctx, f.alice, n.ID)
	want = []files.Tag{{Name: "Contract", Source: "user"}, {Name: "Home", Source: "user"}, {Name: "Lease", Source: "ai"}}
	if !slices.Equal(v.Tags, want) {
		t.Errorf("after re-analysis = %+v, want %+v", v.Tags, want)
	}

	// A tag sent as "ai" that the AI never applied becomes the user's.
	v, err = f.svc.SetFileTags(f.ctx, f.alice, n.ID, []files.Tag{{Name: "Invented", Source: "ai"}})
	if err != nil || !slices.Equal(v.Tags, []files.Tag{{Name: "Invented", Source: "user"}}) {
		t.Errorf("tags = %+v, %v", v.Tags, err)
	}

	if _, err := f.svc.SetFileTags(f.ctx, f.alice, n.ID, []files.Tag{{Name: " "}}); codeOf(err) != "invalid_tag" {
		t.Errorf("blank tag: %v", err)
	}
	if _, err := f.svc.SetFileTags(f.ctx, f.alice, n.ID, []files.Tag{{Name: strings.Repeat("x", 65)}}); codeOf(err) != "invalid_tag" {
		t.Errorf("65-character tag: %v", err)
	}
	many := make([]files.Tag, 51)
	for i := range many {
		many[i] = files.Tag{Name: strings.Repeat("t", i+1)}
	}
	if _, err := f.svc.SetFileTags(f.ctx, f.alice, n.ID, many); codeOf(err) != "too_many_tags" {
		t.Errorf("51 tags: %v", err)
	}
	if _, err := f.svc.SetFileTags(f.ctx, f.bob, n.ID, nil); kindOf(err) != apperr.NotFound {
		t.Errorf("bob tags alice's file: %v", err)
	}
}

func TestTagCatalogue(t *testing.T) {
	f := newFixture(t)
	a, _ := f.put(t, f.alice, f.aliceRoot, "a.txt", "a", "")
	b, _ := f.put(t, f.alice, f.aliceRoot, "b.txt", "b", "")
	tc, created, err := f.svc.CreateTag(f.ctx, f.alice, nil, "Aluguel")
	if err != nil || !created || tc != (files.TagCount{Name: "Aluguel", Files: 0}) {
		t.Errorf("CreateTag = %+v, %v, %v", tc, created, err)
	}
	if tc, created, err := f.svc.CreateTag(f.ctx, f.alice, nil, "ALUGUEL"); err != nil || created || tc.Name != "Aluguel" {
		t.Errorf("same tag again = %+v, %v, %v", tc, created, err)
	}
	if _, err := f.svc.SetFileTags(f.ctx, f.alice, a.ID, []files.Tag{{Name: "aluguel"}}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.SetFileTags(f.ctx, f.alice, b.ID, []files.Tag{{Name: "Aluguel"}, {Name: "Casa"}}); err != nil {
		t.Fatal(err)
	}
	if err := f.svc.Trash(f.ctx, f.alice, b.ID); err != nil {
		t.Fatal(err)
	}
	page, err := f.svc.ListTags(f.ctx, f.alice, nil, "", 50, "")
	want := []files.TagCount{{Name: "Aluguel", Files: 1}, {Name: "Casa", Files: 0}}
	if err != nil || !slices.Equal(page.Items, want) {
		t.Errorf("ListTags = %+v, %v; want %+v (trashed files do not count)", page.Items, err, want)
	}
	if page, _ := f.svc.ListTags(f.ctx, f.alice, nil, "c", 50, ""); len(page.Items) != 1 || page.Items[0].Name != "Casa" {
		t.Errorf("prefix c = %+v", page.Items)
	}
	if page, _ := f.svc.ListTags(f.ctx, f.alice, nil, "%", 50, ""); len(page.Items) != 0 {
		t.Errorf("a %% prefix must match literally: %+v", page.Items)
	}
	if page, _ := f.svc.ListTags(f.ctx, f.bob, nil, "", 50, ""); len(page.Items) != 0 {
		t.Errorf("bob's catalogue = %+v", page.Items)
	}
	if top, err := f.svc.TopTags(f.ctx, mustSpace(t, f), 1); err != nil || !slices.Equal(top, []string{"Aluguel"}) {
		t.Errorf("TopTags = %v, %v", top, err)
	}
}

func mustSpace(t *testing.T, f *fixture) uuid.UUID {
	t.Helper()
	id, err := f.svc.PersonalSpace(f.ctx, f.alice.UserID)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func TestFavorites(t *testing.T) {
	f := newFixture(t)
	a, _ := f.put(t, f.alice, f.aliceRoot, "a.txt", "a", "")
	head := f.head(t)
	for range 2 {
		if err := f.svc.SetFavorite(f.ctx, f.alice, a.ID, true); err != nil {
			t.Fatal(err)
		}
	}
	if by, _ := f.svc.FavoritedBy(f.ctx, a.ID); !slices.Equal(by, []uuid.UUID{f.alice.UserID}) {
		t.Errorf("FavoritedBy = %v", by)
	}
	if got := f.opsAfter(t, head); !slices.Equal(got, []string{op(changes.FavoriteChanged, a.ID)}) {
		t.Errorf("change log = %v; marking twice changes once", got)
	}
	if err := f.svc.SetFavorite(f.ctx, f.bob, a.ID, true); kindOf(err) != apperr.NotFound {
		t.Errorf("bob: %v", err)
	}
	if err := f.svc.SetFavorite(f.ctx, f.alice, f.aliceRoot, true); codeOf(err) != "not_a_file" {
		t.Errorf("a folder: %v", err)
	}
	if err := f.svc.SetFavorite(f.ctx, f.alice, a.ID, false); err != nil {
		t.Fatal(err)
	}
	if by, _ := f.svc.FavoritedBy(f.ctx, a.ID); len(by) != 0 {
		t.Errorf("after removing: %v", by)
	}
}

// A tree transaction holds its space's lock; creating a tag in that space must neither wait for
// it nor deadlock with it (it did, when the transaction tagged a file with the same new name).
func TestCreateTagDoesNotWaitForTheSpaceLock(t *testing.T) {
	f := newFixture(t)
	space := mustSpace(t, f)
	tx, err := f.st.Pool().Begin(f.ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(f.ctx) }()
	if _, err := db.New(tx).LockSpace(f.ctx, space); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() {
		_, _, err := f.svc.CreateTag(f.ctx, f.alice, nil, "Aluguel")
		done <- err
	}()
	select {
	case err := <-done:
		if err != nil {
			t.Errorf("CreateTag = %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("CreateTag waits for the space lock of a tree transaction")
	}
}

// The limit of 50 is on what the user sees: AI tags never push a file past it, or the user could
// not save the tags they see.
func TestAITagsNeverPushAFilePastFiftyVisibleTags(t *testing.T) {
	f := newFixture(t)
	n, _ := f.put(t, f.alice, f.aliceRoot, "a.txt", "a", "")
	mine := make([]files.Tag, 50)
	for i := range mine {
		mine[i] = files.Tag{Name: fmt.Sprintf("mine %d", i)}
	}
	if _, err := f.svc.SetFileTags(f.ctx, f.alice, n.ID, mine); err != nil {
		t.Fatal(err)
	}
	proposed := make([]string, 50)
	for i := range proposed {
		proposed[i] = fmt.Sprintf("ai %d", i)
	}
	if err := f.svc.SetAITags(f.ctx, n.ID, proposed); err != nil {
		t.Fatal(err)
	}
	v, err := f.svc.File(f.ctx, f.alice, n.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(v.Tags) > 50 {
		t.Errorf("%d visible tags, want at most 50", len(v.Tags))
	}
	if _, err := f.svc.SetFileTags(f.ctx, f.alice, n.ID, v.Tags); err != nil {
		t.Errorf("saving the tags the user sees = %v", err)
	}
}
