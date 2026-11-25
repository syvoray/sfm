// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package httpapi

import (
	"context"
	"fmt"
	"unicode/utf8"

	"github.com/syvoray/sfm/server/internal/apperr"
	"github.com/syvoray/sfm/server/internal/auth"
	"github.com/syvoray/sfm/server/internal/httpapi/gen"
	"github.com/syvoray/sfm/server/internal/search"
)

// Bounds of the search routes in the contract. No request validator runs before the handlers, so
// they enforce them: 422 invalid_limit, query_too_long and too_many_spaces; the filters' bounds are
// search.FiltersFromAPI's (filters_invalid) and the cursor's search's (cursor_invalid).
const (
	defaultSuggestLimit = 8
	maxSuggestLimit     = 20
	maxSuggestText      = 200 // characters of q
	defaultSimilarLimit = 10
	maxSimilarLimit     = 50
	maxSearchLimit      = 50 // the default, 20, is the search service's
	maxSearchQuery      = 1000
	maxSearchSpaces     = 50
)

// queryTooLong is the problem of a text longer than the contract allows.
func queryTooLong(what string, most int) error {
	return apperr.New(apperr.Invalid, "query_too_long", fmt.Sprintf("%s has more than %d characters", what, most))
}

// Search serves searchFiles, suggestFiles and listSimilarFiles. Files are converted with toFile.
type Search struct {
	Service *search.Service
}

func (h Search) caller(ctx context.Context) (auth.Principal, error) {
	p, err := auth.Require(ctx)
	if err != nil {
		return auth.Principal{}, err
	}
	if h.Service == nil {
		return auth.Principal{}, apperr.New(apperr.Unavailable, "search_unavailable", "search is not configured")
	}
	return p, nil
}

func (h Search) SearchFiles(ctx context.Context, req gen.SearchFilesRequestObject) (gen.SearchFilesResponseObject, error) {
	p, err := h.caller(ctx)
	if err != nil {
		return nil, err
	}
	in, err := searchRequest(req.Body)
	if err != nil {
		return nil, err
	}
	res, err := h.Service.Search(ctx, p, in)
	if err != nil {
		return nil, err
	}
	return gen.SearchFiles200JSONResponse(searchResponse(res, toFile)), nil
}

func (h Search) SuggestFiles(ctx context.Context, req gen.SuggestFilesRequestObject) (gen.SuggestFilesResponseObject, error) {
	p, err := h.caller(ctx)
	if err != nil {
		return nil, err
	}
	if utf8.RuneCountInString(req.Params.Q) > maxSuggestText {
		return nil, queryTooLong("the text", maxSuggestText)
	}
	limit, err := limitWithin(req.Params.Limit, defaultSuggestLimit, maxSuggestLimit)
	if err != nil {
		return nil, err
	}
	views, err := h.Service.Suggest(ctx, p, req.Params.Q, limit)
	if err != nil {
		return nil, err
	}
	items := make([]gen.File, 0, len(views))
	for _, v := range views {
		items = append(items, toFile(v))
	}
	return gen.SuggestFiles200JSONResponse{Items: items, NextCursor: nil}, nil
}

func (h Search) ListSimilarFiles(ctx context.Context, req gen.ListSimilarFilesRequestObject) (gen.ListSimilarFilesResponseObject, error) {
	p, err := h.caller(ctx)
	if err != nil {
		return nil, err
	}
	limit, err := limitWithin(req.Params.Limit, defaultSimilarLimit, maxSimilarLimit)
	if err != nil {
		return nil, err
	}
	res, err := h.Service.Similar(ctx, p, req.Id, limit)
	if err != nil {
		return nil, err
	}
	return gen.ListSimilarFiles200JSONResponse(searchResponse(res, toFile)), nil
}

// searchRequest converts the body of searchFiles within the contract's bounds; "understand": false
// asks for no inference.
func searchRequest(b *gen.SearchRequest) (search.Request, error) {
	var in search.Request
	if b == nil {
		return in, nil
	}
	if utf8.RuneCountInString(b.Query) > maxSearchQuery {
		return search.Request{}, queryTooLong("the query", maxSearchQuery)
	}
	in.Query = b.Query
	if b.Filters != nil {
		var err error
		if in.Filters, err = search.FiltersFromAPI(*b.Filters); err != nil {
			return search.Request{}, err
		}
	}
	if b.SpaceIds != nil {
		if len(*b.SpaceIds) > maxSearchSpaces {
			return search.Request{}, apperr.New(apperr.Invalid, "too_many_spaces", fmt.Sprintf("search at most %d spaces at a time", maxSearchSpaces))
		}
		in.SpaceIDs = *b.SpaceIds
	}
	var err error
	if in.Limit, err = limitWithin(b.Limit, 0, maxSearchLimit); err != nil { // 0: the service's default
		return search.Request{}, err
	}
	in.Cursor = deref(b.Cursor)
	in.SkipUnderstanding = b.Understand != nil && !*b.Understand
	return in, nil
}
