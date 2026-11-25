// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package fakeai

import (
	"context"
	"crypto/rand"
	"testing"

	"github.com/syvoray/sfm/server/internal/ai"
	"github.com/syvoray/sfm/server/internal/ai/adapters"
	"github.com/syvoray/sfm/server/internal/ai/catalog"
	"github.com/syvoray/sfm/server/internal/secrets"
	"github.com/syvoray/sfm/server/internal/store"
)

// NewService returns an ai.Service over st with the five roles bound to a fresh Server, each after
// its real capability test, for the tests of other packages (contract §4.10). The service has a
// keyring of its own, the production adapters, no job queue and no events; its connection is
// "fakeai" (preset openai-compatible) and the reranker goes through rerank-http. Any failure ends the
// test; the server closes with it.
func NewService(t testing.TB, st *store.Store) (*ai.Service, *Server) {
	t.Helper()
	srv := New()
	t.Cleanup(srv.Close)
	key := make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		t.Fatal(err)
	}
	kr, err := secrets.New(key)
	if err != nil {
		t.Fatal(err)
	}
	svc, err := ai.New(ai.Config{External: "allow"}, ai.Deps{Store: st, Keyring: kr, Protocols: adapters.New()})
	if err != nil {
		t.Fatalf("fakeai: the service: %v", err)
	}
	ctx := context.Background()
	name, url := "fakeai", srv.URL()
	conn, err := svc.CreateConnection(ctx, ai.ConnectionInput{Name: &name, Preset: "openai-compatible", BaseURL: &url})
	if err != nil {
		t.Fatalf("fakeai: the connection: %v", err)
	}
	for _, m := range models {
		in := ai.ModelInput{ConnectionID: conn.ID, Name: m.name, Roles: []ai.Role{m.role}}
		if m.role == ai.RoleRerank {
			in.Adapters = map[ai.Role]string{ai.RoleRerank: catalog.AdapterRerankHTTP}
		}
		model, err := svc.CreateModel(ctx, in)
		if err != nil {
			t.Fatalf("fakeai: the %s model: %v", m.role, err)
		}
		if _, err := svc.Bind(ctx, m.role, ai.BindInput{ModelID: model.ID}); err != nil {
			t.Fatalf("fakeai: binding %s: %v", m.role, err)
		}
	}
	return svc, srv
}
