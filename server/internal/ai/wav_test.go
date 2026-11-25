// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package ai

import (
	"encoding/binary"
	"math"
	"slices"
	"testing"
	"time"
)

func TestParseWAV(t *testing.T) {
	b := make([]byte, 44+64000)
	copy(b, "RIFF")
	binary.LittleEndian.PutUint32(b[4:], uint32(36+64000))
	copy(b[8:], "WAVEfmt ")
	binary.LittleEndian.PutUint32(b[16:], 16)
	binary.LittleEndian.PutUint16(b[20:], 1)
	binary.LittleEndian.PutUint16(b[22:], 1)
	binary.LittleEndian.PutUint32(b[24:], 16000)
	binary.LittleEndian.PutUint32(b[28:], 32000)
	binary.LittleEndian.PutUint16(b[32:], 2)
	binary.LittleEndian.PutUint16(b[34:], 16)
	copy(b[36:], "data")
	binary.LittleEndian.PutUint32(b[40:], 64000)
	info, err := parseWAV(b)
	if err != nil || info.SampleRate != 16000 || info.Channels != 1 || info.BitsPerSample != 16 || info.Duration != 2*time.Second {
		t.Errorf("info = %+v, %v", info, err)
	}
	streamed := slices.Clone(b)
	binary.LittleEndian.PutUint32(streamed[40:], 0xFFFFFFFF)
	if info, err := parseWAV(streamed); err != nil || info.Duration != 2*time.Second {
		t.Errorf("a streamed WAV with a bogus data size: %+v, %v", info, err)
	}
	notPCM := slices.Clone(b)
	binary.LittleEndian.PutUint16(notPCM[20:], 3)
	for name, bad := range map[string][]byte{"garbage": []byte("not a wav file at all"), "float": notPCM, "truncated": b[:30]} {
		if _, err := parseWAV(bad); err == nil {
			t.Errorf("%s: want an error", name)
		}
	}
}

func TestReduce(t *testing.T) {
	v, err := reduce([]float32{3, 4, 12}, 2)
	if err != nil || len(v) != 2 || math.Abs(float64(v[0])-0.6) > 1e-6 || math.Abs(float64(v[1])-0.8) > 1e-6 {
		t.Errorf("reduce = %v, %v", v, err)
	}
	if _, err := reduce([]float32{0, 0, 1}, 2); err == nil {
		t.Error("a vector that becomes zero after truncation must be an error")
	}
	if w, _ := reduce([]float32{1, 2, 2}, 0); len(w) != 3 || math.Abs(float64(w[0])-1.0/3) > 1e-6 {
		t.Errorf("no truncation: %v", w)
	}
}
