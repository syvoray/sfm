// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package ai

import (
	"encoding/binary"
	"errors"
	"time"
)

// wavInfo describes the audio of a PCM WAV file.
type wavInfo struct {
	SampleRate, Channels, BitsPerSample, DataBytes int
	Duration                                       time.Duration
}

var (
	errNotWAV    = errors.New("ai: not a WAV file")
	errNotPCM    = errors.New("ai: the WAV file is not PCM")
	errWAVNoData = errors.New("ai: the WAV file has no audio data")
)

// parseWAV reads the format and the length of a WAV file. PCM only; a data chunk whose size runs
// past the end takes what is there (a stream written before its length was known).
func parseWAV(b []byte) (wavInfo, error) {
	if len(b) < 12 || string(b[0:4]) != "RIFF" || string(b[8:12]) != "WAVE" {
		return wavInfo{}, errNotWAV
	}
	var info wavInfo
	haveFormat := false
	for pos := 12; pos+8 <= len(b); {
		id, size, body := string(b[pos:pos+4]), int(binary.LittleEndian.Uint32(b[pos+4:pos+8])), pos+8
		switch id {
		case "fmt ":
			if size < 16 || body+16 > len(b) {
				return wavInfo{}, errNotWAV
			}
			if binary.LittleEndian.Uint16(b[body:]) != 1 {
				return wavInfo{}, errNotPCM
			}
			info.Channels = int(binary.LittleEndian.Uint16(b[body+2:]))
			info.SampleRate = int(binary.LittleEndian.Uint32(b[body+4:]))
			info.BitsPerSample = int(binary.LittleEndian.Uint16(b[body+14:]))
			haveFormat = true
		case "data":
			if !haveFormat {
				return wavInfo{}, errNotWAV
			}
			if avail := len(b) - body; size < 0 || size > avail {
				size = avail
			}
			perSecond := info.SampleRate * info.Channels * info.BitsPerSample / 8
			if perSecond <= 0 {
				return wavInfo{}, errNotWAV
			}
			info.DataBytes = size
			info.Duration = time.Duration(int64(size) * int64(time.Second) / int64(perSecond))
			return info, nil
		}
		next := body + size + size%2 // chunks are padded to an even size
		if next <= pos || next > len(b) {
			break
		}
		pos = next
	}
	return wavInfo{}, errWAVNoData
}
