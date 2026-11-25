// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package files_test

import (
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/syvoray/sfm/server/internal/apperr"
	"github.com/syvoray/sfm/server/internal/files"
)

func TestFileViewAndHydrate(t *testing.T) {
	f := newFixture(t)
	docs := f.folder(t, f.alice, f.aliceRoot, "Documents")
	mtime := time.Date(2023, 3, 4, 5, 6, 7, 0, time.UTC)
	sha, size, _ := f.blobs.Put(f.ctx, strings.NewReader("%PDF-1.7 contract"))
	a, av, err := f.svc.PutFile(f.ctx, files.PutFileParams{
		ParentID: docs, Name: "contract.pdf", BlobSHA256: sha, Size: size, ClientMTime: &mtime, CreatedBy: f.alice.UserID,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := f.svc.SetFavorite(f.ctx, f.alice, a.ID, true); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.SetFileTags(f.ctx, f.alice, a.ID, []files.Tag{{Name: "Aluguel"}, {Name: "2023"}}); err != nil {
		t.Fatal(err)
	}

	v, err := f.svc.File(f.ctx, f.alice, a.ID)
	if err != nil {
		t.Fatal(err)
	}
	if v.Name != "contract.pdf" || v.Path != "/Documents/contract.pdf" || v.ParentID != docs || v.Size != size ||
		v.MIME != "application/pdf" || v.SHA256 != sha || v.VersionID != av.ID || v.VersionNo != 1 ||
		!v.ClientMTime.Equal(mtime) || v.MediaKind != nil || v.Category != nil || !v.Favorite || v.CreatedBy != f.alice.UserID {
		t.Errorf("view = %+v", v)
	}
	wantTags := []files.Tag{{Name: "2023", Source: "user"}, {Name: "Aluguel", Source: "user"}}
	if !slices.Equal(v.Tags, wantTags) {
		t.Errorf("tags = %+v, want %+v", v.Tags, wantTags)
	}
	prefix := "/v1/files/" + a.ID.String() + "/content?t="
	if !strings.HasPrefix(v.ContentURL, prefix) {
		t.Fatalf("content URL = %q, want prefix %q", v.ContentURL, prefix)
	}
	p, version, err := f.signer.CallerForContent(httptest.NewRequest("GET", v.ContentURL, nil), a.ID)
	if err != nil || p.UserID != f.alice.UserID || version != av.ID {
		t.Errorf("the content URL token gives %+v, %v, %v", p, version, err)
	}

	b, _ := f.put(t, f.alice, f.aliceRoot, "b.txt", "b", "")
	bobs, _ := f.put(t, f.bob, f.bobRoot, "bob.txt", "bob", "")
	gone, _ := f.put(t, f.alice, f.aliceRoot, "gone.txt", "g", "")
	if err := f.svc.Trash(f.ctx, f.alice, gone.ID); err != nil {
		t.Fatal(err)
	}
	views, err := f.svc.Hydrate(f.ctx, f.alice, []uuid.UUID{b.ID, bobs.ID, a.ID, uuid.New(), gone.ID, docs})
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, v := range views {
		names = append(names, v.Name)
	}
	if !slices.Equal(names, []string{"b.txt", "contract.pdf"}) {
		t.Errorf("Hydrate = %v; want the input order, without other users' files, trashed or unknown ids and folders", names)
	}
	if bv, _ := f.svc.File(f.ctx, f.bob, bobs.ID); bv.Favorite {
		t.Error("favorite is per user")
	}
	for _, id := range []uuid.UUID{docs, gone.ID, bobs.ID} {
		if _, err := f.svc.File(f.ctx, f.alice, id); codeOf(err) != "file_not_found" || kindOf(err) != apperr.NotFound {
			t.Errorf("File(%v) = %v, want not_found file_not_found", id, err)
		}
	}
}
