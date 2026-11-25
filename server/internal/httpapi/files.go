// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package httpapi

import (
	"context"

	"github.com/syvoray/sfm/server/internal/auth"
	"github.com/syvoray/sfm/server/internal/files"
	"github.com/syvoray/sfm/server/internal/httpapi/gen"
)

// Files serves /v1/files, /v1/files/{id} and the version routes.
type Files struct{ Svc *files.Service }

// ListFiles lists live files across folders, with structured filters.
func (f Files) ListFiles(ctx context.Context, req gen.ListFilesRequestObject) (gen.ListFilesResponseObject, error) {
	p, err := auth.Require(ctx)
	if err != nil {
		return nil, err
	}
	limit, err := pageLimit(req.Params.Limit)
	if err != nil {
		return nil, err
	}
	page, err := f.Svc.ListFiles(ctx, p, files.ListFilesParams{
		SpaceID:       req.Params.SpaceId,
		MediaKind:     string(deref(req.Params.MediaKind)),
		Category:      deref(req.Params.Category),
		Tag:           deref(req.Params.Tag),
		FavoritesOnly: deref(req.Params.Favorite),
		Sort:          string(deref(req.Params.Sort)),
		Limit:         limit,
		Cursor:        deref(req.Params.Cursor),
	})
	if err != nil {
		return nil, err
	}
	items := make([]gen.File, 0, len(page.Items))
	for _, v := range page.Items {
		items = append(items, toFile(v))
	}
	return gen.ListFiles200JSONResponse{Items: items, NextCursor: nextCursor(page.NextCursor)}, nil
}

// GetFile returns a file with its current version, tags and a signed content URL.
func (f Files) GetFile(ctx context.Context, req gen.GetFileRequestObject) (gen.GetFileResponseObject, error) {
	p, err := auth.Require(ctx)
	if err != nil {
		return nil, err
	}
	v, err := f.Svc.File(ctx, p, req.Id)
	if err != nil {
		return nil, err
	}
	return gen.GetFile200JSONResponse(toFile(v)), nil
}

// ListFileVersions returns the stored versions of a file, newest first.
func (f Files) ListFileVersions(ctx context.Context, req gen.ListFileVersionsRequestObject) (gen.ListFileVersionsResponseObject, error) {
	p, err := auth.Require(ctx)
	if err != nil {
		return nil, err
	}
	versions, err := f.Svc.Versions(ctx, p, req.Id)
	if err != nil {
		return nil, err
	}
	items := make([]gen.FileVersion, 0, len(versions))
	for _, v := range versions {
		items = append(items, gen.FileVersion{
			Id: v.ID, VersionNo: int32(v.VersionNo), Size: v.Size, Mime: v.MIME, Sha256: v.BlobSHA256,
			ClientMtime: v.ClientMTime, Device: v.Device, CreatedBy: v.CreatedBy, CreatedAt: v.CreatedAt, Current: v.Current,
		})
	}
	return gen.ListFileVersions200JSONResponse{Items: items, NextCursor: nil}, nil
}

// RestoreFileVersion makes an old version current again, as a new version.
func (f Files) RestoreFileVersion(ctx context.Context, req gen.RestoreFileVersionRequestObject) (gen.RestoreFileVersionResponseObject, error) {
	p, err := auth.Require(ctx)
	if err != nil {
		return nil, err
	}
	if _, err := f.Svc.RestoreVersion(ctx, p, req.Id, req.VersionId); err != nil {
		return nil, err
	}
	v, err := f.Svc.File(ctx, p, req.Id)
	if err != nil {
		return nil, err
	}
	return gen.RestoreFileVersion200JSONResponse(toFile(v)), nil
}

// toFile is the only conversion to the contract's File schema; later plans add fields here.
func toFile(v files.FileView) gen.File {
	tags := make([]gen.Tag, 0, len(v.Tags))
	for _, t := range v.Tags {
		tags = append(tags, gen.Tag{Name: t.Name, Source: gen.TagSource(t.Source)})
	}
	var mediaKind *gen.MediaKind
	if v.MediaKind != nil {
		mk := gen.MediaKind(*v.MediaKind)
		mediaKind = &mk
	}
	return gen.File{
		Id: v.ID, SpaceId: v.SpaceID, ParentId: v.ParentID, Name: v.Name, Path: v.Path,
		Size: v.Size, Mime: v.MIME, Sha256: v.SHA256, VersionId: v.VersionID, VersionNo: int32(v.VersionNo),
		ClientMtime: v.ClientMTime, MediaKind: mediaKind, Category: v.Category,
		CreatedBy: v.CreatedBy, CreatedAt: v.CreatedAt, UpdatedAt: v.UpdatedAt,
		Favorite: v.Favorite, Tags: tags, ContentUrl: v.ContentURL, Pipeline: pipelineStatus(v.Pipeline),
		Analysis: analysisOf(v.Analysis), NotesCount: ptr(int32(v.NotesCount)),
	}
}
