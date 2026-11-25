// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package store

import (
	"context"
	"database/sql"
	"embed"
	"fmt"
	"io/fs"
	"path/filepath"

	_ "github.com/jackc/pgx/v5/stdlib" // registers the "pgx" database/sql driver
	"github.com/pressly/goose/v3"
	"github.com/pressly/goose/v3/lock"
)

//go:embed migrations/*.sql
var migrationFiles embed.FS

// MigrationState describes one embedded migration.
type MigrationState struct {
	Version int64
	Name    string // base file name, e.g. "00001_settings.sql"
	Applied bool
}

// Migrate applies pending embedded migrations under a Postgres session lock, so concurrent
// callers are safe. It returns how many migrations this call applied.
func Migrate(ctx context.Context, databaseURL string) (applied int, err error) {
	p, closeDB, err := provider(databaseURL)
	if err != nil {
		return 0, err
	}
	defer closeDB()
	results, err := p.Up(ctx)
	if err != nil {
		return len(results), fmt.Errorf("store: migrate: %s", scrub(err.Error(), databaseURL))
	}
	return len(results), nil
}

// Status reports every embedded migration and whether it is applied.
func Status(ctx context.Context, databaseURL string) ([]MigrationState, error) {
	p, closeDB, err := provider(databaseURL)
	if err != nil {
		return nil, err
	}
	defer closeDB()
	statuses, err := p.Status(ctx)
	if err != nil {
		return nil, fmt.Errorf("store: migration status: %s", scrub(err.Error(), databaseURL))
	}
	out := make([]MigrationState, 0, len(statuses))
	for _, s := range statuses {
		out = append(out, MigrationState{
			Version: s.Source.Version,
			Name:    filepath.Base(s.Source.Path),
			Applied: s.State == goose.StateApplied,
		})
	}
	return out, nil
}

func provider(databaseURL string) (*goose.Provider, func(), error) {
	sqlDB, err := sql.Open("pgx", databaseURL)
	if err != nil {
		return nil, nil, fmt.Errorf("store: open: %s", scrub(err.Error(), databaseURL))
	}
	closeDB := func() { _ = sqlDB.Close() }
	files, err := fs.Sub(migrationFiles, "migrations")
	if err != nil {
		closeDB()
		return nil, nil, err
	}
	locker, err := lock.NewPostgresSessionLocker()
	if err != nil {
		closeDB()
		return nil, nil, err
	}
	p, err := goose.NewProvider(goose.DialectPostgres, sqlDB, files, goose.WithSessionLocker(locker))
	if err != nil {
		closeDB()
		return nil, nil, fmt.Errorf("store: migrations: %w", err)
	}
	return p, closeDB, nil
}
