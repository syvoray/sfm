// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package pipeline

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"os"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/syvoray/sfm/server/internal/ai"
	"github.com/syvoray/sfm/server/internal/analysis"
	"github.com/syvoray/sfm/server/internal/apperr"
	"github.com/syvoray/sfm/server/internal/blob"
	"github.com/syvoray/sfm/server/internal/extract"
	"github.com/syvoray/sfm/server/internal/files"
	"github.com/syvoray/sfm/server/internal/jobs"
	"github.com/syvoray/sfm/server/internal/notes"
	"github.com/syvoray/sfm/server/internal/store"
	"github.com/syvoray/sfm/server/internal/store/db"
)

// AI is the part of *ai.Service the stages use.
type AI interface {
	Chat(ctx context.Context, role ai.Role, req ai.ChatRequest) (ai.ChatResponse, error)
	Transcribe(ctx context.Context, wavPath, languageHint string, background bool) (text, language string, err error)
	Limits(role ai.Role) (ai.Limits, bool)
	Status(role ai.Role) ai.RoleStatus
}

// Enqueuer is the part of *jobs.Queue the stages use.
type Enqueuer interface {
	Enqueue(ctx context.Context, p jobs.EnqueueParams) (uuid.UUID, error)
	EnqueueTx(ctx context.Context, tx pgx.Tx, p jobs.EnqueueParams) (uuid.UUID, error)
}

type IngestConfig struct {
	VisionMaxPDFPages int           // SFM_VISION_MAX_PDF_PAGES
	MediaMaxAnalyzed  time.Duration // SFM_MEDIA_MAX_ANALYZED
	NoteMaxDuration   time.Duration // SFM_NOTE_MAX_DURATION
	TextMaxBytes      int           // 0 means extract.MaxTextBytes
	AnalyzeDebounce   time.Duration // 0 means 60 s (spec §10)
	WorkDir           string        // temporary files; "" means os.TempDir()
}

type IngestDeps struct {
	Store     *store.Store
	Files     *files.Service
	Blobs     blob.Store
	Jobs      Enqueuer
	Runs      *Runs
	Artifacts *Artifacts
	Chunks    *Chunks
	Analyses  *analysis.Store
	Notes     *notes.Service
	Tika      *extract.Tika
	Tools     extract.Tools // the probe's toolrun limits (SFM_TOOL_TIMEOUT, SFM_TOOL_MEMORY_MB)
	AI        AI
	Logger    *slog.Logger
	Now       func() time.Time // nil means time.Now
	Config    IngestConfig
}

// Ingest runs the P05 stages of every file version and the transcription of voice notes.
type Ingest struct {
	d IngestDeps
}

const (
	defaultAnalyzeDebounce  = 60 * time.Second // spec §10
	defaultMediaMaxAnalyzed = 4 * time.Hour    // the defaults of SFM_MEDIA_MAX_ANALYZED and SFM_NOTE_MAX_DURATION
	defaultNoteMaxDuration  = 10 * time.Minute
	// tikaMetaWait bounds the metadata request AfterProbe makes before planning.
	tikaMetaWait = 15 * time.Second
	// bookkeepingWait bounds what finish writes after a job whose own context ran out.
	bookkeepingWait = 10 * time.Second
)

// The progress artifacts of the long stages (Tasks 12 and 13); Reanalyze with all clears them.
const (
	artifactProgressTranscribe = "progress.transcribe"
	artifactProgressDescribe   = "progress.describe"
	artifactSummaryParts       = "summary.parts" // the analysis's part summaries (analyze_stage.go)
)

func NewIngest(d IngestDeps) *Ingest {
	if d.Now == nil {
		d.Now = time.Now
	}
	if d.Logger == nil {
		d.Logger = slog.New(slog.DiscardHandler)
	}
	if d.Config.TextMaxBytes <= 0 {
		d.Config.TextMaxBytes = extract.MaxTextBytes
	}
	if d.Config.AnalyzeDebounce <= 0 {
		d.Config.AnalyzeDebounce = defaultAnalyzeDebounce
	}
	if d.Config.WorkDir == "" {
		d.Config.WorkDir = os.TempDir()
	}
	if d.Config.MediaMaxAnalyzed <= 0 {
		d.Config.MediaMaxAnalyzed = defaultMediaMaxAnalyzed
	}
	if d.Config.NoteMaxDuration <= 0 {
		d.Config.NoteMaxDuration = defaultNoteMaxDuration
	}
	return &Ingest{d: d}
}

