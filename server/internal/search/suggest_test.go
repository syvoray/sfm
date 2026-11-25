// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package search_test

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"slices"
	"testing"

	"github.com/google/uuid"

	"github.com/syvoray/sfm/server/internal/apperr"
	"github.com/syvoray/sfm/server/internal/auth"
	"github.com/syvoray/sfm/server/internal/files"
	"github.com/syvoray/sfm/server/internal/index/indextest"
	"github.com/syvoray/sfm/server/internal/search"
)

type suggestFixture struct {
	svc   *search.Service
	files *fakeFiles
	user  auth.Principal
	nodes *indextest.NodeTable
	space uuid.UUID
	root  uuid.UUID
}

func newSuggestFixture(t *testing.T) *suggestFixture {
	t.Helper()
	nt := indextest.NewNodeTable(t)
	space := uuid.New()
	user := auth.Principal{UserID: uuid.New(), Role: auth.RoleUser}
	ff := &fakeFiles{spaces: map[uuid.UUID][]uuid.UUID{user.UserID: {space}}, nodes: map[uuid.UUID]uuid.UUID{}, hidden: map[uuid.UUID]bool{}}
	svc := search.New(search.Deps{Files: ff, Queries: nt.Queries(), Logger: slog.New(slog.NewTextHandler(io.Discard, nil))}, search.Options{})
	return &suggestFixture{svc: svc, files: ff, user: user, nodes: nt, space: space, root: nt.Folder(t, space, uuid.Nil, "")}
}

func (f *suggestFixture) add(t *testing.T, name string) uuid.UUID {
	id := f.nodes.File(t, f.space, f.root, name)
	f.files.nodes[id] = f.space
	return id
}

func viewIDs(vs []files.FileView) []uuid.UUID {
	var out []uuid.UUID
	for _, v := range vs {
		out = append(out, v.ID)
	}
	return out
}

func TestSuggest(t *testing.T) {
	ctx := context.Background()
	f := newSuggestFixture(t)
	relatorio := f.add(t, "Relatório Fiscal 2023.pdf")
	notas := f.add(t, "notas da reunião.md")
	antigo := f.add(t, "2023 relatorio antigo.txt")
	contrato := f.add(t, "contrato-aluguel.pdf")
	f.nodes.Trash(t, f.add(t, "relatorio-lixo.pdf"))
	other := uuid.New()
	f.nodes.File(t, other, f.nodes.Folder(t, other, uuid.Nil, ""), "relatorio alheio.pdf")

	got, err := f.svc.Suggest(ctx, f.user, "RELATORIO", 8)
	if err != nil || !slices.Equal(viewIDs(got), []uuid.UUID{relatorio, antigo}) {
		t.Errorf("RELATORIO = %v, %v; want the prefix match first, nothing trashed or from another space", viewIDs(got), err)
	}
	for q, want := range map[string]uuid.UUID{"reuniao": notas, "aluguell": contrato, "fiscall": relatorio} {
		if got, err := f.svc.Suggest(ctx, f.user, q, 8); err != nil || len(got) == 0 || got[0].ID != want {
			t.Errorf("%q = %v, %v; want %s first", q, viewIDs(got), err, want)
		}
	}
	if got, _ := f.svc.Suggest(ctx, f.user, "relatorio", 1); len(got) != 1 {
		t.Errorf("limit 1 = %v", viewIDs(got))
	}
	var ae *apperr.Error
	if _, err := f.svc.Suggest(ctx, f.user, "   ", 8); !errors.As(err, &ae) || ae.Code != "query_empty" {
		t.Errorf("blank query: %v", err)
	}
}

func TestSuggestEscapesWildcards(t *testing.T) {
	ctx := context.Background()
	f := newSuggestFixture(t)
	pct := f.add(t, "100%_real.txt")
	img := f.add(t, "IMG_2034.jpg")
	f.add(t, "IMGX2034.jpg")
	f.add(t, "notas.txt")
	if got, _ := f.svc.Suggest(ctx, f.user, "%", 8); !slices.Equal(viewIDs(got), []uuid.UUID{pct}) {
		t.Errorf("%% = %v; want only the name that has a %%", viewIDs(got))
	}
	if got, _ := f.svc.Suggest(ctx, f.user, "_", 8); !slices.Equal(viewIDs(got), []uuid.UUID{img, pct}) {
		t.Errorf("_ = %v; want only the names that have an underscore", viewIDs(got))
	}
	if got, _ := f.svc.Suggest(ctx, f.user, `\`, 8); len(got) != 0 {
		t.Errorf(`\ = %v; no name has a backslash`, viewIDs(got))
	}
	if got, _ := f.svc.Suggest(ctx, f.user, "img_2034", 8); len(got) == 0 || got[0].ID != img {
		t.Errorf("img_2034 = %v", viewIDs(got))
	}
}

// Folding (unaccent) turns some characters into the LIKE wildcards and escape, such as the
// fullwidth ％ ＿ ＼: the text is escaped after it is folded, so they stay literal too.
func TestSuggestEscapesWildcardsAfterFolding(t *testing.T) {
	ctx := context.Background()
	f := newSuggestFixture(t)
	pct := f.add(t, "100%_real.txt")
	img := f.add(t, "IMG_2034.jpg")
	f.add(t, "notas.txt")
	for q, want := range map[string][]uuid.UUID{"％": {pct}, "＿": {img, pct}, "＼": nil, "１００％": {pct}} {
		if got, err := f.svc.Suggest(ctx, f.user, q, 8); err != nil || !slices.Equal(viewIDs(got), want) {
			t.Errorf("%q = %v, %v; want %v", q, viewIDs(got), err, want)
		}
	}
}
