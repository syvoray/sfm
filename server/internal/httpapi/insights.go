// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package httpapi

import (
	"context"
	"time"

	"github.com/google/uuid"
	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/syvoray/sfm/server/internal/analysis"
	"github.com/syvoray/sfm/server/internal/apperr"
	"github.com/syvoray/sfm/server/internal/auth"
	"github.com/syvoray/sfm/server/internal/files"
	"github.com/syvoray/sfm/server/internal/httpapi/gen"
	"github.com/syvoray/sfm/server/internal/pipeline"
)

// Insights serves GET /v1/files/{id}/text and /transcript, POST /v1/files/{id}/reanalyze and
// PATCH /v1/files/{id}/analysis, all on the file's current version. Reading needs AccessRead,
// the other two AccessWrite. Errors: the file's NotFound; not_a_file (Invalid) for a folder;
// text_not_available and transcript_not_available (NotFound) while the artifact does not exist;
// invalid_scope (Invalid); and analysis.Store.Correct's codes. A write on a file in the trash is
// the file's NotFound, as in package files; a server built without the pipeline answers 503
// pipeline_unavailable.
type Insights struct {
	Files     *files.Service
	Artifacts *pipeline.Artifacts
	Analyses  *analysis.Store
	Ingest    *pipeline.Ingest
}

// current authorizes the principal on the file id and returns it with its current version.
func (h Insights) current(ctx context.Context, id uuid.UUID, need files.Access) (files.Node, files.Version, error) {
	if h.Files == nil || h.Artifacts == nil || h.Analyses == nil || h.Ingest == nil {
		return files.Node{}, files.Version{}, apperr.New(apperr.Unavailable, "pipeline_unavailable", "this server runs without the ingestion pipeline")
	}
	p, err := auth.Require(ctx)
	if err != nil {
		return files.Node{}, files.Version{}, err
	}
	n, err := h.Files.Authorize(ctx, p, id, need)
	if err != nil {
		return files.Node{}, files.Version{}, err
	}
	if need == files.AccessWrite && n.TrashedAt != nil {
		return files.Node{}, files.Version{}, apperr.New(apperr.NotFound, "node_not_found", "no such file or folder")
	}
	if n.Kind != files.KindFile {
		return files.Node{}, files.Version{}, apperr.New(apperr.Invalid, "not_a_file", "this works on files only")
	}
	v, err := h.Files.CurrentVersion(ctx, id)
	if err != nil {
		return files.Node{}, files.Version{}, err
	}
	return n, v, nil
}

// GetFileText returns the text extracted from the file's current version, page by page.
func (h Insights) GetFileText(ctx context.Context, req gen.GetFileTextRequestObject) (gen.GetFileTextResponseObject, error) {
	_, v, err := h.current(ctx, req.Id, files.AccessRead)
	if err != nil {
		return nil, err
	}
	var doc pipeline.TextDoc
	found, err := h.Artifacts.Get(ctx, v.ID, pipeline.ArtifactText, &doc)
	if err != nil {
		return nil, err
	}
	if !found {
		return nil, apperr.New(apperr.NotFound, "text_not_available", "no text has been extracted from this file")
	}
	pages := make([]gen.ExtractedPage, 0, len(doc.Pages))
	for _, p := range doc.Pages {
		pages = append(pages, gen.ExtractedPage{Page: int32(p.Page), Text: p.Text, NeedsVision: p.NeedsVision})
	}
	return gen.GetFileText200JSONResponse{Pages: pages, Truncated: doc.Truncated}, nil
}

// GetFileTranscript returns the timed transcript of the file's current version.
func (h Insights) GetFileTranscript(ctx context.Context, req gen.GetFileTranscriptRequestObject) (gen.GetFileTranscriptResponseObject, error) {
	_, v, err := h.current(ctx, req.Id, files.AccessRead)
	if err != nil {
		return nil, err
	}
	var tr pipeline.Transcript
	found, err := h.Artifacts.Get(ctx, v.ID, pipeline.ArtifactTranscript, &tr)
	if err != nil {
		return nil, err
	}
	if !found {
		return nil, apperr.New(apperr.NotFound, "transcript_not_available", "this file has no transcript")
	}
	segments := make([]gen.TranscriptSegment, 0, len(tr.Segments))
	for _, s := range tr.Segments {
		segments = append(segments, gen.TranscriptSegment{StartMs: s.StartMS, EndMs: s.EndMS, Text: s.Text})
	}
	return gen.GetFileTranscript200JSONResponse{Language: tr.Language, Segments: segments}, nil
}

// ReanalyzeFile: no body or scope "analysis" is Reanalyze(all=false); "all" is Reanalyze(all=true). 202.
func (h Insights) ReanalyzeFile(ctx context.Context, req gen.ReanalyzeFileRequestObject) (gen.ReanalyzeFileResponseObject, error) {
	n, _, err := h.current(ctx, req.Id, files.AccessWrite)
	if err != nil {
		return nil, err
	}
	all := false
	if req.Body != nil && req.Body.Scope != nil {
		switch string(*req.Body.Scope) {
		case "analysis":
		case "all":
			all = true
		default: // the server does not validate bodies against the contract
			return nil, apperr.New(apperr.Invalid, "invalid_scope", `scope is "analysis" or "all"`)
		}
	}
	if err := h.Ingest.Reanalyze(ctx, n.ID, all); err != nil {
		return nil, err
	}
	return gen.ReanalyzeFile202Response{}, nil
}

