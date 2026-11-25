// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package pipeline_test

import (
	"testing"

	"github.com/syvoray/sfm/server/internal/pipeline"
)

func TestComputeStatus(t *testing.T) {
	s := func(pairs ...string) map[string]pipeline.StageInfo {
		m := map[string]pipeline.StageInfo{}
		for i := 0; i < len(pairs); i += 2 {
			m[pairs[i]] = pipeline.StageInfo{State: pipeline.StageState(pairs[i+1])}
		}
		return m
	}
	cases := []struct {
		stages map[string]pipeline.StageInfo
		want   string
	}{
		{s("probe", "pending"), "processing"},
		{s("probe", "running"), "processing"},
		{s("probe", "done"), "ready"},
		{s("probe", "skipped"), "ready"},
		{s("probe", "done", "extract_text", "skipped", "analyze", "done"), "ready"},
		{s("probe", "done", "transcribe", "pending"), "processing"},
		{s("probe", "done", "analyze", "no_model", "extract_text", "running"), "processing"},
		{s("probe", "done", "describe", "waiting_model"), "partial"},
		{s("probe", "done", "analyze", "waiting_budget"), "partial"},
		{s("probe", "done", "analyze", "no_model"), "partial"},
		{s("probe", "failed"), "partial"},
	}
	for _, c := range cases {
		if got := pipeline.ComputeStatus(c.stages); got != c.want {
			t.Errorf("%v: got %s, want %s", c.stages, got, c.want)
		}
	}
}
