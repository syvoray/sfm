// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package adapters

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"maps"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"slices"

	"github.com/syvoray/sfm/server/internal/ai"
)

// Transcribe posts to Settings.ASR.Path (default /audio/transcriptions): multipart with file "audio.wav"
// (audio/wav), model, response_format=json, and language and prompt when set; or, with Settings.ASR.Body
// "json", {"model","input_audio":{"data","format":"wav"},"language"}. It reads text, language,
// usage.seconds and usage.cost.
func (o *OpenAI) Transcribe(ctx context.Context, call ai.ASRCall) (ai.ASRResult, error) {
	s := o.ep.Settings.ASR
	path := s.Path
	if path == "" {
		path = "/audio/transcriptions"
	}
	var reply struct {
		Text     string `json:"text"`
		Language string `json:"language"`
		Usage    *struct {
			Seconds *float64 `json:"seconds"`
			Cost    *float64 `json:"cost"`
		} `json:"usage"`
	}
	if s.Body == "json" {
		body := map[string]any{"model": call.Model,
			"input_audio": map[string]any{"data": base64.StdEncoding.EncodeToString(call.WAV), "format": "wav"}}
		if call.Language != "" {
			body["language"] = call.Language
		}
		deepMerge(body, s.ExtraBody)
		if err := postJSON(ctx, o.ep, path, body, &reply); err != nil {
			return ai.ASRResult{}, err
		}
	} else {
		form, contentType, err := transcriptionForm(call, s.ExtraBody)
		if err != nil {
			return ai.ASRResult{}, err
		}
		if err := send(ctx, o.ep, http.MethodPost, path, form, contentType, &reply); err != nil {
			return ai.ASRResult{}, err
		}
	}
	res := ai.ASRResult{Text: reply.Text, Language: reply.Language}
	if u := reply.Usage; u != nil {
		if u.Seconds != nil {
			res.Usage.AudioSeconds = *u.Seconds
		}
		if u.Cost != nil {
			c := *u.Cost
			res.Cost = &c
		}
	}
	return res, nil
}

// transcriptionForm is the multipart body of OpenAI's transcription route, with each top-level field
// of extra as one more form field (a string as it is, anything else as its JSON).
func transcriptionForm(call ai.ASRCall, extra map[string]any) (*bytes.Buffer, string, error) {
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	h := textproto.MIMEHeader{}
	h.Set("Content-Disposition", `form-data; name="file"; filename="audio.wav"`)
	h.Set("Content-Type", "audio/wav")
	part, err := mw.CreatePart(h)
	if err == nil {
		_, err = part.Write(call.WAV)
	}
	fields := [][2]string{{"model", call.Model}, {"response_format", "json"}}
	if call.Language != "" {
		fields = append(fields, [2]string{"language", call.Language})
	}
	if call.Prompt != "" {
		fields = append(fields, [2]string{"prompt", call.Prompt})
	}
	for _, k := range slices.Sorted(maps.Keys(extra)) {
		v, ok := extra[k].(string)
		if !ok {
			b, jerr := json.Marshal(extra[k])
			if jerr != nil {
				return nil, "", fmt.Errorf("adapters: transcription form: %w", jerr)
			}
			v = string(b)
		}
		fields = append(fields, [2]string{k, v})
	}
	for _, f := range fields {
		if err == nil {
			err = mw.WriteField(f[0], f[1])
		}
	}
	if err == nil {
		err = mw.Close()
	}
	if err != nil {
		return nil, "", fmt.Errorf("adapters: transcription form: %w", err)
	}
	return &buf, mw.FormDataContentType(), nil
}
