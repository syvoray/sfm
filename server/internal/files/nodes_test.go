// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package files_test

import (
	"reflect"
	"slices"
	"testing"

	"github.com/google/uuid"

	"github.com/syvoray/sfm/server/internal/apperr"
	"github.com/syvoray/sfm/server/internal/changes"
	"github.com/syvoray/sfm/server/internal/files"
)

func TestAuthorizeHidesOtherSpaces(t *testing.T) {
	f := newFixture(t)
	docs := f.folder(t, f.alice, f.aliceRoot, "Docs")
	if n, err := f.svc.Authorize(f.ctx, f.alice, docs, files.AccessWrite); err != nil || n.ID != docs {
		t.Errorf("owner: %+v, %v", n, err)
	}
	for _, need := range []files.Access{files.AccessRead, files.AccessWrite} {
		if _, err := f.svc.Authorize(f.ctx, f.bob, docs, need); kindOf(err) != apperr.NotFound {
			t.Errorf("another user, access %d: %v, want not_found", need, err)
		}
	}
	if _, err := f.svc.Authorize(f.ctx, f.alice, uuid.New(), files.AccessRead); kindOf(err) != apperr.NotFound {
		t.Errorf("unknown node: %v", err)
	}
}

func TestCreateFolderAndNameConflicts(t *testing.T) {
	f := newFixture(t)
	head := f.head(t)
	v, err := f.svc.CreateFolder(f.ctx, f.alice, f.aliceRoot, "Relatórios")
	if err != nil {
		t.Fatal(err)
	}
	if v.Kind != files.KindFolder || v.Name != "Relatórios" || *v.ParentID != f.aliceRoot ||
		v.CreatedBy != f.alice.UserID || v.ID.Version() != 7 || v.Size != 0 || v.MIME != "" {
		t.Errorf("folder = %+v", v)
	}
	if _, err := f.svc.CreateFolder(f.ctx, f.alice, f.aliceRoot, "RELATÓRIOS"); codeOf(err) != "name_conflict" || kindOf(err) != apperr.Conflict {
		t.Errorf("same name in other case and normalisation: %v", err)
	}
	if _, err := f.svc.CreateFolder(f.ctx, f.alice, f.aliceRoot, "a/b"); codeOf(err) != "invalid_name" {
		t.Errorf("slash: %v", err)
	}
	if _, err := f.svc.CreateFolder(f.ctx, f.bob, f.aliceRoot, "x"); kindOf(err) != apperr.NotFound {
		t.Errorf("in another user's space: %v", err)
	}
	want := []string{op(changes.NodeCreated, v.ID)}
	if got := f.opsAfter(t, head); !slices.Equal(got, want) {
		t.Errorf("change log = %v, want %v", got, want)
	}
}

func TestViewHasAncestorsAndLocationHasPath(t *testing.T) {
	f := newFixture(t)
	docs := f.folder(t, f.alice, f.aliceRoot, "Documents")
	year := f.folder(t, f.alice, docs, "2023")

	v, err := f.svc.View(f.ctx, f.alice, year)
	if err != nil {
		t.Fatal(err)
	}
	want := []files.NodeRef{{ID: f.aliceRoot, Name: ""}, {ID: docs, Name: "Documents"}}
	if !reflect.DeepEqual(v.Ancestors, want) || v.Name != "2023" || v.Size != 0 || v.MIME != "" {
		t.Errorf("view = %+v", v)
	}
	path, anc, err := f.svc.Location(f.ctx, year)
	if err != nil || path != "/Documents/2023" || !slices.Equal(anc, []uuid.UUID{f.aliceRoot, docs}) {
		t.Errorf("Location = %q, %v, %v", path, anc, err)
	}
	if path, anc, err := f.svc.Location(f.ctx, f.aliceRoot); err != nil || path != "/" || len(anc) != 0 {
		t.Errorf("Location(root) = %q, %v, %v", path, anc, err)
	}
	if _, err := f.svc.View(f.ctx, f.bob, year); kindOf(err) != apperr.NotFound {
		t.Errorf("bob: %v", err)
	}
}

func TestEnsureFolder(t *testing.T) {
	f := newFixture(t)
	a, err := f.svc.EnsureFolder(f.ctx, f.aliceRoot, "Imports", f.alice.UserID)
	if err != nil {
		t.Fatal(err)
	}
	b, err := f.svc.EnsureFolder(f.ctx, f.aliceRoot, "imports", f.alice.UserID)
	if err != nil || b.ID != a.ID || b.Name != "Imports" {
		t.Errorf("second call = %+v, %v; want the existing folder", b, err)
	}
}
