// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package ingesttest_test

import (
	"context"
	"testing"

	"github.com/syvoray/sfm/server/internal/ai"
	"github.com/syvoray/sfm/server/internal/changes"
	"github.com/syvoray/sfm/server/internal/files"
	"github.com/syvoray/sfm/server/internal/pipeline"
	"github.com/syvoray/sfm/server/internal/testutil/ingesttest"
)

func TestNewEnvironment(t *testing.T) {
	ctx := context.Background()
	env := ingesttest.New(t)
	node, v := env.AddFile(t, "hello.txt", []byte("hello"))
	if v.NodeID != node.ID || node.SpaceID != env.SpaceID || node.Name != "hello.txt" {
		t.Fatalf("node = %+v, version = %+v", node, v)
	}
	if _, found, err := env.Blobs.Stat(ctx, v.BlobSHA256); err != nil || !found {
		t.Errorf("blob of the version: found=%v err=%v", found, err)
	}
	if _, v2 := env.AddFile(t, "hello.txt", []byte("hello again")); v2.NodeID != node.ID || v2.VersionNo != 2 {
		t.Errorf("same name must make version 2 of the same node: %+v", v2)
	}
	if lang, err := env.Files.MetadataLanguage(ctx, env.SpaceID); err != nil || lang == "" {
		t.Errorf("metadata language = %q, %v", lang, err)
	}
	for _, r := range []ai.Role{ai.RoleChat, ai.RoleVision, ai.RoleASR, ai.RoleEmbed, ai.RoleRerank} {
		if st := env.AI.Status(r); !st.Bound {
			t.Errorf("role %s is not bound to fakeai: %+v", r, st)
		}
	}
	env.Probed(t, v, pipeline.Probe{MediaKind: "document", MIME: "text/plain", Extension: "txt"})
	var p pipeline.Probe
	if found, err := env.Artifacts.Get(ctx, v.ID, "probe", &p); err != nil || !found || p.MediaKind != "document" {
		t.Errorf("probe artifact: %+v found=%v err=%v", p, found, err)
	}
	run, found, err := env.Runs.Get(ctx, v.ID)
	if err != nil || !found || run.Stages[pipeline.StageProbe].State != pipeline.Done {
		t.Errorf("run = %+v found=%v err=%v", run, found, err)
	}
	other := env.NewUser(t, "other@example.com")
	if _, err := env.Files.Authorize(ctx, other, node.ID, files.AccessRead); err == nil {
		t.Error("another user must not see the file")
	}
	head := env.ChangeHead(t)
	env.AddFile(t, "second.txt", []byte("2"))
	if log := env.ChangesSince(t, head); len(log) == 0 || log[0].Op != changes.NodeCreated {
		t.Errorf("change log after a new file = %+v", log)
	}
}
