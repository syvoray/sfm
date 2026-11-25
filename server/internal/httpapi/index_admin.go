// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package httpapi

import (
	"context"

	"github.com/google/uuid"

	"github.com/syvoray/sfm/server/internal/apperr"
	"github.com/syvoray/sfm/server/internal/auth"
	"github.com/syvoray/sfm/server/internal/httpapi/gen"
	"github.com/syvoray/sfm/server/internal/index"
)

// IndexService is what the index admin routes need. *index.Manager satisfies it.
type IndexService interface {
	Status(ctx context.Context) (index.Status, error)
	RequestReindex(ctx context.Context, o index.ReindexOptions) error
}

// IndexAdmin serves getIndexStatus and startReindex, for admins only.
type IndexAdmin struct{ Index IndexService }

func (h IndexAdmin) admin(ctx context.Context) error {
	if _, err := auth.RequireAdmin(ctx); err != nil {
		return err
	}
	if h.Index == nil {
		return apperr.New(apperr.Unavailable, "index_unavailable", "this server runs without the search index")
	}
	return nil
}

func (h IndexAdmin) GetIndexStatus(ctx context.Context, _ gen.GetIndexStatusRequestObject) (gen.GetIndexStatusResponseObject, error) {
	if err := h.admin(ctx); err != nil {
		return nil, err
	}
	st, err := h.Index.Status(ctx)
	if err != nil {
		return nil, err
	}
	return gen.GetIndexStatus200JSONResponse(indexStatusToAPI(st)), nil
}

// StartReindex records the request and answers 202 with the status; the worker starts the reindex
// within one maintenance tick (10 s). 409 reindex_running while a target is being built.
func (h IndexAdmin) StartReindex(ctx context.Context, req gen.StartReindexRequestObject) (gen.StartReindexResponseObject, error) {
	if err := h.admin(ctx); err != nil {
		return nil, err
	}
	var o index.ReindexOptions
	if req.Body != nil && req.Body.Quantization != nil {
		switch q := string(*req.Body.Quantization); q {
		case "scalar", "binary", "none":
			o.Quantization = q
		default:
			return nil, apperr.New(apperr.Invalid, "quantization_invalid", "the quantization is scalar, binary or none")
		}
	}
	if err := h.Index.RequestReindex(ctx, o); err != nil {
		return nil, err
	}
	st, err := h.Index.Status(ctx)
	if err != nil {
		return nil, err
	}
	return gen.StartReindex202JSONResponse(indexStatusToAPI(st)), nil
}

// indexStatusToAPI converts the index status: the model only for a target that has one, the
// activation only for an active or retiring target, the required reindex only when there is one.
func indexStatusToAPI(st index.Status) gen.IndexStatus {
	out := gen.IndexStatus{
		State: gen.IndexStatusState(st.State), Coverage: st.Coverage, Targets: make([]gen.IndexTarget, 0, len(st.Targets)),
		Estimate: gen.IndexEstimate{Points: st.Estimate.Points, Tokens: st.Estimate.Tokens, Calls: st.Estimate.Calls},
	}
	if st.ReindexRequired != "" {
		r := gen.IndexStatusReindexRequired(st.ReindexRequired)
		out.ReindexRequired = &r
	}
	for _, t := range st.Targets {
		it := gen.IndexTarget{
			Id: t.ID, State: gen.IndexTargetState(t.State), Fingerprint: t.Fingerprint, Dimension: t.Model.Dimension,
			Quantization: gen.IndexTargetQuantization(t.Quantization), Coverage: t.Coverage,
			Points: t.PointsTotal, DensePoints: t.PointsDense, CursorLag: t.CursorLag,
			Filled: t.Filled, DenseBlocked: t.DenseBlocked, CreatedAt: t.CreatedAt,
		}
		if t.Model.ID != uuid.Nil {
			family := t.Model.Family
			it.EmbedModel = &family
		}
		if t.State == index.StateActive || t.State == index.StateRetiring {
			at := t.ActivatedAt
			it.ActivatedAt = &at
		}
		out.Targets = append(out.Targets, it)
	}
	return out
}
