// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package fakeai_test

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/syvoray/sfm/server/internal/ai"
	"github.com/syvoray/sfm/server/internal/fakeai"
	"github.com/syvoray/sfm/server/internal/store"
	"github.com/syvoray/sfm/server/internal/testutil/pgtest"
)

func TestNewServiceBindsAllFiveRoles(t *testing.T) {
	ctx := context.Background()
	dsn := pgtest.NewDatabase(t)
	if _, err := store.Migrate(ctx, dsn); err != nil {
		t.Fatal(err)
	}
	st, err := store.Open(ctx, dsn, 10*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(st.Close)
	svc, srv := fakeai.NewService(t, st)
	for _, s := range svc.Statuses() {
		if !s.Available || s.Locality != "local" {
			t.Errorf("%s = %+v", s.Role, s)
		}
	}
	if res, err := svc.Chat(ctx, ai.RoleChat, ai.ChatRequest{Messages: []ai.Message{{Role: "user", Parts: []ai.Part{{Text: "hello"}}}}}); err != nil || res.Text != "hello" {
		t.Errorf("chat = %+v, %v", res, err)
	}
	em, ok := svc.EmbedModel(ctx)
	if !ok || em.Dimension != fakeai.Dimension || em.Family != fakeai.EmbedModel {
		t.Errorf("embed model = %+v", em)
	}
	if vs, err := svc.Embed(ctx, em.ID, ai.EmbedQuery, []string{"rent contract"}, false); err != nil || len(vs[0]) != fakeai.Dimension {
		t.Errorf("embed = %v, %v", vs, err)
	}
	if res, err := svc.Rerank(ctx, "capital of France", []string{"Paris is the capital of France."}); err != nil || res.Cutoff != fakeai.Cutoff || res.Scores[0] != 1 {
		t.Errorf("rerank = %+v, %v", res, err)
	}
	path := filepath.Join(t.TempDir(), "speech.wav")
	_ = os.WriteFile(path, ai.ProbeSpeechWAV(), 0o600)
	if text, _, err := svc.Transcribe(ctx, path, "en", true); err != nil || text != ai.ProbeSpeechText {
		t.Errorf("transcribe = %q, %v", text, err)
	}
	srv.Script("hi", "scripted")
	if res, _ := svc.Chat(ctx, ai.RoleChat, ai.ChatRequest{Messages: []ai.Message{{Role: "user", Parts: []ai.Part{{Text: "FAKE:hi"}}}}}); res.Text != "scripted" {
		t.Errorf("scripts reach the service: %q", res.Text)
	}
}