// VersionJob is the payload of the five stage jobs; NoteJob the payload of note_transcribe.
type VersionJob struct {
	NodeID    uuid.UUID `json:"node_id"`
	VersionID uuid.UUID `json:"version_id"`
}
type NoteJob struct {
	NoteID uuid.UUID `json:"note_id"`
}

// StageKindOptions are the queue options of each P05 job kind.
var StageKindOptions = map[string]jobs.KindOptions{
	StageExtractText:  {Concurrency: 2, Timeout: 10 * time.Minute, MaxAttempts: 3},
	StageTranscribe:   {Concurrency: 1, Timeout: 6 * time.Hour, MaxAttempts: 5},
	StageDescribe:     {Concurrency: 1, Timeout: 6 * time.Hour, MaxAttempts: 5},
	StageAnalyze:      {Concurrency: 2, Timeout: 30 * time.Minute, MaxAttempts: 5},
	StageChunk:        {Concurrency: 2, Timeout: 5 * time.Minute, MaxAttempts: 5},
	JobNoteTranscribe: {Concurrency: 2, Timeout: 30 * time.Minute, MaxAttempts: 5},
}

// Hooks registers AfterProbe on the runs and the note hook on the notes service. Every process
// that builds an Ingest calls it once: the API creates notes, the worker probes files.
func (in *Ingest) Hooks() {
	in.d.Runs.AfterProbe(in.AfterProbe)
	if in.d.Notes != nil {
		in.d.Notes.OnChange(in.noteChanged)
	}
}

// AfterProbe is registered with Runs.AfterProbe. For documents read by pdf or tika, and for images,
// it first asks Tika for metadata (15 s; a failure is only logged) and fills the probe document's
// empty fields: Pages, CapturedAt, Latitude, Longitude, and Extra "title", "author", "application",
// "created", "modified" (RFC 3339) and "camera". Then it registers Plan's stages and enqueues
// the jobs that can start now (rules below), at jobs.PriorityFrom(ctx, jobs.PriorityNormal): the
// probe job's priority, which P02 part B puts in ctx, so an import's AI stages stay at backfill
// priority, behind fresh uploads (spec §10).
func (in *Ingest) AfterProbe(ctx context.Context, nodeID, versionID uuid.UUID, p Probe) error {
	if err := in.keepCorrectedCategory(ctx, nodeID, versionID); err != nil {
		return err
	}
	if reader := extract.Reader(p.MIME, p.MediaKind); reader == "pdf" || reader == "tika" || p.MediaKind == "image" {
		if enriched, changed := in.enrich(ctx, versionID, p); changed {
			// The metadata only enriches the probe: storing it must not fail the probe for good.
			if err := in.d.Artifacts.Put(ctx, versionID, ArtifactProbe, enriched); err != nil {
				in.d.Logger.Warn("storing the metadata from Tika failed; the probe stays as it was",
					slog.String("version_id", versionID.String()), slog.String("error", err.Error()))
			} else {
				p = enriched
			}
		}
	}
	plan := Plan(p, in.d.AI.Status)
	if err := in.d.Runs.AddStages(ctx, versionID, plan); err != nil {
		return err
	}
	return in.startPlan(ctx, VersionJob{NodeID: nodeID, VersionID: versionID}, p, plan, jobs.PriorityFrom(ctx, jobs.PriorityNormal))
}

// keepCorrectedCategory copies a category the user set by hand to a new version at once: only an
// analysis copies categories, and without a chat model the new version would leave the listings'
// category filter until one is bound.
func (in *Ingest) keepCorrectedCategory(ctx context.Context, nodeID, versionID uuid.UUID) error {
	if in.d.Analyses == nil {
		return nil
	}
	d, found, err := in.d.Analyses.Details(ctx, nodeID)
	if err != nil || !found || d.Category == "" || !slices.Contains(d.UserFields, "category") {
		return err
	}
	category := d.Category
	return in.d.Files.SetCategory(ctx, versionID, &category)
}

