// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package pipeline

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/syvoray/sfm/server/internal/ai"
	"github.com/syvoray/sfm/server/internal/analysis"
	"github.com/syvoray/sfm/server/internal/extract"
	"github.com/syvoray/sfm/server/internal/files"
	"github.com/syvoray/sfm/server/internal/jobs"
	"github.com/syvoray/sfm/server/internal/notes"
	"github.com/syvoray/sfm/server/internal/store/db"
)

// Analyze is the handler of analyze jobs. Without a bound chat role it parks before reading anything.
// Otherwise it gathers the input, fits it into the chat model's context, asks for the analysis,
// stores CleanReply's result with SaveModel (fields the user corrected stay), copies the stored
// category to the version with files.SetCategory (nil for "") and applies the tags with
// files.SetAITags. It never enqueues anything. A bound model that is down parks the job too.
func (in *Ingest) Analyze(ctx context.Context, job jobs.Job) error {
	var v VersionJob
	if err := json.Unmarshal(job.Payload, &v); err != nil {
		return fmt.Errorf("analyze: payload: %w", err)
	}
	node, ver, ok, err := in.current(ctx, v)
	if err != nil || !ok {
		return err
	}
	if err := in.roleReady(ai.RoleChat); err != nil {
		return in.finish(ctx, job, v, StageAnalyze, ai.RoleChat, err)
	}
	if err := in.d.Runs.SetStage(ctx, v.VersionID, StageAnalyze, Running, ""); err != nil {
		return err
	}
	err = in.analyze(ctx, node, ver)
	if errors.Is(err, errSuperseded) {
		return in.superseded(ctx, v, StageAnalyze)
	}
	return in.finish(ctx, job, v, StageAnalyze, ai.RoleChat, err)
}

// analyze runs one analysis. Two runs of a file can overlap (a note arrives while one runs; a new
// version is analysed while an older one waits for the model): the result is stored only while
// its version is the current one, and never over the result of a run that began later.
func (in *Ingest) analyze(ctx context.Context, node files.Node, ver files.Version) error {
	started, err := in.d.Store.Queries().DatabaseNow(ctx)
	if err != nil {
		return fmt.Errorf("analyze: the database clock: %w", err)
	}
	input, err := in.analysisInput(ctx, node, ver)
	if err != nil {
		return err
	}
	if err := in.fit(ctx, ver.ID, &input); err != nil {
		return err
	}
	resp, err := in.d.AI.Chat(ctx, ai.RoleChat, BuildAnalysisRequest(input))
	if err != nil {
		return err
	}
	var reply AnalysisReply
	if err := json.Unmarshal(resp.JSON, &reply); err != nil {
		return fmt.Errorf("analyze: %w: %w", ai.ErrInvalidOutput, err)
	}
	result := CleanReply(reply, node.Name, taxonomyKeys(input.Taxonomy))
	result.Model, result.PipelineVersion, result.Started = resp.Model, AnalysisPipelineVersion, started

	var stored analysis.Details
	err = in.d.Store.InTx(ctx, func(tx pgx.Tx, q *db.Queries) error {
		if err := currentIn(ctx, q, node.ID, ver.ID); err != nil {
			return err
		}
		var err error
		stored, err = in.d.Analyses.SaveModel(ctx, tx, node.SpaceID, node.ID, ver.ID, result)
		return err
	})
	if errors.Is(err, analysis.ErrStale) {
		return nil // a run that began later stored its result: this one is older
	}
	if err != nil {
		return err
	}
	// After the commit: neither takes a transaction. The category is the stored one, so a category
	// the user corrected is what the listings filter on.
	var category *string
	if stored.Category != "" {
		c := stored.Category
		category = &c
	}
	if err := in.d.Files.SetCategory(ctx, ver.ID, category); err != nil {
		return err
	}
	return in.d.Files.SetAITags(ctx, node.ID, result.Tags)
}

