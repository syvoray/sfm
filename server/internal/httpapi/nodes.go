// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package httpapi

import (
	"context"

	"github.com/syvoray/sfm/server/internal/auth"
	"github.com/syvoray/sfm/server/internal/files"
	"github.com/syvoray/sfm/server/internal/httpapi/gen"
)

// Nodes serves /v1/spaces, /v1/folders, /v1/nodes/* and /v1/trash.
type Nodes struct{ Svc *files.Service }

// ListSpaces returns the spaces the signed-in user is a member of.
func (n Nodes) ListSpaces(ctx context.Context, _ gen.ListSpacesRequestObject) (gen.ListSpacesResponseObject, error) {
	p, err := auth.Require(ctx)
	if err != nil {
		return nil, err
	}
	spaces, err := n.Svc.Spaces(ctx, p)
	if err != nil {
		return nil, err
	}
	items := make([]gen.Space, 0, len(spaces))
	for _, s := range spaces {
		items = append(items, gen.Space{
			Id: s.ID, Kind: gen.SpaceKind(s.Kind), Name: s.Name, Role: gen.SpaceRole(s.Role),
			RootId: s.RootID, MetadataLanguage: s.MetadataLanguage,
		})
	}
	return gen.ListSpaces200JSONResponse{Items: items, NextCursor: nil}, nil
}

// CreateFolder creates a folder.
func (n Nodes) CreateFolder(ctx context.Context, req gen.CreateFolderRequestObject) (gen.CreateFolderResponseObject, error) {
	p, err := auth.Require(ctx)
	if err != nil {
		return nil, err
	}
	if req.Body == nil {
		return nil, missingBody()
	}
	v, err := n.Svc.CreateFolder(ctx, p, req.Body.ParentId, req.Body.Name)
	if err != nil {
		return nil, err
	}
	return gen.CreateFolder201JSONResponse(nodeOf(v, false)), nil
}

// GetNode returns a folder or file with its ancestors.
func (n Nodes) GetNode(ctx context.Context, req gen.GetNodeRequestObject) (gen.GetNodeResponseObject, error) {
	p, err := auth.Require(ctx)
	if err != nil {
		return nil, err
	}
	v, err := n.Svc.View(ctx, p, req.Id)
	if err != nil {
		return nil, err
	}
	return gen.GetNode200JSONResponse(nodeOf(v, true)), nil
}

// UpdateNode renames or moves a node.
func (n Nodes) UpdateNode(ctx context.Context, req gen.UpdateNodeRequestObject) (gen.UpdateNodeResponseObject, error) {
	p, err := auth.Require(ctx)
	if err != nil {
		return nil, err
	}
	if req.Body == nil {
		return nil, missingBody()
	}
	v, err := n.Svc.Update(ctx, p, req.Id, req.Body.Name, req.Body.ParentId)
	if err != nil {
		return nil, err
	}
	return gen.UpdateNode200JSONResponse(nodeOf(v, false)), nil
}

// TrashNode moves a node and its content to the trash.
func (n Nodes) TrashNode(ctx context.Context, req gen.TrashNodeRequestObject) (gen.TrashNodeResponseObject, error) {
	p, err := auth.Require(ctx)
	if err != nil {
		return nil, err
	}
	if err := n.Svc.Trash(ctx, p, req.Id); err != nil {
		return nil, err
	}
	return gen.TrashNode204Response{}, nil
}

// ListNodeChildren lists the live children of a folder.
func (n Nodes) ListNodeChildren(ctx context.Context, req gen.ListNodeChildrenRequestObject) (gen.ListNodeChildrenResponseObject, error) {
	p, err := auth.Require(ctx)
	if err != nil {
		return nil, err
	}
	limit, err := pageLimit(req.Params.Limit)
	if err != nil {
		return nil, err
	}
	page, err := n.Svc.Children(ctx, p, req.Id, string(deref(req.Params.Sort)), limit, deref(req.Params.Cursor))
	if err != nil {
		return nil, err
	}
	return gen.ListNodeChildren200JSONResponse(nodePageOf(page)), nil
}