// enrich fills the empty fields of p with what Tika reads in the file. changed is false when Tika
// failed or had nothing to add.
func (in *Ingest) enrich(ctx context.Context, versionID uuid.UUID, p Probe) (Probe, bool) {
	if in.d.Tika == nil {
		return p, false
	}
	warn := func(msg string, err error) {
		in.d.Logger.Warn(msg, slog.String("version_id", versionID.String()), slog.String("error", err.Error()))
	}
	v, err := in.d.Files.Version(ctx, versionID)
	if err != nil {
		warn("metadata from Tika: the version", err)
		return p, false
	}
	path, cleanup, err := in.d.Blobs.LocalPath(ctx, v.BlobSHA256)
	if err != nil {
		warn("metadata from Tika: the content", err)
		return p, false
	}
	defer cleanup()
	mctx, cancel := context.WithTimeout(ctx, tikaMetaWait)
	defer cancel()
	raw, err := in.d.Tika.Meta(mctx, path)
	if err != nil {
		warn("metadata from Tika failed; the probe stays as it was", err)
		return p, false
	}
	m := extract.ParseDocMeta(raw)
	changed := false
	if p.Pages == nil && m.Pages != nil {
		p.Pages, changed = m.Pages, true
	}
	if p.CapturedAt == nil && m.CapturedAt != nil {
		p.CapturedAt, changed = m.CapturedAt, true
	}
	if p.Latitude == nil && p.Longitude == nil && m.Latitude != nil && m.Longitude != nil {
		p.Latitude, p.Longitude, changed = m.Latitude, m.Longitude, true // a pair, never mixed
	}
	extra := maps.Clone(p.Extra)
	if extra == nil {
		extra = map[string]any{}
	}
	for key, value := range map[string]string{
		"title": m.Title, "author": m.Author, "application": m.Application, "camera": m.Camera,
		"created": rfc3339(m.Created), "modified": rfc3339(m.Modified),
	} {
		if value == "" {
			continue
		}
		if have, ok := extra[key]; ok && have != nil && have != "" {
			continue // the probe's own value wins
		}
		extra[key], changed = value, true
	}
	p.Extra = extra
	return p, changed
}

func rfc3339(t *time.Time) string {
	if t == nil {
		return ""
	}
	return t.UTC().Format(time.RFC3339)
}

// startPlan enqueues what can start now: extract_text if pending; transcribe unless skipped;
// describe unless skipped, but not in a PDF (extract_text decides it) nor in a video whose
// transcribe is pending (it waits for transcribe to leave pending/running); analyze, now, and
// chunk only when no producer is pending. A job for a role without a model parks on its first run.
func (in *Ingest) startPlan(ctx context.Context, v VersionJob, p Probe, plan map[string]StageState, priority int) error {
	var kinds []string
	if plan[StageExtractText] == Pending {
		kinds = append(kinds, StageExtractText)
	}
	if plan[StageTranscribe] != Skipped {
		kinds = append(kinds, StageTranscribe)
	}
	pdf := extract.Reader(p.MIME, p.MediaKind) == "pdf"
	waitsForTranscript := p.MediaKind == "video" && plan[StageTranscribe] == Pending
	if plan[StageDescribe] != Skipped && !pdf && !waitsForTranscript {
		kinds = append(kinds, StageDescribe)
	}
	if plan[StageExtractText] != Pending && plan[StageTranscribe] != Pending && plan[StageDescribe] != Pending {
		kinds = append(kinds, StageAnalyze, StageChunk)
	}
	now := in.d.Now()
	for _, kind := range kinds {
		if err := in.enqueue(ctx, nil, kind, v, priority, now); err != nil {
			return err
		}
	}
	return nil
}

// enqueue adds the stage job of v (UniqueKey = the version id); tx may be nil.
func (in *Ingest) enqueue(ctx context.Context, tx pgx.Tx, kind string, v VersionJob, priority int, runAt time.Time) error {
	p := jobs.EnqueueParams{Kind: kind, Payload: v, Priority: priority, RunAt: runAt, UniqueKey: v.VersionID.String(), NodeID: &v.NodeID}
	var err error
	if tx != nil {
		_, err = in.d.Jobs.EnqueueTx(ctx, tx, p)
	} else {
		_, err = in.d.Jobs.Enqueue(ctx, p)
	}
	if err != nil {
		return fmt.Errorf("pipeline: enqueue %s of version %s: %w", kind, v.VersionID, err)
	}
	return nil
}

