// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package pipeline

import (
	"github.com/syvoray/sfm/server/internal/ai"
	"github.com/syvoray/sfm/server/internal/extract"
)

// Plan gives the first state of each P05 stage of a probed version. A stage that needs an AI role
// starts no_model when the role has no model, waiting_model when its model is down, else pending;
// the describe of a PDF is pending until extract_text decides it (StageLeft).
//
//	                       extract_text  transcribe  describe      analyze     chunk
//	pdf                    pending       skipped     pending       role(chat)  pending
//	text or tika           pending       skipped     skipped       role(chat)  pending
//	image                  skipped       skipped     role(vision)  role(chat)  pending
//	audio                  skipped       role(asr)   skipped       role(chat)  pending
//	video with audio       skipped       role(asr)   role(vision)  role(chat)  pending
//	video without audio    skipped       skipped     role(vision)  role(chat)  pending
//	anything else          skipped       skipped     skipped       role(chat)  pending
func Plan(p Probe, roles func(ai.Role) ai.RoleStatus) map[string]StageState {
	role := func(r ai.Role) StageState {
		switch st := roles(r); {
		case !st.Bound:
			return NoModel
		case !st.Available:
			return WaitingModel
		}
		return Pending
	}
	plan := map[string]StageState{
		StageExtractText: Skipped, StageTranscribe: Skipped, StageDescribe: Skipped,
		StageAnalyze: role(ai.RoleChat), StageChunk: Pending,
	}
	switch reader := extract.Reader(p.MIME, p.MediaKind); {
	case reader == "pdf":
		plan[StageExtractText], plan[StageDescribe] = Pending, Pending
	case reader != "":
		plan[StageExtractText] = Pending
	case p.MediaKind == "image":
		plan[StageDescribe] = role(ai.RoleVision)
	case p.MediaKind == "audio":
		plan[StageTranscribe] = role(ai.RoleASR)
	case p.MediaKind == "video":
		if p.HasAudio {
			plan[StageTranscribe] = role(ai.RoleASR)
		}
		plan[StageDescribe] = role(ai.RoleVision)
	}
	return plan
}

// producers are the stages whose output analyze and chunk read.
var producers = []string{StageExtractText, StageTranscribe, StageDescribe}

func isProducer(stage string) bool {
	return stage == StageExtractText || stage == StageTranscribe || stage == StageDescribe
}

// Expected reports whether extract_text, transcribe or describe is still pending or running.
func Expected(run Run) bool {
	for _, s := range producers {
		if st := run.Stages[s].State; st == Pending || st == Running {
			return true
		}
	}
	return false
}
