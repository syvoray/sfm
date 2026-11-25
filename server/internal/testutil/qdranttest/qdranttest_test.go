// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package qdranttest_test

import (
	"context"
	"regexp"
	"strings"
	"testing"

	"github.com/qdrant/go-client/qdrant"

	"github.com/syvoray/sfm/server/internal/testutil/qdranttest"
)

func TestNewGivesAWorkingClientAndCleansUp(t *testing.T) {
	ctx := context.Background()
	var prefix string
	t.Run("use", func(t *testing.T) {
		c, p := qdranttest.New(t)
		prefix = p
		hc, err := c.HealthCheck(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if hc.GetVersion() != "1.19.2" {
			t.Errorf("server version = %q, want 1.19.2", hc.GetVersion())
		}
		if err := c.CreateCollection(ctx, &qdrant.CreateCollection{
			CollectionName:      p + "_x",
			SparseVectorsConfig: qdrant.NewSparseVectorsConfig(map[string]*qdrant.SparseVectorParams{"lex": {}}),
		}); err != nil {
			t.Fatal(err)
		}
		if err := c.CreateAlias(ctx, p+"_alias", p+"_x"); err != nil {
			t.Fatal(err)
		}
	})

	c, other := qdranttest.New(t)
	if other == prefix || !regexp.MustCompile(`^t[0-9a-f]{12}$`).MatchString(other) {
		t.Fatalf("prefixes %q and %q: want two distinct t+12 hex digits", prefix, other)
	}
	names, err := c.ListCollections(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, n := range names {
		if strings.HasPrefix(n, prefix) {
			t.Errorf("collection %s survived its test", n)
		}
	}
	aliases, err := c.ListAliases(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, a := range aliases {
		if strings.HasPrefix(a.GetAliasName(), prefix) {
			t.Errorf("alias %s survived its test", a.GetAliasName())
		}
	}
}
