// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

// Package analysis keeps what the analyze stage concluded about each file (title, summary,
// category, entities and the rest), the fields the user corrected by hand, which no later analysis
// overwrites, and the taxonomy of categories.
//
// It does not import files: files.FileView carries a *Details (P05 Task 17). The callers copy the
// category to file_versions.category with files.Service.SetCategory after the commit.
package analysis

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/syvoray/sfm/server/internal/apperr"
	"github.com/syvoray/sfm/server/internal/changes"
	"github.com/syvoray/sfm/server/internal/store"
	"github.com/syvoray/sfm/server/internal/store/db"
)

type Entities struct {
	People        []string `json:"people"`
	Organizations []string `json:"organizations"`
	Places        []string `json:"places"`
	Products      []string `json:"products"`
}

type KeyDate struct {
	Date  string `json:"date"` // YYYY-MM-DD
	Label string `json:"label"`
}

type Amount struct {
	Value    float64 `json:"value"`
	Currency string  `json:"currency"`
	Label    string  `json:"label"`
}

type Analysis struct {
	NodeID        uuid.UUID
	VersionID     uuid.UUID
	Title         string
	Summary       string
	Category      string // taxonomy key
	DocType       string
	Language      string
	Entities      Entities
	KeyDates      []KeyDate // {Date string (YYYY-MM-DD); Label string}
	Amounts       []Amount  // {Value float64; Currency string; Label string}
	Sensitivity   string    // none | personal | financial | health | credentials
	SuggestedName string
	Model         string
	UpdatedAt     time.Time
}

// Store reads and writes the analyses table and the taxonomy setting.
type Store struct {
	st *store.Store
}

func NewStore(st *store.Store) *Store { return &Store{st: st} }

// Details is an analysis plus what only the API and the pipeline need.
type Details struct {
	Analysis
	Confidence      float64
	UserFields      []string // corrected by hand, sorted: category, doc_type, suggested_name, summary, title
	PipelineVersion int
}

// Get returns the analysis of a file; found is false when it has none.
func (s *Store) Get(ctx context.Context, nodeID uuid.UUID) (Analysis, bool, error) {
	d, found, err := s.Details(ctx, nodeID)
	return d.Analysis, found, err
}

// Details is Get with the confidence, the corrected fields and the pipeline version.
func (s *Store) Details(ctx context.Context, nodeID uuid.UUID) (Details, bool, error) {
	row, err := s.st.Queries().GetAnalysis(ctx, nodeID)
	if errors.Is(err, pgx.ErrNoRows) {
		return Details{}, false, nil
	}
	if err != nil {
		return Details{}, false, fmt.Errorf("analysis: get: %w", err)
	}
	d, err := fromRow(row)
	return d, err == nil, err
}

// DetailsMany returns the analyses of the nodes that have one.
func (s *Store) DetailsMany(ctx context.Context, nodeIDs []uuid.UUID) (map[uuid.UUID]Details, error) {
	rows, err := s.st.Queries().ListAnalysesByNodes(ctx, nodeIDs)
	if err != nil {
		return nil, fmt.Errorf("analysis: list: %w", err)
	}
	out := make(map[uuid.UUID]Details, len(rows))
	for _, row := range rows {
		d, err := fromRow(row)
		if err != nil {
			return nil, err
		}
		out[row.NodeID] = d
	}
	return out, nil
}

// Result is what the analyze stage produced. Tags are applied with files.SetAITags, not stored here.
type Result struct {
	Title, Summary, Category, DocType, Language string
	Entities                                    Entities
	KeyDates                                    []KeyDate
	Amounts                                     []Amount
	Sensitivity                                 string
	SuggestedName                               string
	Confidence                                  float64
	Tags                                        []string
	Model                                       string
	PipelineVersion                             int
	// Started is when the run that produced r began, by the database clock (zero: unknown). A
	// stored analysis from a run that began later is kept: SaveModel returns ErrStale.
	Started time.Time
}

// ErrStale is SaveModel's answer when the stored analysis comes from a run that began later.
var ErrStale = errors.New("analysis: a newer analysis is stored")

