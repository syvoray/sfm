// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

// Package pgtest gives tests a fresh PostgreSQL database on a shared container.
package pgtest

import (
	"context"
	"fmt"
	"net/url"
	"os"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/testcontainers/testcontainers-go/modules/postgres"
)

const image = "postgres:18"

var (
	once     sync.Once
	adminDSN string
	startErr error
	counter  atomic.Int64
)

// NewDatabase returns the DSN of a new, empty database on a PostgreSQL 18 container that is
// shared by the whole test binary and started on first use. The database is dropped when the
// test ends. The test is skipped when SFM_TEST_NO_DOCKER=1.
func NewDatabase(t testing.TB) string {
	t.Helper()
	if os.Getenv("SFM_TEST_NO_DOCKER") == "1" {
		t.Skip("SFM_TEST_NO_DOCKER=1: skipping a test that needs PostgreSQL")
	}
	once.Do(start)
	if startErr != nil {
		t.Fatalf("pgtest: start %s: %v", image, startErr)
	}

	ctx := context.Background()
	name := fmt.Sprintf("sfm_test_%d_%d", os.Getpid(), counter.Add(1))
	ident := pgx.Identifier{name}.Sanitize()
	if err := exec(ctx, "CREATE DATABASE "+ident); err != nil {
		t.Fatalf("pgtest: create database: %v", err)
	}
	t.Cleanup(func() {
		if err := exec(context.Background(), "DROP DATABASE IF EXISTS "+ident+" WITH (FORCE)"); err != nil {
			t.Errorf("pgtest: drop database %s: %v", name, err)
		}
	})

	u, err := url.Parse(adminDSN)
	if err != nil {
		t.Fatalf("pgtest: parse DSN: %v", err)
	}
	u.Path = "/" + name
	return u.String()
}

func start() {
	ctx := context.Background()
	c, err := postgres.Run(ctx, image,
		postgres.WithDatabase("sfm"),
		postgres.WithUsername("sfm"),
		postgres.WithPassword("sfm"),
		postgres.BasicWaitStrategies(),
	)
	if err != nil {
		startErr = err
		return
	}
	adminDSN, startErr = c.ConnectionString(ctx, "sslmode=disable")
}

func exec(ctx context.Context, sql string) error {
	conn, err := pgx.Connect(ctx, adminDSN)
	if err != nil {
		return err
	}
	defer func() { _ = conn.Close(ctx) }()
	_, err = conn.Exec(ctx, sql)
	return err
}
