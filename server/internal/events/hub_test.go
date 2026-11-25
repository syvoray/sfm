// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package events_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/syvoray/sfm/server/internal/changes"
	"github.com/syvoray/sfm/server/internal/events"
	"github.com/syvoray/sfm/server/internal/store"
	"github.com/syvoray/sfm/server/internal/store/db"
	"github.com/syvoray/sfm/server/internal/testutil/pgtest"
)

// startHub runs a hub over a fresh database and waits until it listens.
func startHub(t *testing.T) (*events.Hub, *store.Store) {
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
	hub := events.NewHub(st.Pool(), slog.New(slog.NewTextHandler(io.Discard, nil)))
	runCtx, cancel := context.WithCancel(ctx)
	stopped := make(chan struct{})
	go func() {
		_ = hub.Run(runCtx)
		close(stopped)
	}()
	t.Cleanup(func() {
		cancel()
		<-stopped
		st.Close()
	})
	wctx, wcancel := context.WithTimeout(ctx, 10*time.Second)
	defer wcancel()
	if err := hub.WaitListening(wctx); err != nil {
		t.Fatal(err)
	}
	return hub, st
}

func next(t *testing.T, s *events.Subscription) events.Message {
	t.Helper()
	select {
	case m, ok := <-s.C():
		if !ok {
			t.Fatal("subscription closed")
		}
		return m
	case <-time.After(5 * time.Second):
		t.Fatal("no message within 5 s")
	}
	return events.Message{}
}

func nothing(t *testing.T, s *events.Subscription) {
	t.Helper()
	select {
	case m := <-s.C():
		t.Errorf("unexpected message %s %s", m.Type, m.Data)
	case <-time.After(300 * time.Millisecond):
	}
}

func TestEventsReachTheirAudience(t *testing.T) {
	hub, _ := startHub(t)
	spaceA, spaceB, alice, bob := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	sa := hub.Subscribe(alice, []uuid.UUID{spaceA})
	defer sa.Close()
	sb := hub.Subscribe(bob, []uuid.UUID{spaceB})
	defer sb.Close()

	hub.Publish(events.Event{Type: "test.space", SpaceID: &spaceA, Data: map[string]int{"n": 1}})
	if m := next(t, sa); m.Type != "test.space" || string(m.Data) != `{"n":1}` {
		t.Errorf("alice got %s %s", m.Type, m.Data)
	}
	nothing(t, sb)

	hub.Publish(events.Event{Type: "test.user", UserID: &bob, Data: "only bob"})
	if m := next(t, sb); m.Type != "test.user" || string(m.Data) != `"only bob"` {
		t.Errorf("bob got %s %s", m.Type, m.Data)
	}
	nothing(t, sa)

	hub.Publish(events.Event{Type: "test.all", Data: true})
	if next(t, sa).Type != "test.all" || next(t, sb).Type != "test.all" {
		t.Error("an event without user or space goes to everyone")
	}
}

func TestCommittedChangeBecomesNodeChanged(t *testing.T) {
	ctx := context.Background()
	hub, st := startHub(t)
	space, node := uuid.New(), uuid.New()
	sub := hub.Subscribe(uuid.New(), []uuid.UUID{space})
	defer sub.Close()

	_ = st.InTx(ctx, func(tx pgx.Tx, _ *db.Queries) error {
		if _, err := changes.Append(ctx, tx, space, node, changes.NodeTrashed); err != nil {
			return err
		}
		return errors.New("roll back")
	})
	nothing(t, sub)

	var seq int64
	if err := st.InTx(ctx, func(tx pgx.Tx, _ *db.Queries) error {
		var err error
		seq, err = changes.Append(ctx, tx, space, node, changes.NodeCreated)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	m := next(t, sub)
	var data struct {
		SpaceID uuid.UUID `json:"space_id"`
		NodeID  uuid.UUID `json:"node_id"`
		Op      string    `json:"op"`
		Seq     int64     `json:"seq"`
	}
	if err := json.Unmarshal(m.Data, &data); err != nil {
		t.Fatal(err)
	}
	if m.Type != "node.changed" || data.SpaceID != space || data.NodeID != node || data.Op != "node_created" || data.Seq != seq {
		t.Errorf("message = %s %s", m.Type, m.Data)
	}
}

func TestSlowSubscriberIsDroppedWithoutBlockingOthers(t *testing.T) {
	hub, _ := startHub(t)
	space := uuid.New()
	slow := hub.Subscribe(uuid.New(), []uuid.UUID{space})
	defer slow.Close()
	fast := hub.Subscribe(uuid.New(), []uuid.UUID{space})
	defer fast.Close()

	total := events.SubscriberBuffer + 50
	got := make(chan int, 1)
	go func() {
		n := 0
		for range fast.C() {
			if n++; n == total {
				break
			}
		}
		got <- n
	}()
	for i := range total {
		hub.Publish(events.Event{Type: "tick", SpaceID: &space, Data: i})
	}
	select {
	case n := <-got:
		if n != total {
			t.Errorf("fast subscriber got %d of %d", n, total)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the fast subscriber did not get every message")
	}
	deadline := time.After(5 * time.Second)
	for {
		select {
		case _, ok := <-slow.C():
			if !ok {
				if !slow.Overflowed() {
					t.Error("Overflowed must report why the subscription ended")
				}
				return
			}
		case <-deadline:
			t.Fatal("the slow subscriber was not dropped")
		}
	}
}

func TestHubReconnectsAfterLosingItsConnection(t *testing.T) {
	ctx := context.Background()
	hub, st := startHub(t)
	space := uuid.New()
	sub := hub.Subscribe(uuid.New(), []uuid.UUID{space})
	defer sub.Close()
	// Every other backend of this database goes, the hub's LISTEN connection among them.
	if _, err := st.Pool().Exec(ctx, `SELECT pg_terminate_backend(pid) FROM pg_stat_activity
		WHERE datname = current_database() AND pid <> pg_backend_pid()`); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) {
		hub.Publish(events.Event{Type: "ping", SpaceID: &space})
		select {
		case m := <-sub.C():
			if m.Type == "ping" {
				return
			}
		case <-time.After(500 * time.Millisecond):
		}
	}
	t.Fatal("no event after the connection was killed: the hub did not reconnect")
}

// The LISTEN connection belongs to the hub, not to the pool: closing the pool while the hub
// listens must not wait for it (serve closes the store on its way out; tests close it to
// simulate a database outage).
func TestClosingThePoolDoesNotWaitForTheHub(t *testing.T) {
	_, st := startHub(t)
	closed := make(chan struct{})
	go func() {
		st.Close()
		close(closed)
	}()
	select {
	case <-closed:
	case <-time.After(5 * time.Second):
		t.Fatal("closing the pool blocks while the hub listens")
	}
}