// StageLeft applies the flow rules after a producer stage (extract_text, transcribe, describe)
// left pending/running, whatever the state it went to. Stage handlers call it through finish.
// In order: chunk, now; after extract_text, the describe of a PDF: enqueued when some page needs
// vision and VisionMaxPDFPages > 0, else skipped (no_scanned_pages); after transcribe, the pending
// describe of a video (a describe already done is never redone for a late transcript); and
// analyze when no producer is expected any more. Everything goes at the priority of the stage job
// that ended, so an import stays at backfill priority to the end.
func (in *Ingest) StageLeft(ctx context.Context, nodeID, versionID uuid.UUID, stage string) error {
	priority := jobs.PriorityFrom(ctx, jobs.PriorityNormal)
	v := VersionJob{NodeID: nodeID, VersionID: versionID}
	if err := in.enqueue(ctx, nil, StageChunk, v, priority, in.d.Now()); err != nil {
		return err
	}
	run, found, err := in.d.Runs.Get(ctx, versionID)
	if err != nil || !found {
		return err
	}
	switch describe := run.Stages[StageDescribe].State; {
	case stage == StageExtractText && describe == Pending:
		scanned, err := in.scannedPages(ctx, versionID)
		if err != nil {
			return err
		}
		if scanned && in.d.Config.VisionMaxPDFPages > 0 {
			if err := in.enqueue(ctx, nil, StageDescribe, v, priority, in.d.Now()); err != nil {
				return err
			}
		} else {
			if err := in.d.Runs.SetStage(ctx, versionID, StageDescribe, Skipped, "no_scanned_pages"); err != nil {
				return err
			}
			if run, found, err = in.d.Runs.Get(ctx, versionID); err != nil || !found {
				return err
			}
		}
	case stage == StageTranscribe && waiting(describe):
		// A video's describe waited for its transcript; when vision has no model or is down it
		// still gets its job now, which parks until the model comes and is then woken.
		var p Probe
		if _, err := in.d.Artifacts.Get(ctx, versionID, ArtifactProbe, &p); err != nil {
			return err
		}
		if p.MediaKind == "video" {
			if err := in.enqueue(ctx, nil, StageDescribe, v, priority, in.d.Now()); err != nil {
				return err
			}
		}
	}
	if Expected(run) {
		return nil
	}
	return in.ScheduleAnalyze(ctx, nil, nodeID, versionID, priority)
}

// scannedPages reports whether the text artifact has a page without usable text.
func (in *Ingest) scannedPages(ctx context.Context, versionID uuid.UUID) (bool, error) {
	var doc TextDoc
	if _, err := in.d.Artifacts.Get(ctx, versionID, ArtifactText, &doc); err != nil {
		return false, err
	}
	for _, p := range doc.Pages {
		if p.NeedsVision {
			return true, nil
		}
	}
	return false, nil
}

// ScheduleAnalyze enqueues analyze for the version (UniqueKey = version id): to run now when the
// version's analyze never reached done or failed, else after AnalyzeDebounce. tx may be nil; with
// one, everything goes through it (the note hook runs inside the note's transaction, which holds
// the change log's lock: a second connection could wait on the writers it blocks).
// A run without an analyze stage (a version processed before P05) gets one, pending; a version
// without a run has nothing to analyze yet; while a producer is still expected nothing is
// enqueued, since StageLeft schedules the analysis when the last one leaves; while analyze runs
// the new one is debounced too, so that it starts after the running one.
func (in *Ingest) ScheduleAnalyze(ctx context.Context, tx pgx.Tx, nodeID, versionID uuid.UUID, priority int) error {
	var run Run
	var found bool
	var err error
	if tx != nil {
		run, found, err = getRun(ctx, db.New(tx), versionID)
	} else {
		run, found, err = in.d.Runs.Get(ctx, versionID)
	}
	if err != nil || !found || Expected(run) {
		return err
	}
	runAt := in.d.Now()
	switch st, ok := run.Stages[StageAnalyze]; {
	case !ok:
		add := map[string]StageState{StageAnalyze: Pending}
		if tx != nil {
			err = in.d.Runs.addStagesTx(ctx, tx, versionID, add)
		} else {
			err = in.d.Runs.AddStages(ctx, versionID, add)
		}
		if err != nil {
			return err
		}
	case st.State == Done || st.State == Failed || st.State == Running:
		runAt = runAt.Add(in.d.Config.AnalyzeDebounce)
	}
	return in.enqueue(ctx, tx, StageAnalyze, VersionJob{NodeID: nodeID, VersionID: versionID}, priority, runAt)
}

