// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package pipeline

import (
	"errors"
	"strings"

	"github.com/syvoray/sfm/server/internal/ai"
	"github.com/syvoray/sfm/server/internal/extract"
	"github.com/syvoray/sfm/server/internal/jobs"
)

// Classify maps how a stage run ended to the stage's state, its reason and what the job returns.
// Unavailable AI parks the job and is never a failure; a file the tools cannot read fails at once,
// without retries; anything else is retried until the last attempt.
//
//	nil                         done            ""                     nil
//	ai.ErrNoModel               no_model        nomodel:<role>         jobs.Park
//	ai.ErrUnavailable           waiting_model   model:<role>           jobs.Park
//	ai.ErrBudget                waiting_budget  budget:<role>          jobs.Park
//	extract.ErrUnparseable      failed          unparseable            nil
//	extract.ErrTooLarge         failed          too_large              nil
//	extract.ErrUnsupported      skipped         unsupported            nil
//	extract.ErrNoAudio          skipped         no_audio               nil
//	ai.ErrPromptTooLong         failed          prompt_too_long        nil (the same request again fails the same)
//	other, not the last try     pending         retry                  the error
//	other, the last try         failed          invalid_output|error   the error
func Classify(role ai.Role, err error, lastAttempt bool) (state StageState, reason string, jobErr error) {
	if err == nil {
		return Done, "", nil
	}
	if reason, ok := ai.ParkReason(role, err); ok {
		// The state follows the reason, so that both always name the same cause.
		switch {
		case strings.HasPrefix(reason, "nomodel:"):
			state = NoModel
		case strings.HasPrefix(reason, "budget:"):
			state = WaitingBudget
		default:
			state = WaitingModel
		}
		return state, reason, jobs.Park(reason)
	}
	switch {
	case errors.Is(err, extract.ErrUnparseable):
		return Failed, "unparseable", nil
	case errors.Is(err, extract.ErrTooLarge):
		return Failed, "too_large", nil
	case errors.Is(err, extract.ErrUnsupported):
		return Skipped, "unsupported", nil
	case errors.Is(err, extract.ErrNoAudio):
		return Skipped, "no_audio", nil
	case errors.Is(err, ai.ErrPromptTooLong):
		return Failed, "prompt_too_long", nil
	case !lastAttempt:
		return Pending, "retry", err
	case errors.Is(err, ai.ErrInvalidOutput):
		return Failed, "invalid_output", err
	}
	return Failed, "error", err
}
