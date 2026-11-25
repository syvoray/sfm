// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package files_test

import (
	"testing"

	"github.com/syvoray/sfm/server/internal/files"
)

func TestPersonalSpaceIsCreatedWithTheUser(t *testing.T) {
	f := newFixture(t)
	spaces, err := f.svc.Spaces(f.ctx, f.alice)
	if err != nil || len(spaces) != 1 {
		t.Fatalf("Spaces = %+v, %v", spaces, err)
	}
	s := spaces[0]
	if s.Kind != "personal" || s.Role != "owner" || s.RootID != f.aliceRoot || s.MetadataLanguage != "pt-BR" {
		t.Errorf("space = %+v", s)
	}
	if lang, err := f.svc.MetadataLanguage(f.ctx, s.ID); err != nil || lang != "pt-BR" {
		t.Errorf("MetadataLanguage = %q, %v", lang, err)
	}
	if id, err := f.svc.PersonalSpace(f.ctx, f.alice.UserID); err != nil || id != s.ID {
		t.Errorf("PersonalSpace = %v, %v", id, err)
	}
	root, err := f.svc.Node(f.ctx, f.aliceRoot)
	if err != nil || root.ParentID != nil || root.Kind != files.KindFolder || root.Name != "" || root.SpaceID != s.ID {
		t.Errorf("root = %+v, %v", root, err)
	}
	if ids, err := f.svc.AccessibleSpaces(f.ctx, f.alice.UserID); err != nil || len(ids) != 1 || ids[0] != s.ID {
		t.Errorf("AccessibleSpaces = %v, %v", ids, err)
	}
}