// analysisInput gathers everything the analysis reads, before it is fitted into the context.
func (in *Ingest) analysisInput(ctx context.Context, node files.Node, ver files.Version) (AnalysisInput, error) {
	input := AnalysisInput{FileName: node.Name}
	var err error
	if input.Path, _, err = in.d.Files.Location(ctx, node.ID); err != nil {
		return input, err
	}
	if _, err := in.d.Artifacts.Get(ctx, ver.ID, ArtifactProbe, &input.Probe); err != nil {
		return input, err
	}
	var text TextDoc
	if _, err := in.d.Artifacts.Get(ctx, ver.ID, ArtifactText, &text); err != nil {
		return input, err
	}
	var pages []string
	for _, p := range text.Pages {
		if t := strings.TrimSpace(p.Text); t != "" {
			pages = append(pages, t)
		}
	}
	input.Content = strings.Join(pages, "\n\n")
	var tr Transcript
	if _, err := in.d.Artifacts.Get(ctx, ver.ID, ArtifactTranscript, &tr); err != nil {
		return input, err
	}
	var said []string
	for _, s := range tr.Segments {
		if t := strings.TrimSpace(s.Text); t != "" {
			said = append(said, t)
		}
	}
	input.Transcript = strings.Join(said, " ")
	var vis Visual
	if _, err := in.d.Artifacts.Get(ctx, ver.ID, ArtifactVisual, &vis); err != nil {
		return input, err
	}
	input.Visual = vis.Items
	if input.Language, err = in.d.Files.MetadataLanguage(ctx, node.SpaceID); err != nil {
		return input, err
	}
	if input.Taxonomy, err = in.d.Analyses.Taxonomy(ctx); err != nil {
		return input, err
	}
	if input.TopTags, err = in.d.Files.TopTags(ctx, node.SpaceID, TopTagsInPrompt); err != nil {
		return input, err
	}
	if input.Notes, err = in.d.Notes.ForNode(ctx, node.ID); err != nil {
		return input, err
	}
	return input, nil
}

// fit makes the input fit the chat model's context: the notes (the oldest go first) and the visual
// descriptions (the last go first) are capped, the one left cut to the cap rather than dropped, and
// content and transcript that do not fit together are summarised in parts, one call each, the
// summaries replacing both. The summaries of versionID's parts are kept and reused while the parts
// and the prompt stay the same (uuid.Nil keeps nothing).
func (in *Ingest) fit(ctx context.Context, versionID uuid.UUID, input *AnalysisInput) error {
	window := DefaultContextTokens
	if l, ok := in.d.AI.Limits(ai.RoleChat); ok && l.ContextTokens > 0 {
		window = l.ContextTokens
	}
	quarter := (window - AnalysisOutputTokens) / 4
	notesCap, visualCap := min(NotesMaxTokens, quarter), min(VisualMaxTokens, quarter)
	for len(input.Notes) > 1 && EstimateTokens(neutralise(notesText(input.Notes))) > notesCap {
		input.Notes = input.Notes[1:]
	}
	if len(input.Notes) == 1 && EstimateTokens(neutralise(notesText(input.Notes))) > notesCap {
		n := input.Notes[0] // one long note: the start of it is better than nothing
		n.Text = cutBytes(neutralise(oneLine(n.Text)), max(0, 3*notesCap-noteLineBytes))
		input.Notes = []notes.Note{n}
	}
	for len(input.Visual) > 1 && EstimateTokens(neutralise(visualText(input.Visual))) > visualCap {
		input.Visual = input.Visual[:len(input.Visual)-1]
	}
	if len(input.Visual) == 1 && EstimateTokens(neutralise(visualText(input.Visual))) > visualCap {
		input.Visual = []VisualItem{cutItem(input.Visual[0], 3*visualCap)} // one dense page or screenshot
	}

	// Budgets measure what the blocks will hold: the neutralised text.
	input.Content, input.Transcript = neutralise(input.Content), neutralise(input.Transcript)
	content, transcript := input.Content, input.Transcript
	bare := *input
	bare.Content, bare.Transcript = "", ""
	req := BuildAnalysisRequest(bare)
	budget := max(256, window-AnalysisOutputTokens-EstimateTokens(req.System)-EstimateTokens(string(req.Schema))-
		EstimateTokens(analysisMessage(bare))-64)
	if EstimateTokens(content)+EstimateTokens(transcript) <= budget {
		return nil
	}

	whole := strings.TrimSpace(strings.TrimSpace(content) + "\n\n" + strings.TrimSpace(transcript))
	system := fmt.Sprintf(summarySystem, LanguageName(input.Language))
	parts := SplitText(whole, window-SummaryOutputTokens-EstimateTokens(system)-64, 0)
	if len(parts) > MaxSummaryParts {
		parts = parts[:MaxSummaryParts]
	}
	summaries, err := in.summarise(ctx, versionID, system, parts)
	if err != nil {
		return err
	}
	input.Content = cutBytes(strings.Join(summaries, "\n\n"), 3*budget)
	input.Summarised, input.Transcript = true, ""
	return nil
}

