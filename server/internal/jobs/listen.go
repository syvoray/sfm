// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package jobs

import (
	"context"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

const (
	listenRetryFirst = time.Second
	listenRetryMax   = 30 * time.Second
)

// listen holds a connection of its own (not from the pool) in LISTEN sfm_jobs and wakes the
// dispatcher of each notified kind. On connecting, and on every reconnection, it wakes them all:
// they pick up what arrived while nobody listened. While it is down, the queue goes on polling.
func (q *Queue) listen(ctx context.Context) {
	retry := listenRetryFirst
	for ctx.Err() == nil {
		err := q.listenOnce(ctx, func() { retry = listenRetryFirst })
		if ctx.Err() != nil {
			return
		}
		q.opts.Logger.Warn("job listener lost its connection; polling until it reconnects",
			slog.String("error", err.Error()), slog.Duration("retry_in", retry))
		t := time.NewTimer(retry)
		select {
		case <-ctx.Done():
			t.Stop()
			return
		case <-t.C:
		}
		retry = min(2*retry, listenRetryMax)
	}
}

// listenOnce runs one LISTEN connection until it fails; connected is called once it listens.
func (q *Queue) listenOnce(ctx context.Context, connected func()) error {
	conn, err := q.connect(ctx)
	if err != nil {
		return err
	}
	defer func() {
		closeCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		_ = conn.Close(closeCtx)
	}()
	if _, err := conn.Exec(ctx, "LISTEN sfm_jobs"); err != nil {
		return err
	}
	connected()
	q.wakeAll()
	for {
		n, err := conn.WaitForNotification(ctx)
		if err != nil {
			return err
		}
		q.wakeLocal(n.Payload) // a kind without a dispatcher here is ignored
	}
}

// wakeAll pokes every dispatcher of this process.
func (q *Queue) wakeAll() {
	q.mu.Lock()
	kinds := make([]*kind, 0, len(q.kinds))
	for _, k := range q.kinds {
		kinds = append(kinds, k)
	}
	q.mu.Unlock()
	for _, k := range kinds {
		select {
		case k.wake <- struct{}{}:
		default:
		}
	}
}

// connect opens a connection of its own, outside the pool. pgxpool's parser drops the pool_*
// settings of the database URL, which PostgreSQL would refuse as unknown startup parameters.
func (q *Queue) connect(ctx context.Context) (*pgx.Conn, error) {
	cfg, err := pgxpool.ParseConfig(q.dsn)
	if err != nil {
		return nil, err
	}
	return pgx.ConnectConfig(ctx, cfg.ConnConfig)
}
