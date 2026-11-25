// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

// Package pipeline tracks what the server does with each file version: one run per version with
// the state of each stage (probe here; text, transcription, description, analysis and chunks in
// P05), the artifacts the stages write, and the hook that starts a run for every new version
// (spec §10, contract §4.9).
package pipeline

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"time"

	"github.com/google/uuid"
)

// StageState is the state of one stage of a run.
type StageState string

const (
	Pending       StageState = "pending"
	Running       StageState = "running"
	Done          StageState = "done"
	Failed        StageState = "failed"
	WaitingModel  StageState = "waiting_model"
	NoModel       StageState = "no_model"
	WaitingBudget StageState = "waiting_budget"
	Skipped       StageState = "skipped"
)

// Stage names.
const (
	StageProbe       = "probe"        // P02
	StageExtractText = "extract_text" // P05
	StageTranscribe  = "transcribe"   // P05
	StageDescribe    = "describe"     // P05
	StageAnalyze     = "analyze"      // P05
	StageChunk       = "chunk"        // P05
)

// Statuses of a run (spec §10).
const (
	StatusProcessing = "processing"
	StatusReady      = "ready"
	StatusPartial    = "partial"
)

// StageInfo is one stage of a run.
type StageInfo struct {
	State     StageState
	Reason    string
	UpdatedAt time.Time
}

// Run is the pipeline state of one file version.
type Run struct {
	VersionID uuid.UUID
	NodeID    uuid.UUID
	Status    string // "processing" | "ready" | "partial"
	Stages    map[string]StageInfo
}

// ComputeStatus applies spec §10: processing while any stage is pending or running; ready when
// every stage is done or skipped; partial otherwise (failed or waiting).
func ComputeStatus(stages map[string]StageInfo) string {
	status := StatusReady
	for _, s := range stages {
		switch s.State {
		case Pending, Running:
			return StatusProcessing
		case Done, Skipped:
		default:
			status = StatusPartial
		}
	}
	return status
}

// ErrNoRun is what SetStage and AddStages answer for a version without a run.
var ErrNoRun = errors.New("pipeline: the version has no run")

// Probe is the artifact of kind "probe" — written by P02 (Task 9). Exactly the contract's shape;
// JSON keys are the field names.
type Probe struct {
	MediaKind  string // document | image | audio | video | archive | code | data | other
	MIME       string
	Extension  string // lowercase, without the dot
	DurationMS *int64
	Width      *int
	Height     *int
	Pages      *int
	CapturedAt *time.Time
	Latitude   *float64
	Longitude  *float64
	HasAudio   bool
	HasVideo   bool
	Extra      map[string]any // author, camera, codecs and other technical metadata
}

// stageDoc is a stage as pipeline_runs.stages and the pipeline.progress event carry it.
type stageDoc struct {
	State     StageState `json:"state"`
	Reason    string     `json:"reason,omitempty"`
	UpdatedAt time.Time  `json:"updated_at"`
}

func stageDocs(stages map[string]StageInfo) map[string]stageDoc {
	out := make(map[string]stageDoc, len(stages))
	for name, s := range stages {
		out[name] = stageDoc{State: s.State, Reason: s.Reason, UpdatedAt: s.UpdatedAt.UTC()}
	}
	return out
}

func encodeStages(stages map[string]StageInfo) ([]byte, error) {
	raw, err := json.Marshal(stageDocs(stages))
	if err != nil {
		return nil, fmt.Errorf("pipeline: encode stages: %w", err)
	}
	return raw, nil
}

func decodeStages(raw []byte) (map[string]StageInfo, error) {
	var docs map[string]stageDoc
	if err := json.Unmarshal(raw, &docs); err != nil {
		return nil, fmt.Errorf("pipeline: decode stages: %w", err)
	}
	out := make(map[string]StageInfo, len(docs))
	for name, d := range docs {
		out[name] = StageInfo(d)
	}
	return out, nil
}

// UnmarshalJSON restores the Go types of the documented Extra keys, which JSON loses:
// orientation, frames, sample_rate, channels and rotation are int, bit_rate is int64 and
// probe_errors is []string, as Inspect writes them.
func (p *Probe) UnmarshalJSON(b []byte) error {
	type plain Probe // without this method
	if err := json.Unmarshal(b, (*plain)(p)); err != nil {
		return err
	}
	for key, v := range p.Extra {
		switch key {
		case "orientation", "frames", "sample_rate", "channels", "rotation":
			if f, ok := v.(float64); ok && f == math.Trunc(f) {
				p.Extra[key] = int(f)
			}
		case "bit_rate":
			if f, ok := v.(float64); ok && f == math.Trunc(f) {
				p.Extra[key] = int64(f)
			}
		case "probe_errors":
			if list, ok := v.([]any); ok {
				problems := make([]string, 0, len(list))
				for _, item := range list {
					if s, ok := item.(string); ok {
						problems = append(problems, s)
					}
				}
				p.Extra[key] = problems
			}
		}
	}
	return nil
}
