// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package extract

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/syvoray/sfm/server/internal/toolrun"
)

// Audio is a decoded audio track ready for transcription.
type Audio struct {
	WAVPath    string // mono, 16 kHz, 16-bit PCM
	DurationMS int64
	Silences   []Interval
}

// The PCM that DecodeAudio writes: 16 kHz, 16-bit, mono, so 32 bytes per millisecond.
const (
	wavRate       = 16_000
	wavBytesPerMS = wavRate * 2 / 1000
)

var errNotOurWAV = errors.New("extract: not a 16 kHz 16-bit mono PCM WAV")

// DecodeAudio converts the first audio stream of src into a mono 16 kHz WAV at dst, reading at most
// limit of it, and reports the silences (-30 dB for 0.3 s or more) in the same pass. No audio
// stream gives ErrNoAudio; anything ffmpeg cannot read gives ErrUnparseable. Bit-exact output.
// The deadline is the larger of Base's and limit/5 + 1 min.
func (t Tools) DecodeAudio(ctx context.Context, src, dst string, limit time.Duration) (Audio, error) {
	if limit <= 0 {
		return Audio{}, errors.New("extract: decode audio: the limit must be positive")
	}
	out, err := toolrun.Run(ctx, "ffmpeg", []string{"-nostdin", "-hide_banner", "-nostats", "-v", "error", "-y",
		"-t", secondsArg(limit), "-i", src, "-vn", "-sn", "-dn", "-map", "0:a:0",
		"-af", "aresample=16000,aformat=sample_fmts=s16:channel_layouts=mono,silencedetect=noise=-30dB:d=0.3,ametadata=mode=print:file=-",
		"-c:a", "pcm_s16le", "-fflags", "+bitexact", "-flags:a", "+bitexact", "-f", "wav", dst}, t.mediaOpts(limit))
	if err != nil {
		// Only the failed -map means no audio: "Error opening output", which follows it, also
		// comes when dst cannot be written.
		var ee *toolrun.ExitError
		if errors.As(err, &ee) && !ee.TimedOut && strings.Contains(ee.Stderr, "matches no streams") {
			return Audio{}, ErrNoAudio
		}
		return Audio{}, toolErr(err)
	}
	f, err := os.Open(dst)
	if err != nil {
		return Audio{}, err
	}
	defer func() { _ = f.Close() }()
	_, size, err := wavData(f)
	if err != nil {
		return Audio{}, err
	}
	duration := size / wavBytesPerMS
	return Audio{WAVPath: dst, DurationMS: duration, Silences: parseSilences(string(out), duration)}, nil
}

// CutWAV writes the part w of a WAV written by DecodeAudio to dst, with a canonical 44-byte header.
// A window past the end is clipped; one entirely past it is an error.
func CutWAV(src, dst string, w Interval) (err error) {
	if w.StartMS < 0 || w.EndMS <= w.StartMS {
		return fmt.Errorf("extract: cut [%d, %d): not a window", w.StartMS, w.EndMS)
	}
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer func() { _ = in.Close() }()
	offset, size, err := wavData(in)
	if err != nil {
		return err
	}
	total := size / wavBytesPerMS
	if w.StartMS >= total {
		return fmt.Errorf("extract: cut [%d, %d): the audio ends at %d ms", w.StartMS, w.EndMS, total)
	}
	from, to := w.StartMS*wavBytesPerMS, min(w.EndMS, total)*wavBytesPerMS
	out, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	defer func() {
		if cerr := out.Close(); err == nil {
			err = cerr
		}
		if err != nil {
			_ = os.Remove(dst)
		}
	}()
	if _, err = out.Write(wavHeader(uint32(to - from))); err != nil {
		return err
	}
	_, err = io.Copy(out, io.NewSectionReader(in, offset+from, to-from))
	return err
}

// wavHeader is the canonical 44-byte header for n bytes of DecodeAudio's PCM.
func wavHeader(n uint32) []byte {
	le := binary.LittleEndian
	h := make([]byte, 0, 44)
	h = append(h, "RIFF"...)
	h = le.AppendUint32(h, 36+n)
	h = append(h, "WAVEfmt "...)
	h = le.AppendUint32(h, 16)                 // fmt chunk size
	h = le.AppendUint16(h, 1)                  // PCM
	h = le.AppendUint16(h, 1)                  // mono
	h = le.AppendUint32(h, wavRate)            // samples per second
	h = le.AppendUint32(h, wavBytesPerMS*1000) // bytes per second
	h = le.AppendUint16(h, 2)                  // bytes per sample
	h = le.AppendUint16(h, 16)                 // bits per sample
	h = append(h, "data"...)
	return le.AppendUint32(h, n)
}

// wavData walks the RIFF chunks of f, a WAV written by DecodeAudio, and returns where its samples
// start and how many bytes of them the file holds, in whole samples. Another format is an error.
func wavData(f *os.File) (offset, length int64, err error) {
	st, err := f.Stat()
	if err != nil {
		return 0, 0, err
	}
	le := binary.LittleEndian
	var head [12]byte
	if _, err := f.ReadAt(head[:], 0); err != nil || string(head[:4]) != "RIFF" || string(head[8:]) != "WAVE" {
		return 0, 0, errNotOurWAV
	}
	pcm := false
	for pos := int64(len(head)); pos+8 <= st.Size(); {
		var chunk [8]byte
		if _, err := f.ReadAt(chunk[:], pos); err != nil {
			return 0, 0, err
		}
		size, body := int64(le.Uint32(chunk[4:])), pos+8
		switch string(chunk[:4]) {
		case "fmt ":
			var fm [16]byte
			if size < int64(len(fm)) {
				return 0, 0, errNotOurWAV
			}
			if _, err := f.ReadAt(fm[:], body); err != nil {
				return 0, 0, err
			}
			tag := le.Uint16(fm[0:])
			pcm = (tag == 1 || tag == 0xFFFE) && le.Uint16(fm[2:]) == 1 && le.Uint32(fm[4:]) == wavRate && le.Uint16(fm[14:]) == 16
		case "data":
			if !pcm {
				return 0, 0, errNotOurWAV
			}
			return body, min(size, st.Size()-body) &^ 1, nil
		}
		pos = body + size + size&1 // a chunk of odd size is padded
	}
	return 0, 0, errNotOurWAV
}
