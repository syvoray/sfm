// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package store

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/google/uuid"

	"github.com/syvoray/sfm/server/internal/store/db"
)

const instanceIDKey = "instance_id"

// EnsureInstanceID returns the server's stable identity, creating it on first call.
// It is stored in settings under key "instance_id" as a JSON string. Safe under concurrency:
// whichever value reaches the database first is the one every caller gets.
func (s *Store) EnsureInstanceID(ctx context.Context) (uuid.UUID, error) {
	fresh, err := uuid.NewV7()
	if err != nil {
		return uuid.Nil, fmt.Errorf("store: new instance id: %w", err)
	}
	value, err := json.Marshal(fresh.String())
	if err != nil {
		return uuid.Nil, err
	}
	if err := s.q.InsertSettingIfAbsent(ctx, db.InsertSettingIfAbsentParams{Key: instanceIDKey, Value: value}); err != nil {
		return uuid.Nil, fmt.Errorf("store: save instance id: %w", err)
	}
	raw, err := s.q.GetSetting(ctx, instanceIDKey)
	if err != nil {
		return uuid.Nil, fmt.Errorf("store: read instance id: %w", err)
	}
	var text string
	if err := json.Unmarshal(raw, &text); err != nil {
		return uuid.Nil, fmt.Errorf("store: instance id is not a JSON string: %w", err)
	}
	id, err := uuid.Parse(text)
	if err != nil {
		return uuid.Nil, fmt.Errorf("store: instance id: %w", err)
	}
	return id, nil
}
