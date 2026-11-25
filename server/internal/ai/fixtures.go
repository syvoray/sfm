// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package ai

import (
	_ "embed"
	"slices"
)

// What the probe fixtures hold (fixtures/generate.sh makes them).
const (
	ProbeImageNumber = "48217"                                                     // what probe-number.jpg shows
	ProbeSpeechText  = "The weather is sunny today and the train arrives at noon." // what probe-speech.wav says
)

var (
	//go:embed fixtures/probe-number.jpg
	probeNumberJPEG []byte
	//go:embed fixtures/probe-speech.wav
	probeSpeechWAV []byte
)

// ProbeImageJPEG is 640×240, black digits on white (embedded); each call returns a copy.
func ProbeImageJPEG() []byte { return slices.Clone(probeNumberJPEG) }

// ProbeSpeechWAV is mono, 16 kHz, 16-bit PCM, 3.075 s (embedded); each call returns a copy.
func ProbeSpeechWAV() []byte { return slices.Clone(probeSpeechWAV) }
