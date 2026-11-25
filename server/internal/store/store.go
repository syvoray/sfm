// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

// Package store is the server's access to PostgreSQL: the connection pool, the embedded
// migrations and the generated queries.
package store

import (
	"context"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/syvoray/sfm/server/internal/config"
	"github.com/syvoray/sfm/server/internal/store/db"
)

// Store holds the connection pool and the generated queries.
type Store struct {
	pool *pgxpool.Pool
	q    *db.Queries
}

// Open connects and pings, retrying every second until connectTimeout elapses.
// The returned error never contains the password from databaseURL.
func Open(ctx context.Context, databaseURL string, connectTimeout time.Duration) (*Store, error) {
	cfg, err := pgxpool.ParseConfig(databaseURL)
	if err != nil {
		return nil, fmt.Errorf("store: invalid database URL: %s", scrub(err.Error(), databaseURL))
	}
	ctx, cancel := context.WithTimeout(ctx, connectTimeout)
	defer cancel()

	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, fmt.Errorf("store: %s", scrub(err.Error(), databaseURL))
	}
	for {
		err = pool.Ping(ctx)
		if err == nil {
			return &Store{pool: pool, q: db.New(pool)}, nil
		}
		select {
		case <-ctx.Done():
			pool.Close()
			return nil, fmt.Errorf("store: database not reachable within %s: %s", connectTimeout, scrub(err.Error(), databaseURL))
		case <-time.After(time.Second):
		}
	}
}

// Close releases every connection.
func (s *Store) Close() { s.pool.Close() }

// Ready pings the database with a 2s timeout; it implements httpapi.ReadyChecker.
func (s *Store) Ready(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	return s.pool.Ping(ctx)
}

// Queries returns the generated queries bound to the pool.
func (s *Store) Queries() *db.Queries { return s.q }

// scrub removes every password of databaseURL from msg: the one in the user part and the
// password and sslpassword query parameters.
func scrub(msg, databaseURL string) string {
	u, err := url.Parse(databaseURL)
	if err != nil {
		return msg
	}
	var secrets []string
	if u.User != nil {
		if pw, ok := u.User.Password(); ok {
			secrets = append(secrets, pw)
		}
	}
	q := u.Query()
	for _, key := range config.SecretQueryKeys {
		secrets = append(secrets, q.Get(key))
	}
	for _, secret := range secrets {
		if secret != "" {
			msg = strings.ReplaceAll(msg, secret, "REDACTED")
		}
	}
	return msg
}