// waiting reports a stage that will run once its role can work: pending or waiting for a model.
func waiting(s StageState) bool {
	return s == Pending || s == NoModel || s == WaitingModel || s == WaitingBudget
}

// roleState is the state a stage of role starts in now, with its reason: pending, or the
// no_model or waiting_model the job would park in.
func (in *Ingest) roleState(role ai.Role) (StageState, string) {
	err := in.roleReady(role)
	if err == nil {
		return Pending, ""
	}
	state, reason, _ := Classify(role, err, false)
	return state, reason
}

// Reanalyze is POST /v1/files/{id}/reanalyze on the node's current version: analyze again now, or,
// with all, every P05 stage again from the stored probe (progress artifacts cleared), both at
// jobs.PriorityInteractive.
//
// The stage gets the state its job will be in: pending, or no_model or waiting_model when the
// chat role cannot work (a parked job only moves when enqueued again, so "pending" would read as
// processing for good). The work is detached from ctx: a client that goes away halfway would
// leave stages pending with no job. A version without a probe yet is not_probed (Conflict).
func (in *Ingest) Reanalyze(ctx context.Context, nodeID uuid.UUID, all bool) error {
	ctx = context.WithoutCancel(ctx)
	cur, err := in.d.Files.CurrentVersion(ctx, nodeID)
	if err != nil {
		return err
	}
	v := VersionJob{NodeID: nodeID, VersionID: cur.ID}
	if !all {
		state, reason := in.roleState(ai.RoleChat)
		if err := in.d.Runs.SetStage(ctx, cur.ID, StageAnalyze, state, reason); err != nil {
			return err
		}
		return in.enqueue(ctx, nil, StageAnalyze, v, jobs.PriorityInteractive, in.d.Now())
	}
	var p Probe
	found, err := in.d.Artifacts.Get(ctx, cur.ID, ArtifactProbe, &p)
	if err != nil {
		return err
	}
	if !found {
		return apperr.New(apperr.Conflict, "not_probed", "the file has not been examined yet; try again in a moment")
	}
	plan := Plan(p, in.d.AI.Status)
	if err := in.d.Runs.AddStages(ctx, cur.ID, plan); err != nil { // every stage in its first state, reasons cleared
		return err
	}
	for _, kind := range []string{artifactProgressTranscribe, artifactProgressDescribe, artifactSummaryParts} {
		if err := in.d.Artifacts.Put(ctx, cur.ID, kind, struct{}{}); err != nil {
			return err
		}
	}
	return in.startPlan(ctx, v, p, plan, jobs.PriorityInteractive)
}

// noteChanged is the hook on the notes service, in the transaction of the mutation: a new voice
// note gets its transcription job; the note's chunks follow its text (none once it is deleted); and a
// change to the text the search knows schedules the file's analysis.
func (in *Ingest) noteChanged(ctx context.Context, tx pgx.Tx, c notes.Change) error {
	if c.Transcribe {
		_, err := in.d.Jobs.EnqueueTx(ctx, tx, jobs.EnqueueParams{
			Kind: JobNoteTranscribe, Payload: NoteJob{NoteID: c.Note.ID}, Priority: jobs.PriorityInteractive,
			RunAt: in.d.Now(), UniqueKey: c.Note.ID.String(), NodeID: &c.Note.NodeID,
		})
		if err != nil {
			return fmt.Errorf("pipeline: enqueue the transcription of note %s: %w", c.Note.ID, err)
		}
	}
	if in.d.Chunks != nil && (c.Deleted || c.TextChanged) {
		var chunks []Chunk
		if !c.Deleted {
			chunks = NoteChunks(c.Note, in.embedLimit())
		}
		if _, err := in.d.Chunks.ReplaceNote(ctx, tx, c.SpaceID, c.Note.NodeID, c.Note.ID, chunks); err != nil {
			return err
		}
	}
	if c.TextChanged {
		node, err := db.New(tx).GetNode(ctx, c.Note.NodeID) // through tx: see ScheduleAnalyze
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("pipeline: the file of note %s: %w", c.Note.ID, err)
		}
		if node.CurrentVersionID == nil {
			return nil
		}
		return in.ScheduleAnalyze(ctx, tx, c.Note.NodeID, *node.CurrentVersionID, jobs.PriorityInteractive)
	}
	return nil
}

