// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

// Package evalset is the versioned set of sample files that measures the classification of the
// analyze stage when its prompt, its model or its provider changes (spec §18). It builds the same
// request the pipeline builds and scores the model's replies; it never runs in CI.
package evalset

import (
	"context"
	"embed"
	"encoding/json"
	"fmt"
	"io"
	"path"
	"strings"
	"time"

	"github.com/syvoray/sfm/server/internal/ai"
	"github.com/syvoray/sfm/server/internal/analysis"
	"github.com/syvoray/sfm/server/internal/notes"
	"github.com/syvoray/sfm/server/internal/pipeline"
)

//go:embed cases.json files
var data embed.FS

// Case is one sample file with the expected classification.
type Case struct {
	File     string   `json:"file"`               // under files/
	Category string   `json:"category"`           // expected taxonomy key
	AnyTags  []string `json:"any_tags,omitempty"` // a hit when a returned tag contains one of them, ignoring case
	Note     string   `json:"note,omitempty"`     // an owner's note sent with the file
	Language string   `json:"language"`           // the metadata language of the prompt
}

type Set struct{ Cases []Case }

// Default is the versioned set: cases.json and files/, embedded with go:embed.
func Default() (Set, error) {
	raw, err := data.ReadFile("cases.json")
	if err != nil {
		return Set{}, fmt.Errorf("evalset: %w", err)
	}
	var s Set
	if err := json.Unmarshal(raw, &s.Cases); err != nil {
		return Set{}, fmt.Errorf("evalset: cases.json: %w", err)
	}
	return s, nil
}

// noteDate is when the note of a case was written.
var noteDate = time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC)

// Request builds the production analysis request for c with the default taxonomy and no top tags.
func (s Set) Request(c Case) (ai.ChatRequest, error) {
	content, err := data.ReadFile(path.Join("files", c.File))
	if err != nil {
		return ai.ChatRequest{}, fmt.Errorf("evalset: %w", err)
	}
	ext := strings.TrimPrefix(path.Ext(c.File), ".")
	mime := "text/plain"
	if ext == "md" {
		mime = "text/markdown"
	}
	in := pipeline.AnalysisInput{
		FileName: c.File, Path: "/" + c.File, Language: c.Language, Taxonomy: analysis.DefaultTaxonomy(),
		Probe:   pipeline.Probe{MediaKind: "document", MIME: mime, Extension: ext},
		Content: string(content),
	}
	if c.Note != "" {
		in.Notes = []notes.Note{{Kind: notes.KindText, Text: c.Note, CreatedAt: noteDate}}
	}
	return pipeline.BuildAnalysisRequest(in), nil
}

// Classifier answers one analysis request with the model's JSON reply.
type Classifier interface {
	Classify(ctx context.Context, req ai.ChatRequest) (json.RawMessage, error)
}

type Outcome struct {
	File    string
	Want    string
	Got     string
	Tags    []string
	TagCase bool // the case lists AnyTags
	TagHit  bool
	Err     string
}

type Report struct {
	Outcomes  []Outcome
	Correct   int
	Total     int
	Errors    int
	Accuracy  float64 // Correct / Total; an error counts as wrong
	TagHits   int
	TagCases  int
	Confusion map[string]map[string]int // want -> got -> count, wrong answers only
}

func Score(outcomes []Outcome) Report {
	r := Report{Outcomes: outcomes, Total: len(outcomes), Confusion: map[string]map[string]int{}}
	for _, o := range outcomes {
		if o.Err != "" {
			r.Errors++
		}
		if o.Err == "" && o.Got == o.Want {
			r.Correct++
		} else {
			if r.Confusion[o.Want] == nil {
				r.Confusion[o.Want] = map[string]int{}
			}
			r.Confusion[o.Want][o.Got]++
		}
		if o.TagCase {
			r.TagCases++
			if o.TagHit {
				r.TagHits++
			}
		}
	}
	if r.Total > 0 {
		r.Accuracy = float64(r.Correct) / float64(r.Total)
	}
	return r
}

// Write prints one line per case ("ok" or "MISS", file, want, got, tags) and then
// "accuracy <correct>/<total> (<percent>%), tags <hits>/<cases>, errors <n>".
func (r Report) Write(w io.Writer) {
	for _, o := range r.Outcomes {
		mark := "ok"
		if o.Err != "" || o.Got != o.Want {
			mark = "MISS"
		}
		line := fmt.Sprintf("%-4s %s want=%s got=%s tags=%s", mark, o.File, o.Want, o.Got, strings.Join(o.Tags, ","))
		if o.Err != "" {
			line += " error=" + o.Err
		}
		_, _ = fmt.Fprintln(w, line)
	}
	percent := 0.0
	if r.Total > 0 {
		percent = 100 * float64(r.Correct) / float64(r.Total)
	}
	_, _ = fmt.Fprintf(w, "accuracy %d/%d (%.1f%%), tags %d/%d, errors %d\n", r.Correct, r.Total, percent, r.TagHits, r.TagCases, r.Errors)
}

// Run sends the cases one at a time and scores each reply with pipeline.CleanReply. A failed case is
// an Outcome with Err; Run itself fails only when ctx ends.
func Run(ctx context.Context, s Set, c Classifier) (Report, error) {
	var keys []string
	for _, cat := range analysis.DefaultTaxonomy() {
		keys = append(keys, cat.Key)
	}
	outcomes := make([]Outcome, 0, len(s.Cases))
	for _, cs := range s.Cases {
		if err := ctx.Err(); err != nil {
			return Report{}, err
		}
		o := Outcome{File: cs.File, Want: cs.Category, TagCase: len(cs.AnyTags) > 0}
		if err := classify(ctx, s, c, cs, keys, &o); err != nil {
			if ctx.Err() != nil {
				return Report{}, ctx.Err()
			}
			o.Err = err.Error()
		}
		outcomes = append(outcomes, o)
	}
	return Score(outcomes), nil
}

// classify fills o from the model's answer for one case.
func classify(ctx context.Context, s Set, c Classifier, cs Case, keys []string, o *Outcome) error {
	req, err := s.Request(cs)
	if err != nil {
		return err
	}
	raw, err := c.Classify(ctx, req)
	if err != nil {
		return err
	}
	var reply pipeline.AnalysisReply
	if err := json.Unmarshal(raw, &reply); err != nil {
		return fmt.Errorf("the reply does not decode: %w", err)
	}
	res := pipeline.CleanReply(reply, cs.File, keys)
	o.Got, o.Tags = res.Category, res.Tags
	for _, tag := range res.Tags {
		for _, want := range cs.AnyTags {
			if strings.Contains(strings.ToLower(tag), strings.ToLower(want)) {
				o.TagHit = true
			}
		}
	}
	return nil
}
