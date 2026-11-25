// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package httpapi

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/syvoray/sfm/server/internal/apperr"
	"github.com/syvoray/sfm/server/internal/auth"
	"github.com/syvoray/sfm/server/internal/httpapi/gen"
	"github.com/syvoray/sfm/server/internal/jobs"
	"github.com/syvoray/sfm/server/internal/store"
	"github.com/syvoray/sfm/server/internal/testutil/pgtest"
)

func newQueue(t *testing.T) (*jobs.Queue, *pgx.Conn) {
	t.Helper()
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
	c, err := pgx.Connect(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Close(ctx) })
	return jobs.New(st, dsn, jobs.Options{Logger: slog.New(slog.NewTextHandler(io.Discard, nil))}), c
}

func kindOf(err error) apperr.Kind {
	var ae *apperr.Error
	if errors.As(err, &ae) {
		return ae.Kind
	}
	return ""
}

func TestQueueStatsIsForAdminsOnly(t *testing.T) {
	q, _ := newQueue(t)
	a := AdminQueue{Queue: q}
	ctx := context.Background()
	if _, err := a.GetQueueStats(ctx, gen.GetQueueStatsRequestObject{}); kindOf(err) != apperr.Unauthenticated {
		t.Errorf("anonymous: %v", err)
	}
	user := auth.WithPrincipal(ctx, auth.Principal{UserID: uuid.Must(uuid.NewV7()), Role: auth.RoleUser})
	if _, err := a.GetQueueStats(user, gen.GetQueueStatsRequestObject{}); kindOf(err) != apperr.Forbidden {
		t.Errorf("user: %v", err)
	}
	admin := auth.WithPrincipal(ctx, auth.Principal{UserID: uuid.Must(uuid.NewV7()), Role: auth.RoleAdmin})
	if _, err := (AdminQueue{}).GetQueueStats(admin, gen.GetQueueStatsRequestObject{}); kindOf(err) != apperr.Unavailable {
		t.Errorf("without a queue: %v", err)
	}
}

func TestQueueStatsResponse(t *testing.T) {
	q, c := newQueue(t)
	ctx := context.Background()
	admin := auth.WithPrincipal(ctx, auth.Principal{UserID: uuid.Must(uuid.NewV7()), Role: auth.RoleAdmin})

	empty, err := AdminQueue{Queue: q}.GetQueueStats(admin, gen.GetQueueStatsRequestObject{})
	if err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	if err := empty.VisitGetQueueStatsResponse(rec); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(rec.Body.String(), `"kinds":[]`) || !strings.Contains(rec.Body.String(), `"parked":[]`) {
		t.Errorf("empty lists must be [] : %s", rec.Body)
	}

	old, _ := q.Enqueue(ctx, jobs.EnqueueParams{Kind: "probe"})
	_, _ = q.Enqueue(ctx, jobs.EnqueueParams{Kind: "probe"})
	waiting, _ := q.Enqueue(ctx, jobs.EnqueueParams{Kind: "describe"})
	if _, err := c.Exec(ctx, "UPDATE jobs SET run_at = now() - interval '90 seconds' WHERE id = $1", old); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Exec(ctx, "UPDATE jobs SET state = 'parked', park_reason = 'model:vision' WHERE id = $1", waiting); err != nil {
		t.Fatal(err)
	}
	resp, err := AdminQueue{Queue: q}.GetQueueStats(admin, gen.GetQueueStatsRequestObject{})
	if err != nil {
		t.Fatal(err)
	}
	body := resp.(gen.GetQueueStats200JSONResponse)
	if len(body.Kinds) != 2 || body.Kinds[0] != (gen.QueueKindStats{Kind: "describe", Parked: 1}) ||
		body.Kinds[1].Kind != "probe" || body.Kinds[1].Queued != 2 || body.Kinds[1].OldestQueuedSeconds < 89 {
		t.Errorf("kinds = %+v", body.Kinds)
	}
	if len(body.Parked) != 1 || body.Parked[0] != (gen.QueueParkedReason{Reason: "model:vision", Jobs: 1}) || body.OldestQueuedSeconds < 89 {
		t.Errorf("body = %+v", body)
	}
	// The contract case of this route: what the generated code writes must match api/openapi.yaml.
	rec = httptest.NewRecorder()
	if err := resp.VisitGetQueueStatsResponse(rec); err != nil {
		t.Fatal(err)
	}
	assertRawMatchesContract(t, httptest.NewRequest("GET", "/v1/admin/queue", nil), rec)
}
