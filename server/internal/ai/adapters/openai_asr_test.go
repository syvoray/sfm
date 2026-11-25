// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package adapters_test

import (
	"bytes"
	"context"
	"encoding/base64"
	"io"
	"net/http"
	"net/url"
	"testing"

	"github.com/syvoray/sfm/server/internal/ai"
	"github.com/syvoray/sfm/server/internal/ai/adapters"
)

var wav = []byte("RIFF....WAVEfmt fake")

func TestRecordedTranscriptionMultipart(t *testing.T) {
	for preset, seconds := range map[string]float64{"openai": 3, "vllm": 0} {
		t.Run(preset, func(t *testing.T) {
			srv := replay(t, loadRecorded(t, preset, "asr"))
			res, err := adapters.NewOpenAI(endpoint(t, preset, srv.URL)).Transcribe(context.Background(),
				ai.ASRCall{Model: "whisper-large-v3", WAV: wav, Language: "en"})
			if err != nil {
				t.Fatal(err)
			}
			if res.Text != "The weather is sunny today." || res.Usage.AudioSeconds != seconds {
				t.Errorf("result = %+v", res)
			}
			req := srv.Requests()[0]
			r := &http.Request{Method: "POST", URL: &url.URL{}, Header: req.Header, Body: io.NopCloser(bytes.NewReader(req.Body))}
			if err := r.ParseMultipartForm(1 << 20); err != nil {
				t.Fatalf("not multipart: %v", err)
			}
			if req.Path != "/audio/transcriptions" || r.FormValue("model") != "whisper-large-v3" ||
				r.FormValue("response_format") != "json" || r.FormValue("language") != "en" {
				t.Errorf("form = %v at %s", r.MultipartForm.Value, req.Path)
			}
			f, h, err := r.FormFile("file")
			if err != nil || h.Filename != "audio.wav" || h.Header.Get("Content-Type") != "audio/wav" {
				t.Fatalf("file part: %v %+v", err, h)
			}
			if b, _ := io.ReadAll(f); !bytes.Equal(b, wav) {
				t.Errorf("file bytes differ")
			}
		})
	}
}

func TestRecordedTranscriptionJSONBody(t *testing.T) {
	srv := replay(t, loadRecorded(t, "openrouter", "asr"))
	res, err := adapters.NewOpenAI(endpoint(t, "openrouter", srv.URL)).Transcribe(context.Background(),
		ai.ASRCall{Model: "openai/whisper-large-v3", WAV: wav, Language: "en"})
	if err != nil {
		t.Fatal(err)
	}
	if res.Text != "The weather is sunny today." || res.Usage.AudioSeconds != 3.075 || res.Cost == nil || *res.Cost != 0.0001 {
		t.Errorf("result = %+v", res)
	}
	assertJSONEqual(t, srv.Requests()[0].Body, `{"model":"openai/whisper-large-v3","language":"en",
		"input_audio":{"data":"`+base64.StdEncoding.EncodeToString(wav)+`","format":"wav"},
		"provider":{"data_collection":"deny"}}`)
}

func TestTranscribeSendsThePromptToThePresetPath(t *testing.T) {
	srv := replay(t, recorded{Status: 200, Body: []byte(`{"text":"hi"}`)})
	if _, err := adapters.NewOpenAI(endpoint(t, "whispercpp", srv.URL)).Transcribe(context.Background(),
		ai.ASRCall{Model: "whisper-1", WAV: wav, Prompt: "SFM, Qwen"}); err != nil {
		t.Fatal(err)
	}
	req := srv.Requests()[0]
	r := &http.Request{Method: "POST", URL: &url.URL{}, Header: req.Header, Body: io.NopCloser(bytes.NewReader(req.Body))}
	if err := r.ParseMultipartForm(1 << 20); err != nil {
		t.Fatal(err)
	}
	if req.Path != "/v1/audio/transcriptions" || r.FormValue("prompt") != "SFM, Qwen" || r.FormValue("language") != "" {
		t.Errorf("form = %v at %s", r.MultipartForm.Value, req.Path)
	}
}
