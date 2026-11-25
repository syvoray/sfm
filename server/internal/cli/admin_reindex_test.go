// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package cli

import (
	"bytes"
	"context"
	"strings"
	"testing"
	"time"

	"github.com/syvoray/sfm/server/internal/store"
	"github.com/syvoray/sfm/server/internal/testutil/pgtest"
)

func TestAdminReindexOnlyRecordsARequest(t *testing.T) {
	ctx := context.Background()
	dsn := pgtest.NewDatabase(t)
	if _, err := store.Migrate(ctx, dsn); err != nil {
		t.Fatal(err)
	}
	st, err := store.Open(ctx, dsn, 10*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	var out, errOut bytes.Buffer
	if code := adminReindex(ctx, st, nil, &out, &errOut); code != 0 {
		t.Fatalf("exit %d: %s", code, errOut.String())
	}
	if !strings.Contains(out.String(), "reindex requested") || !strings.HasSuffix(out.String(), "\n") {
		t.Errorf("stdout = %q", out.String())
	}
	reqs, err := st.Queries().TakeReindexRequest(ctx)
	if err != nil || len(reqs) != 1 {
		t.Errorf("requests = %d, %v", len(reqs), err)
	}
	out.Reset()
	if code := adminReindex(ctx, st, []string{"--yes"}, &out, &errOut); code != 2 || !strings.HasSuffix(errOut.String(), "takes no arguments\n") {
		t.Errorf("with an argument: exit %d, stderr %q", code, errOut.String())
	}
}
