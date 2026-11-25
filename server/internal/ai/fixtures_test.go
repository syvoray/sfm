// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package ai

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"image/jpeg"
	"testing"
	"time"
)

func TestFixturesAreTheCommittedFiles(t *testing.T) {
	for name, tc := range map[string]struct {
		b    []byte
		hash string
	}{
		"probe-number.jpg": {ProbeImageJPEG(), "ccaee10dcf60348aa5c8620541f7e2faad760f1fe6199d20e86ccabd550ef5db"},
		"probe-speech.wav": {ProbeSpeechWAV(), "6890d63f8f1c333f28db443a0664e275a1ad49d86a0fb22fd47c5d1be32861f8"},
	} {
		if sum := sha256.Sum256(tc.b); hex.EncodeToString(sum[:]) != tc.hash {
			t.Errorf("%s: sha256 %x, want %s", name, sum, tc.hash)
		}
	}
	cfg, err := jpeg.DecodeConfig(bytes.NewReader(ProbeImageJPEG()))
	if err != nil || cfg.Width != 640 || cfg.Height != 240 {
		t.Errorf("image = %+v, %v", cfg, err)
	}
	info, err := parseWAV(ProbeSpeechWAV())
	if err != nil || info.SampleRate != 16000 || info.Channels != 1 || info.BitsPerSample != 16 || info.Duration != 3075*time.Millisecond {
		t.Errorf("speech = %+v, %v", info, err)
	}
}