// UpdateFileAnalysis applies analysis.Store.Correct and, when the patch sets category, copies the
// stored category to the version with files.SetCategory.
func (h Insights) UpdateFileAnalysis(ctx context.Context, req gen.UpdateFileAnalysisRequestObject) (gen.UpdateFileAnalysisResponseObject, error) {
	n, v, err := h.current(ctx, req.Id, files.AccessWrite)
	if err != nil {
		return nil, err
	}
	var c analysis.Correction
	if b := req.Body; b != nil {
		c = analysis.Correction{Title: b.Title, Summary: b.Summary, Category: b.Category, DocType: b.DocType, SuggestedName: b.SuggestedName}
	}
	d, err := h.Analyses.Correct(ctx, n.SpaceID, n.ID, v.ID, c)
	if err != nil {
		return nil, err
	}
	if c.Category != nil {
		var category *string
		if d.Category != "" {
			category = ptr(d.Category)
		}
		if err := h.Files.SetCategory(ctx, v.ID, category); err != nil {
			return nil, err
		}
	}
	return gen.UpdateFileAnalysis200JSONResponse(analysisToAPI(d)), nil
}

// analysisToAPI converts an analysis: nil lists become empty arrays, dates are YYYY-MM-DD.
func analysisToAPI(d analysis.Details) gen.Analysis {
	keyDates := make([]gen.KeyDate, 0, len(d.KeyDates))
	for _, k := range d.KeyDates {
		if t, err := time.Parse(time.DateOnly, k.Date); err == nil { // stored dates were checked already
			keyDates = append(keyDates, gen.KeyDate{Date: openapi_types.Date{Time: t}, Label: k.Label})
		}
	}
	amounts := make([]gen.Amount, 0, len(d.Amounts))
	for _, a := range d.Amounts {
		amounts = append(amounts, gen.Amount{Value: a.Value, Currency: a.Currency, Label: a.Label})
	}
	fields := make([]gen.AnalysisUserFields, 0, len(d.UserFields))
	for _, f := range d.UserFields {
		fields = append(fields, gen.AnalysisUserFields(f))
	}
	return gen.Analysis{
		VersionId: d.VersionID, Title: d.Title, Summary: d.Summary, Category: d.Category, DocType: d.DocType,
		Language: d.Language, KeyDates: keyDates, Amounts: amounts, Sensitivity: gen.AnalysisSensitivity(d.Sensitivity),
		SuggestedName: d.SuggestedName, Confidence: d.Confidence, Model: d.Model, UserFields: fields, UpdatedAt: d.UpdatedAt,
		Entities: gen.Entities{
			People: orEmpty(d.Entities.People), Organizations: orEmpty(d.Entities.Organizations),
			Places: orEmpty(d.Entities.Places), Products: orEmpty(d.Entities.Products),
		},
	}
}

// analysisOf is the API form of a file's analysis, nil when it has none.
func analysisOf(d *analysis.Details) *gen.Analysis {
	if d == nil {
		return nil
	}
	return ptr(analysisToAPI(*d))
}

func orEmpty(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

func ptr[T any](v T) *T { return &v }

// ReanalyzeFiles serves POST /v1/admin/reanalyze. auth.RequireAdmin comes first (a user who is not
// an admin gets 403); then Ingest.ReanalyzeFiles with the body's space_id and category: 200 and the
// estimate with dry_run, else 202, the estimate and queued. dry_run is true unless the body says
// false: the server does not validate bodies, and an absent field must never queue work.
func (h Insights) ReanalyzeFiles(ctx context.Context, req gen.ReanalyzeFilesRequestObject) (gen.ReanalyzeFilesResponseObject, error) {
	if _, err := auth.RequireAdmin(ctx); err != nil {
		return nil, err
	}
	if h.Ingest == nil {
		return nil, apperr.New(apperr.Unavailable, "pipeline_unavailable", "this server runs without the ingestion pipeline")
	}
	var f pipeline.ReanalyzeFilter
	dryRun := true
	if b := req.Body; b != nil {
		f = pipeline.ReanalyzeFilter{SpaceID: b.SpaceId, Category: b.Category}
		dryRun = b.DryRun == nil || *b.DryRun
	}
	est, queued, err := h.Ingest.ReanalyzeFiles(ctx, f, dryRun)
	if err != nil {
		return nil, err
	}
	out := gen.ReanalyzeEstimate{Files: est.Files, Calls: est.Calls, InputTokens: est.InputTokens, External: est.External}
	if dryRun {
		return gen.ReanalyzeFiles200JSONResponse(out), nil
	}
	out.Queued = &queued
	return gen.ReanalyzeFiles202JSONResponse(out), nil
}
