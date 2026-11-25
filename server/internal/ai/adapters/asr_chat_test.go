// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package adapters_test

import (
	"bytes"
	"context"
	"testing"

	"github.com/syvoray/sfm/server/internal/ai"
	"github.com/syvoray/sfm/server/internal/ai/adapters"
)

type fixedChat struct {
	reply string
	calls []ai.ChatCall
}

func (f *fixedChat) Chat(_ context.Context, c ai.ChatCall) (ai.ChatResult, error) {
	f.calls = append(f.calls, c)
	return ai.ChatResult{Text: f.reply, FinishReason: ai.FinishStop, Usage: ai.Usage{InputTokens: 80, OutputTokens: 9}}, nil
}

func (f *fixedChat) ChatStream(ctx context.Context, c ai.ChatCall, _ func(string)) (ai.ChatResult, error) {
	return f.Chat(ctx, c)
}

func TestASRChatSendsTheAudioAndStripsReasoning(t *testing.T) {
	chat := &fixedChat{reply: "<think>it is English</think> The weather is sunny today. "}
	res, err := adapters.NewASRChat(ai.ChatRef{Chat: chat}).Transcribe(context.Background(),
		ai.ASRCall{Model: "omni", WAV: []byte("RIFF"), Language: "en"})
	if err != nil {
		t.Fatal(err)
	}
	if res.Text != "The weather is sunny today." || res.Language != "en" || res.Usage.InputTokens != 80 {
		t.Errorf("result = %+v", res)
	}
	parts := chat.calls[0].Messages[0].Parts
	if len(parts) != 2 || parts[0].Text != "Transcribe this audio. The language is probably en." || !bytes.Equal(parts[1].AudioWAV, []byte("RIFF")) {
		t.Errorf("parts = %+v", parts)
	}
	if chat.calls[0].Model != "omni" || chat.calls[0].Output != "" {
		t.Errorf("call = %+v", chat.calls[0])
	}
}

func TestASRChatPassesTheContext(t *testing.T) {
	chat := &fixedChat{reply: "SFM uses Qwen."}
	if _, err := adapters.NewASRChat(ai.ChatRef{Chat: chat}).Transcribe(context.Background(),
		ai.ASRCall{Model: "omni", WAV: []byte("RIFF"), Prompt: "SFM, Qwen"}); err != nil {
		t.Fatal(err)
	}
	if got := chat.calls[0].Messages[0].Parts[0].Text; got != "Transcribe this audio. Context: SFM, Qwen." {
		t.Errorf("text = %q", got)
	}
}