// CopyNode copies a file, or a folder with its live content.
func (n Nodes) CopyNode(ctx context.Context, req gen.CopyNodeRequestObject) (gen.CopyNodeResponseObject, error) {
	p, err := auth.Require(ctx)
	if err != nil {
		return nil, err
	}
	b := req.Body
	if b == nil {
		return nil, missingBody()
	}
	v, err := n.Svc.Copy(ctx, p, req.Id, b.ParentId, deref(b.Name), string(deref(b.OnConflict)))
	if err != nil {
		return nil, err
	}
	return gen.CopyNode201JSONResponse(nodeOf(v, false)), nil
}

// RestoreNode takes a node out of the trash.
func (n Nodes) RestoreNode(ctx context.Context, req gen.RestoreNodeRequestObject) (gen.RestoreNodeResponseObject, error) {
	p, err := auth.Require(ctx)
	if err != nil {
		return nil, err
	}
	v, err := n.Svc.Restore(ctx, p, req.Id)
	if err != nil {
		return nil, err
	}
	return gen.RestoreNode200JSONResponse(nodeOf(v, false)), nil
}

// ListTrash lists what the user put in the trash.
func (n Nodes) ListTrash(ctx context.Context, req gen.ListTrashRequestObject) (gen.ListTrashResponseObject, error) {
	p, err := auth.Require(ctx)
	if err != nil {
		return nil, err
	}
	limit, err := pageLimit(req.Params.Limit)
	if err != nil {
		return nil, err
	}
	page, err := n.Svc.Trashed(ctx, p, limit, deref(req.Params.Cursor))
	if err != nil {
		return nil, err
	}
	return gen.ListTrash200JSONResponse(nodePageOf(page)), nil
}

// PurgeTrashedNode permanently deletes a trashed node.
func (n Nodes) PurgeTrashedNode(ctx context.Context, req gen.PurgeTrashedNodeRequestObject) (gen.PurgeTrashedNodeResponseObject, error) {
	p, err := auth.Require(ctx)
	if err != nil {
		return nil, err
	}
	if err := n.Svc.Purge(ctx, p, req.Id); err != nil {
		return nil, err
	}
	return gen.PurgeTrashedNode204Response{}, nil
}

// nodeOf converts a node view; ancestors appear only when asked (GET /v1/nodes/{id}).
func nodeOf(v files.NodeView, withAncestors bool) gen.Node {
	out := gen.Node{
		Id: v.ID, SpaceId: v.SpaceID, ParentId: v.ParentID, Kind: gen.NodeKind(v.Kind), Name: v.Name,
		Size: v.Size, Mime: v.MIME, CurrentVersionId: v.CurrentVersionID, CreatedBy: v.CreatedBy,
		CreatedAt: v.CreatedAt, UpdatedAt: v.UpdatedAt, TrashedAt: v.TrashedAt,
	}
	if withAncestors {
		refs := make([]gen.NodeRef, 0, len(v.Ancestors))
		for _, a := range v.Ancestors {
			refs = append(refs, gen.NodeRef{Id: a.ID, Name: a.Name})
		}
		out.Ancestors = &refs
	}
	return out
}

// nodePageOf converts a page of nodes. Only the children listing fills NodeView.File, so only
// its files carry file.
func nodePageOf(page files.Page[files.NodeView]) gen.NodePage {
	items := make([]gen.Node, 0, len(page.Items))
	for _, v := range page.Items {
		n := nodeOf(v, false)
		if v.File != nil {
			f := toFile(*v.File)
			n.File = &f
		}
		items = append(items, n)
	}
	return gen.NodePage{Items: items, NextCursor: nextCursor(page.NextCursor)}
}
