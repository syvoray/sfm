// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package ai

import (
	"fmt"
	"math"
)

func ptrTo[T any](v T) *T { return &v }

// DefaultUses are the per-use settings of spec §9.8 when the binding overrides nothing.
var DefaultUses = map[Use]UseSettings{
	UseAnalyze:       {Reasoning: "off", Temperature: ptrTo(0.2), MaxOutputTokens: 2048, TimeoutMS: 120_000},
	UseQuery:         {Reasoning: "off", Temperature: ptrTo(0.0), MaxOutputTokens: 256, TimeoutMS: 1_500},
	UseAsk:           {Reasoning: "low", Temperature: ptrTo(0.3), MaxOutputTokens: 1024, TimeoutMS: 120_000},
	UseDescribeImage: {Reasoning: "off", Temperature: ptrTo(0.2), MaxOutputTokens: 1024, TimeoutMS: 120_000},
	UseDescribeVideo: {Reasoning: "off", Temperature: ptrTo(0.2), MaxOutputTokens: 2048, TimeoutMS: 300_000},
}

// effectiveUse is the binding's override of use over DefaultUses; zero fields keep the default.
func effectiveUse(use Use, overrides map[Use]UseSettings) UseSettings {
	u := DefaultUses[use]
	if u.Temperature != nil {
		t := *u.Temperature
		u.Temperature = &t // what the caller gets is its own: DefaultUses stays as it is
	}
	if o, ok := overrides[use]; ok {
		if o.Reasoning != "" {
			u.Reasoning = o.Reasoning
		}
		if o.Temperature != nil {
			t := *o.Temperature
			u.Temperature = &t
		}
		if o.MaxOutputTokens > 0 {
			u.MaxOutputTokens = o.MaxOutputTokens
		}
		if o.TimeoutMS > 0 {
			u.TimeoutMS = o.TimeoutMS
		}
	}
	return u
}

// useOf is the request's use, with the role's default when it names none; a use of another role is
// an error.
func useOf(role Role, use Use) (Use, error) {
	if use == "" {
		if role == RoleVision {
			return UseDescribeImage, nil
		}
		return UseAnalyze, nil
	}
	if use.Role() != role {
		return "", fmt.Errorf("ai: use %q belongs to the %s role, not %s", use, use.Role(), role)
	}
	return use, nil
}

// EstimatePrompt is the token estimate Chat uses to cap the answer: 8, plus EstimateTokens of the
// system prompt and of the schema, plus for each message 8 and, per part, EstimateTokens of a text,
// 1600 for an image, or 32 per started second of audio (30 s when the audio does not parse).
func EstimatePrompt(req ChatRequest) int {
	n := 8 + EstimateTokens(req.System) + EstimateTokens(string(req.Schema))
	for _, m := range req.Messages {
		n += 8
		for _, p := range m.Parts {
			switch {
			case len(p.ImageJPEG) > 0:
				n += 1600
			case len(p.AudioWAV) > 0:
				seconds := 30
				if info, err := parseWAV(p.AudioWAV); err == nil {
					seconds = int(math.Ceil(info.Duration.Seconds()))
				}
				n += 32 * seconds
			default:
				n += EstimateTokens(p.Text)
			}
		}
	}
	return n
}