// currentIn is errSuperseded when versionID is no longer nodeID's current version, read through
// q (the transaction that is about to store a result for it).
func currentIn(ctx context.Context, q *db.Queries, nodeID, versionID uuid.UUID) error {
	n, err := q.GetNode(ctx, nodeID)
	if errors.Is(err, pgx.ErrNoRows) {
		return errSuperseded
	}
	if err != nil {
		return fmt.Errorf("pipeline: the node: %w", err)
	}
	if n.CurrentVersionID == nil || *n.CurrentVersionID != versionID {
		return errSuperseded
	}
	return nil
}

// noteLineBytes is what the date and the separator of a note's line take.
const noteLineBytes = 16

// cutItem cuts a visual item's texts, visible text first, until its line takes at most limit bytes.
func cutItem(it VisualItem, limit int) VisualItem {
	for _, f := range []*string{&it.VisibleText, &it.Description, &it.Caption} {
		over := len(neutralise(visualText([]VisualItem{it}))) - limit
		if over <= 0 {
			return it
		}
		v := neutralise(oneLine(*f))
		*f = cutBytes(v, max(0, len(v)-over))
	}
	if len(neutralise(visualText([]VisualItem{it}))) > limit {
		it.Objects = nil
	}
	return it
}

// summaryParts is the artifact "summary.parts": the part summaries of a version's last analysis.
type summaryParts struct {
	Key       string   `json:"key"` // SHA-256 of the chat model, the summary prompt and the parts
	Summaries []string `json:"summaries"`
}

// summarise asks for one summary per part, or reuses those of versionID's previous analysis when
// the chat model, the prompt and the parts are the same: a note edit re-runs the analysis of an
// unchanged file. A full reanalysis clears them.
func (in *Ingest) summarise(ctx context.Context, versionID uuid.UUID, system string, parts []string) ([]string, error) {
	st := in.d.AI.Status(ai.RoleChat)
	h := sha256.New()
	for _, s := range append([]string{st.Provider, st.Model, system}, parts...) {
		_, _ = fmt.Fprintf(h, "%d:%s", len(s), s) // writing to a hash never fails
	}
	key := hex.EncodeToString(h.Sum(nil))
	if versionID != uuid.Nil {
		var kept summaryParts
		if _, err := in.d.Artifacts.Get(ctx, versionID, artifactSummaryParts, &kept); err != nil {
			return nil, err
		}
		if kept.Key == key {
			return kept.Summaries, nil
		}
	}
	var summaries []string
	for i, part := range parts {
		resp, err := in.d.AI.Chat(ctx, ai.RoleChat, ai.ChatRequest{
			Use: ai.UseAnalyze, Background: true, System: system,
			Messages: []ai.Message{{Role: "user", Parts: []ai.Part{{Text: DataBlock("part", part)}}}},
		})
		if err != nil {
			return nil, fmt.Errorf("analyze: summary of part %d: %w", i+1, err)
		}
		if s := strings.TrimSpace(extract.StripNUL(resp.Text)); s != "" {
			summaries = append(summaries, s)
		}
	}
	if versionID != uuid.Nil {
		in.keepArtifact(ctx, versionID, artifactSummaryParts, summaryParts{Key: key, Summaries: summaries})
	}
	return summaries, nil
}

func taxonomyKeys(cats []analysis.Category) []string {
	keys := make([]string, len(cats))
	for i, c := range cats {
		keys[i] = c.Key
	}
	return keys
}
