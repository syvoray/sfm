// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package files

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/syvoray/sfm/server/internal/apperr"
	"github.com/syvoray/sfm/server/internal/auth"
	"github.com/syvoray/sfm/server/internal/changes"
	"github.com/syvoray/sfm/server/internal/store/db"
)

// personalSpaceName is the name of every personal space; apps show it translated.
const personalSpaceName = "Personal"

// CreatePersonalSpaceTx gives u a personal space ("Personal", metadata language u.Locale, u as
// owner) with its root folder. It has the signature of auth.Service.OnUserCreated.
func (s *Service) CreatePersonalSpaceTx(ctx context.Context, tx pgx.Tx, u auth.User) error {
	q := db.New(tx)
	spaceID, err := uuid.NewV7()
	if err != nil {
		return fmt.Errorf("files: space id: %w", err)
	}
	rootID, err := uuid.NewV7()
	if err != nil {
		return fmt.Errorf("files: root id: %w", err)
	}
	if err := q.CreateSpace(ctx, db.CreateSpaceParams{
		ID: spaceID, Kind: "personal", OwnerID: u.ID, Name: personalSpaceName, MetadataLanguage: u.Locale,
	}); err != nil {
		return fmt.Errorf("files: create personal space: %w", err)
	}
	if err := q.AddSpaceMember(ctx, db.AddSpaceMemberParams{SpaceID: spaceID, UserID: u.ID, Role: "owner"}); err != nil {
		return fmt.Errorf("files: add space owner: %w", err)
	}
	if err := q.InsertNode(ctx, db.InsertNodeParams{
		ID: rootID, SpaceID: spaceID, Kind: string(KindFolder), Name: "", NormalizedName: "", CreatedBy: u.ID,
	}); err != nil {
		return fmt.Errorf("files: create space root: %w", err)
	}
	// The space is new in this transaction, so nobody else can hold its lock yet.
	if _, err := changes.Append(ctx, tx, spaceID, rootID, changes.NodeCreated); err != nil {
		return err
	}
	return nil
}

// PersonalSpace returns the id of the user's personal space.
func (s *Service) PersonalSpace(ctx context.Context, userID uuid.UUID) (spaceID uuid.UUID, err error) {
	id, err := s.st.Queries().GetPersonalSpaceID(ctx, userID)
	if errors.Is(err, pgx.ErrNoRows) {
		return uuid.Nil, spaceNotFound()
	}
	if err != nil {
		return uuid.Nil, fmt.Errorf("files: personal space: %w", err)
	}
	return id, nil
}

// SpaceRoot returns the root folder of a space.
func (s *Service) SpaceRoot(ctx context.Context, spaceID uuid.UUID) (Node, error) {
	n, err := s.st.Queries().GetSpaceRoot(ctx, spaceID)
	if errors.Is(err, pgx.ErrNoRows) {
		return Node{}, spaceNotFound()
	}
	if err != nil {
		return Node{}, fmt.Errorf("files: space root: %w", err)
	}
	return nodeFrom(n), nil
}

// Spaces lists the principal's spaces, the personal one first.
func (s *Service) Spaces(ctx context.Context, p auth.Principal) ([]Space, error) {
	rows, err := s.st.Queries().ListSpacesForUser(ctx, p.UserID)
	if err != nil {
		return nil, fmt.Errorf("files: list spaces: %w", err)
	}
	out := make([]Space, 0, len(rows))
	for _, r := range rows {
		out = append(out, Space{
			ID: r.ID, Kind: r.Kind, Name: r.Name, Role: r.Role, RootID: r.RootID, MetadataLanguage: r.MetadataLanguage,
		})
	}
	return out, nil
}

// AccessibleSpaces returns the ids of the spaces the user is a member of.
func (s *Service) AccessibleSpaces(ctx context.Context, userID uuid.UUID) ([]uuid.UUID, error) {
	ids, err := s.st.Queries().ListAccessibleSpaceIDs(ctx, userID)
	if err != nil {
		return nil, fmt.Errorf("files: accessible spaces: %w", err)
	}
	return ids, nil
}

// MetadataLanguage returns the language the AI writes a space's metadata in (BCP 47, e.g. "pt-BR").
func (s *Service) MetadataLanguage(ctx context.Context, spaceID uuid.UUID) (string, error) {
	sp, err := s.st.Queries().GetSpace(ctx, spaceID)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", spaceNotFound()
	}
	if err != nil {
		return "", fmt.Errorf("files: get space: %w", err)
	}
	return sp.MetadataLanguage, nil
}

func spaceNotFound() error { return apperr.New(apperr.NotFound, "space_not_found", "no such space") }