// current loads the node and the version of a stage job; ok is false when the node is gone or
// the version is no longer its current one.
func (in *Ingest) current(ctx context.Context, v VersionJob) (files.Node, files.Version, bool, error) {
	n, err := in.d.Files.Node(ctx, v.NodeID)
	if isNotFound(err) {
		return files.Node{}, files.Version{}, false, nil
	}
	if err != nil {
		return files.Node{}, files.Version{}, false, err
	}
	cur, err := in.d.Files.CurrentVersion(ctx, v.NodeID)
	if isNotFound(err) {
		return files.Node{}, files.Version{}, false, nil
	}
	if err != nil {
		return files.Node{}, files.Version{}, false, err
	}
	if cur.ID != v.VersionID {
		return files.Node{}, files.Version{}, false, nil
	}
	return n, cur, true, nil
}

// errSuperseded stops a long stage whose version stopped being its node's current one.
var errSuperseded = errors.New("pipeline: the version was superseded")

// stillCurrent is errSuperseded once v is no longer its node's current version: the long stages
// check it between units, so that a replaced file stops spending the model's budget.
func (in *Ingest) stillCurrent(ctx context.Context, v VersionJob) error {
	_, _, ok, err := in.current(ctx, v)
	if err != nil {
		return err
	}
	if !ok {
		return errSuperseded
	}
	return nil
}

// superseded records a stage that stopped because its version was replaced; the job is done.
func (in *Ingest) superseded(ctx context.Context, v VersionJob, stage string) error {
	bctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), bookkeepingWait)
	defer cancel()
	if err := in.d.Runs.SetStage(bctx, v.VersionID, stage, Skipped, "superseded"); err != nil && !errors.Is(err, ErrNoRun) {
		return err
	}
	return nil
}

// keepArtifact stores what a long stage finished before it stopped on an error, so that chunk and
// analyze use it while the rest waits for the model, or for good when the stage failed. A failure
// to store it is only logged: the job returns its own error.
func (in *Ingest) keepArtifact(ctx context.Context, versionID uuid.UUID, kind string, doc any) {
	bctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), bookkeepingWait)
	defer cancel()
	if err := in.d.Artifacts.Put(bctx, versionID, kind, doc); err != nil {
		in.d.Logger.Warn("keeping the finished part of a stage failed", slog.String("version_id", versionID.String()),
			slog.String("kind", kind), slog.String("error", err.Error()))
	}
}

// finish records how a stage job ended: Classify, Runs.SetStage and, for a producer stage whose
// new state is neither pending nor running, StageLeft. It returns what the job returns. chunk and
// analyze never call StageLeft: chunk would enqueue itself forever. The bookkeeping outlives a
// job whose own context ran out.
func (in *Ingest) finish(ctx context.Context, job jobs.Job, v VersionJob, stage string, role ai.Role, err error) error {
	last := job.Attempt >= StageKindOptions[job.Kind].MaxAttempts
	state, reason, jobErr := Classify(role, err, last)
	bctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), bookkeepingWait)
	defer cancel()
	if serr := in.d.Runs.SetStage(bctx, v.VersionID, stage, state, reason); serr != nil {
		if errors.Is(serr, ErrNoRun) {
			return nil // the version went away
		}
		return serr
	}
	if isProducer(stage) && state != Pending && state != Running {
		if serr := in.StageLeft(bctx, v.NodeID, v.VersionID, stage); serr != nil {
			return serr
		}
	}
	return jobErr
}
