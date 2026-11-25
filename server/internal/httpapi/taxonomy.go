// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package httpapi

import (
	"context"

	"github.com/syvoray/sfm/server/internal/analysis"
	"github.com/syvoray/sfm/server/internal/apperr"
	"github.com/syvoray/sfm/server/internal/auth"
	"github.com/syvoray/sfm/server/internal/httpapi/gen"
)

// Taxonomy serves GET /v1/taxonomy (any signed-in user) and PUT /v1/admin/taxonomy (admins only).
type Taxonomy struct{ Analyses *analysis.Store }

func (h Taxonomy) GetTaxonomy(ctx context.Context, _ gen.GetTaxonomyRequestObject) (gen.GetTaxonomyResponseObject, error) {
	if _, err := auth.Require(ctx); err != nil {
		return nil, err
	}
	if h.Analyses == nil {
		return nil, apperr.New(apperr.Unavailable, "pipeline_unavailable", "this server runs without the ingestion pipeline")
	}
	cats, err := h.Analyses.Taxonomy(ctx)
	if err != nil {
		return nil, err
	}
	return gen.GetTaxonomy200JSONResponse(taxonomyToAPI(cats)), nil
}

func (h Taxonomy) ReplaceTaxonomy(ctx context.Context, req gen.ReplaceTaxonomyRequestObject) (gen.ReplaceTaxonomyResponseObject, error) {
	if _, err := auth.RequireAdmin(ctx); err != nil {
		return nil, err
	}
	if h.Analyses == nil {
		return nil, apperr.New(apperr.Unavailable, "pipeline_unavailable", "this server runs without the ingestion pipeline")
	}
	var cats []analysis.Category
	if req.Body != nil {
		for _, c := range req.Body.Categories {
			cats = append(cats, analysis.Category{Key: c.Key, Label: c.Label, Description: deref(c.Description)})
		}
	}
	stored, err := h.Analyses.ReplaceTaxonomy(ctx, cats)
	if err != nil {
		return nil, err
	}
	return gen.ReplaceTaxonomy200JSONResponse(taxonomyToAPI(stored)), nil
}

func taxonomyToAPI(cats []analysis.Category) gen.Taxonomy {
	out := gen.Taxonomy{Categories: make([]gen.TaxonomyCategory, 0, len(cats))}
	for _, c := range cats {
		tc := gen.TaxonomyCategory{Key: c.Key, Label: c.Label}
		if c.Description != "" {
			tc.Description = ptr(c.Description)
		}
		out.Categories = append(out.Categories, tc)
	}
	return out
}
