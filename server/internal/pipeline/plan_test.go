// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package pipeline_test

import (
	"errors"
	"fmt"
	"reflect"
	"testing"

	"github.com/syvoray/sfm/server/internal/ai"
	"github.com/syvoray/sfm/server/internal/extract"
	"github.com/syvoray/sfm/server/internal/pipeline"
)

const (
	E = pipeline.StageExtractText
	T = pipeline.StageTranscribe
	D = pipeline.StageDescribe
	A = pipeline.StageAnalyze
	C = pipeline.StageChunk
)

func roles(override map[ai.Role]ai.RoleStatus) func(ai.Role) ai.RoleStatus {
	return func(r ai.Role) ai.RoleStatus {
		if st, ok := override[r]; ok {
			return st
		}
		return ai.RoleStatus{Role: r, Bound: true, Available: true}
	}
}

func TestPlanByMediaKind(t *testing.T) {
	P, S, NM, WM := pipeline.Pending, pipeline.Skipped, pipeline.NoModel, pipeline.WaitingModel
	cases := []struct {
		name  string
		p     pipeline.Probe
		roles map[ai.Role]ai.RoleStatus
		want  map[string]pipeline.StageState
	}{
		{"pdf", pipeline.Probe{MediaKind: "document", MIME: "application/pdf"}, nil,
			map[string]pipeline.StageState{E: P, T: S, D: P, A: P, C: P}},
		{"docx", pipeline.Probe{MediaKind: "document", MIME: "application/vnd.openxmlformats-officedocument.wordprocessingml.document"}, nil,
			map[string]pipeline.StageState{E: P, T: S, D: S, A: P, C: P}},
		{"source code", pipeline.Probe{MediaKind: "code", MIME: "text/x-go"}, nil,
			map[string]pipeline.StageState{E: P, T: S, D: S, A: P, C: P}},
		{"image without vision", pipeline.Probe{MediaKind: "image", MIME: "image/jpeg"}, map[ai.Role]ai.RoleStatus{ai.RoleVision: {Role: ai.RoleVision}},
			map[string]pipeline.StageState{E: S, T: S, D: NM, A: P, C: P}},
		{"audio with asr down", pipeline.Probe{MediaKind: "audio", MIME: "audio/mpeg", HasAudio: true}, map[ai.Role]ai.RoleStatus{ai.RoleASR: {Role: ai.RoleASR, Bound: true}},
			map[string]pipeline.StageState{E: S, T: WM, D: S, A: P, C: P}},
		{"video", pipeline.Probe{MediaKind: "video", MIME: "video/mp4", HasAudio: true, HasVideo: true}, nil,
			map[string]pipeline.StageState{E: S, T: P, D: P, A: P, C: P}},
		{"silent video", pipeline.Probe{MediaKind: "video", MIME: "video/mp4", HasVideo: true}, nil,
			map[string]pipeline.StageState{E: S, T: S, D: P, A: P, C: P}},
		{"archive without chat", pipeline.Probe{MediaKind: "archive", MIME: "application/zip"}, map[ai.Role]ai.RoleStatus{ai.RoleChat: {Role: ai.RoleChat}},
			map[string]pipeline.StageState{E: S, T: S, D: S, A: NM, C: P}},
	}
	for _, tc := range cases {
		if got := pipeline.Plan(tc.p, roles(tc.roles)); !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%s: got %v, want %v", tc.name, got, tc.want)
		}
	}
}

func TestClassify(t *testing.T) {
	cases := []struct {
		role      ai.Role
		err       error
		last      bool
		state     pipeline.StageState
		reason    string
		jobErrNil bool
	}{
		{ai.RoleChat, nil, false, pipeline.Done, "", true},
		{ai.RoleASR, ai.ErrNoModel, false, pipeline.NoModel, "nomodel:asr", false},
		{ai.RoleVision, fmt.Errorf("call: %w", ai.ErrUnavailable), false, pipeline.WaitingModel, "model:vision", false},
		{ai.RoleChat, ai.ErrBudget, true, pipeline.WaitingBudget, "budget:chat", false},
		{"", fmt.Errorf("%w: corrupt", extract.ErrUnparseable), false, pipeline.Failed, "unparseable", true},
		{"", extract.ErrTooLarge, false, pipeline.Failed, "too_large", true},
		{"", extract.ErrUnsupported, false, pipeline.Skipped, "unsupported", true},
		{ai.RoleASR, extract.ErrNoAudio, false, pipeline.Skipped, "no_audio", true},
		{ai.RoleVision, fmt.Errorf("window 3: %w", ai.ErrPromptTooLong), false, pipeline.Failed, "prompt_too_long", true},
		{"", errors.New("tika: 503 TIMEOUT"), false, pipeline.Pending, "retry", false},
		{"", errors.New("tika: 503 TIMEOUT"), true, pipeline.Failed, "error", false},
		{ai.RoleChat, ai.ErrInvalidOutput, true, pipeline.Failed, "invalid_output", false},
	}
	for _, tc := range cases {
		state, reason, jobErr := pipeline.Classify(tc.role, tc.err, tc.last)
		if state != tc.state || reason != tc.reason || (jobErr == nil) != tc.jobErrNil {
			t.Errorf("Classify(%s, %v, %v) = (%s, %q, %v), want (%s, %q, nil=%v)", tc.role, tc.err, tc.last, state, reason, jobErr, tc.state, tc.reason, tc.jobErrNil)
		}
	}
}
