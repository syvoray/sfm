// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package httpapi

import (
	"context"

	"github.com/syvoray/sfm/server/internal/auth"
	"github.com/syvoray/sfm/server/internal/files"
	"github.com/syvoray/sfm/server/internal/httpapi/gen"
)

// Tags serves /v1/tags, /v1/files/{id}/tags and /v1/files/{id}/favorite.
type Tags struct{ Svc *files.Service }

// SetFileTags replaces the tags of a file.
func (t Tags) SetFileTags(ctx context.Context, req gen.SetFileTagsRequestObject) (gen.SetFileTagsResponseObject, error) {
	p, err := auth.Require(ctx)
	if err != nil {
		return nil, err
	}
	if req.Body == nil {
		return nil, missingBody()
	}
	tags := make([]files.Tag, 0, len(req.Body.Tags))
	for _, in := range req.Body.Tags {
		source := files.TagSourceUser
		if in.Source != nil {
			source = string(*in.Source)
		}
		tags = append(tags, files.Tag{Name: in.Name, Source: source})
	}
	v, err := t.Svc.SetFileTags(ctx, p, req.Id, tags)
	if err != nil {
		return nil, err
	}
	return gen.SetFileTags200JSONResponse(toFile(v)), nil
}

// AddFavorite marks a file as a favorite of the signed-in user.
func (t Tags) AddFavorite(ctx context.Context, req gen.AddFavoriteRequestObject) (gen.AddFavoriteResponseObject, error) {
	p, err := auth.Require(ctx)
	if err != nil {
		return nil, err
	}
	if err := t.Svc.SetFavorite(ctx, p, req.Id, true); err != nil {
		return nil, err
	}
	return gen.AddFavorite204Response{}, nil
}

// RemoveFavorite removes a file from the signed-in user's favorites.
func (t Tags) RemoveFavorite(ctx context.Context, req gen.RemoveFavoriteRequestObject) (gen.RemoveFavoriteResponseObject, error) {
	p, err := auth.Require(ctx)
	if err != nil {
		return nil, err
	}
	if err := t.Svc.SetFavorite(ctx, p, req.Id, false); err != nil {
		return nil, err
	}
	return gen.RemoveFavorite204Response{}, nil
}

// ListTags lists a space's tags, A to Z, with how many live files carry each.
func (t Tags) ListTags(ctx context.Context, req gen.ListTagsRequestObject) (gen.ListTagsResponseObject, error) {
	p, err := auth.Require(ctx)
	if err != nil {
		return nil, err
	}
	limit, err := pageLimit(req.Params.Limit)
	if err != nil {
		return nil, err
	}
	page, err := t.Svc.ListTags(ctx, p, req.Params.SpaceId, deref(req.Params.Q), limit, deref(req.Params.Cursor))
	if err != nil {
		return nil, err
	}
	items := make([]gen.TagCount, 0, len(page.Items))
	for _, tc := range page.Items {
		items = append(items, gen.TagCount{Name: tc.Name, Files: tc.Files})
	}
	return gen.ListTags200JSONResponse{Items: items, NextCursor: nextCursor(page.NextCursor)}, nil
}

// CreateTag adds a tag to a space's catalogue: 201 when new, 200 when it already existed.
func (t Tags) CreateTag(ctx context.Context, req gen.CreateTagRequestObject) (gen.CreateTagResponseObject, error) {
	p, err := auth.Require(ctx)
	if err != nil {
		return nil, err
	}
	if req.Body == nil {
		return nil, missingBody()
	}
	tc, created, err := t.Svc.CreateTag(ctx, p, req.Body.SpaceId, req.Body.Name)
	if err != nil {
		return nil, err
	}
	out := gen.TagCount{Name: tc.Name, Files: tc.Files}
	if created {
		return gen.CreateTag201JSONResponse(out), nil
	}
	return gen.CreateTag200JSONResponse(out), nil
}
