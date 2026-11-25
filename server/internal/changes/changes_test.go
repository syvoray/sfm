// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package changes_test

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/syvoray/sfm/server/internal/changes"
	"github.com/syvoray/sfm/server/internal/store"
	"github.com/syvoray/sfm/server/internal/store/db"
	"github.com/syvoray/sfm/server/internal/testutil/pgtest"
)

func openStore(t *testing.T) *store.Store {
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
	return st
}

func TestAppendReadAfterAndHead(t *testing.T) {
	ctx := context.Background()
	st := openStore(t)
	if head, err := changes.Head(ctx, st.Pool()); err != nil || head != 0 {
		t.Fatalf("Head of an empty log = %d, %v", head, err)
	}
	space, a, b := uuid.New(), uuid.New(), uuid.New()
	var first, last int64
	err := st.InTx(ctx, func(tx pgx.Tx, _ *db.Queries) error {
		var err error
		if first, err = changes.Append(ctx, tx, space, a, changes.NodeCreated); err != nil {
			return err
		}
		if none, err := changes.AppendMany(ctx, tx, space, nil, changes.NodeTrashed); err != nil || none != 0 {
			t.Errorf("AppendMany of nothing = %d, %v", none, err)
		}
		last, err = changes.AppendMany(ctx, tx, space, []uuid.UUID{a, b}, changes.NodeTrashed)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if last != first+2 {
		t.Errorf("seqs: first %d, last %d", first, last)
	}
	all, err := changes.ReadAfter(ctx, st.Pool(), 0, 100)
	if err != nil || len(all) != 3 {
		t.Fatalf("ReadAfter = %+v, %v", all, err)
	}
	want := []struct {
		node uuid.UUID
		op   changes.Op
	}{{a, changes.NodeCreated}, {a, changes.NodeTrashed}, {b, changes.NodeTrashed}}
	for i, w := range want {
		e := all[i]
		if e.NodeID != w.node || e.Op != w.op || e.SpaceID != space || e.At.IsZero() || (i > 0 && e.Seq <= all[i-1].Seq) {
			t.Errorf("entry %d = %+v, want %v %s", i, e, w.node, w.op)
		}
	}
	if page, _ := changes.ReadAfter(ctx, st.Pool(), all[0].Seq, 1); len(page) != 1 || page[0].Seq != all[1].Seq {
		t.Errorf("ReadAfter(first, 1) = %+v", page)
	}
	if head, _ := changes.Head(ctx, st.Pool()); head != all[2].Seq {
		t.Errorf("Head = %d, want %d", head, all[2].Seq)
	}
}

func TestSeqOrderIsCommitOrder(t *testing.T) {
	ctx := context.Background()
	st := openStore(t)
	space := uuid.New()
	txA, err := st.Pool().Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	seqA, err := changes.Append(ctx, txA, space, uuid.New(), changes.NodeCreated)
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan int64, 1)
	go func() {
		var seqB int64
		_ = st.InTx(ctx, func(tx pgx.Tx, _ *db.Queries) error {
			var err error
			seqB, err = changes.Append(ctx, tx, space, uuid.New(), changes.NodeCreated)
			return err
		})
		done <- seqB
	}()
	select {
	case <-done:
		t.Fatal("B appended while A had not committed: a reader could skip A's entry")
	case <-time.After(300 * time.Millisecond):
	}
	if err := txA.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if seqB := <-done; seqB <= seqA {
		t.Errorf("seqB = %d, seqA = %d; B committed later and must come later", seqB, seqA)
	}
}