// SaveModel stores r as the analysis of (nodeID, versionID) inside tx, keeps every field the user
// corrected, and appends changes.AnalysisChanged. ErrStale, with nothing written, when the stored
// analysis comes from a run that began after r's.
func (s *Store) SaveModel(ctx context.Context, tx pgx.Tx, spaceID, nodeID, versionID uuid.UUID, r Result) (Details, error) {
	entities, err := json.Marshal(r.Entities)
	if err != nil {
		return Details{}, fmt.Errorf("analysis: entities: %w", err)
	}
	keyDates, err := json.Marshal(r.KeyDates)
	if err != nil {
		return Details{}, fmt.Errorf("analysis: key dates: %w", err)
	}
	amounts, err := json.Marshal(r.Amounts) // a NaN or infinite value fails here, not in the table
	if err != nil {
		return Details{}, fmt.Errorf("analysis: amounts: %w", err)
	}
	row, err := db.New(tx).SaveModelAnalysis(ctx, db.SaveModelAnalysisParams{
		NodeID: nodeID, VersionID: versionID, Title: r.Title, Summary: r.Summary, Category: r.Category,
		DocType: r.DocType, Language: r.Language, Entities: entities, KeyDates: keyDates, Amounts: amounts,
		Sensitivity: r.Sensitivity, SuggestedName: r.SuggestedName, Confidence: r.Confidence, Model: r.Model,
		PipelineVersion: int32(r.PipelineVersion), AnalyzedFrom: started(r.Started),
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return Details{}, ErrStale
	}
	if err != nil {
		return Details{}, fmt.Errorf("analysis: save: %w", err)
	}
	if _, err := changes.Append(ctx, tx, spaceID, nodeID, changes.AnalysisChanged); err != nil {
		return Details{}, err
	}
	return fromRow(row)
}

func started(t time.Time) *time.Time {
	if t.IsZero() {
		return nil
	}
	return &t
}

// Correction holds the fields set by hand; nil leaves a field alone.
type Correction struct {
	Title, Summary, Category, DocType, SuggestedName *string
}

// The longest value, in runes, a correction may set.
const (
	maxTitle   = 200
	maxSummary = 4000
	maxDocType = 80
)

// Correct validates c, applies it in its own transaction (creating the row for versionID when the
// file was never analysed), records the fields in UserFields and appends changes.AnalysisChanged.
// Errors, all apperr.Invalid: empty_correction (no field set), field_too_long (title over 200 runes,
// summary over 4000, doc_type over 80), unknown_category (not a key of the taxonomy),
// invalid_suggested_name (anything but "", which dismisses the suggestion).
func (s *Store) Correct(ctx context.Context, spaceID, nodeID, versionID uuid.UUID, c Correction) (Details, error) {
	c = Correction{Title: noNUL(c.Title), Summary: noNUL(c.Summary), Category: c.Category, DocType: noNUL(c.DocType), SuggestedName: c.SuggestedName}
	var fields []string
	for _, f := range []struct {
		name  string
		value *string
		max   int
	}{{"title", c.Title, maxTitle}, {"summary", c.Summary, maxSummary}, {"category", c.Category, 0},
		{"doc_type", c.DocType, maxDocType}, {"suggested_name", c.SuggestedName, 0}} {
		if f.value == nil {
			continue
		}
		if f.max > 0 && utf8.RuneCountInString(*f.value) > f.max {
			return Details{}, apperr.New(apperr.Invalid, "field_too_long", fmt.Sprintf("%s is longer than %d characters", f.name, f.max))
		}
		fields = append(fields, f.name)
	}
	if len(fields) == 0 {
		return Details{}, apperr.New(apperr.Invalid, "empty_correction", "the correction sets no field")
	}
	if c.SuggestedName != nil && *c.SuggestedName != "" {
		return Details{}, apperr.New(apperr.Invalid, "invalid_suggested_name", `the suggested name can only be dismissed, with ""`)
	}
	if c.Category != nil {
		cats, err := s.Taxonomy(ctx)
		if err != nil {
			return Details{}, err
		}
		if !slices.ContainsFunc(cats, func(cat Category) bool { return cat.Key == *c.Category }) {
			return Details{}, apperr.New(apperr.Invalid, "unknown_category", fmt.Sprintf("%q is not a category of the taxonomy", *c.Category))
		}
	}
	slices.Sort(fields)
	var row db.Analysis
	err := s.st.InTx(ctx, func(tx pgx.Tx, q *db.Queries) error {
		var err error
		row, err = q.CorrectAnalysis(ctx, db.CorrectAnalysisParams{
			NodeID: nodeID, VersionID: versionID, Title: c.Title, Summary: c.Summary, Category: c.Category,
			DocType: c.DocType, SuggestedName: c.SuggestedName, Fields: fields,
		})
		if err != nil {
			return fmt.Errorf("analysis: correct: %w", err)
		}
		_, err = changes.Append(ctx, tx, spaceID, nodeID, changes.AnalysisChanged)
		return err
	})
	if err != nil {
		return Details{}, err
	}
	return fromRow(row)
}

// noNUL removes the NUL characters of a corrected text, which PostgreSQL refuses.
func noNUL(s *string) *string {
	if s == nil {
		return nil
	}
	v := strings.ReplaceAll(*s, "\x00", "")
	return &v
}

// fromRow decodes a stored analysis; a list stored as JSON null comes back nil.
func fromRow(row db.Analysis) (Details, error) {
	d := Details{
		Analysis: Analysis{
			NodeID: row.NodeID, VersionID: row.VersionID, Title: row.Title, Summary: row.Summary,
			Category: row.Category, DocType: row.DocType, Language: row.Language, Sensitivity: row.Sensitivity,
			SuggestedName: row.SuggestedName, Model: row.Model, UpdatedAt: row.UpdatedAt,
		},
		Confidence: row.Confidence, UserFields: row.UserFields, PipelineVersion: int(row.PipelineVersion),
	}
	for _, f := range []struct {
		name string
		raw  []byte
		into any
	}{{"entities", row.Entities, &d.Entities}, {"key dates", row.KeyDates, &d.KeyDates}, {"amounts", row.Amounts, &d.Amounts}} {
		if err := json.Unmarshal(f.raw, f.into); err != nil {
			return Details{}, fmt.Errorf("analysis: stored %s of %s: %w", f.name, row.NodeID, err)
		}
	}
	return d, nil
}
