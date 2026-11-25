// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package adapters

import (
	"context"

	"github.com/syvoray/sfm/server/internal/ai"
)

// ASRChat transcribes with a chat model that accepts audio.
type ASRChat struct {
	chat ai.ChatRef
}

// NewASRChat returns the adapter that transcribes through chat.
func NewASRChat(chat ai.ChatRef) *ASRChat { return &ASRChat{chat: chat} }

const asrChatSystem = "You transcribe speech. Reply with only the words spoken in the audio, " +
	"in the language they are spoken, without comments."

// Transcribe sends the audio in one chat message and returns the reply without its reasoning.
func (a *ASRChat) Transcribe(ctx context.Context, call ai.ASRCall) (ai.ASRResult, error) {
	text := "Transcribe this audio."
	if call.Language != "" {
		text += " The language is probably " + call.Language + "."
	}
	if call.Prompt != "" {
		text += " Context: " + call.Prompt + "."
	}
	res, err := a.chat.Chat.Chat(ctx, ai.ChatCall{
		Model: call.Model, System: asrChatSystem, Extra: a.chat.Extra,
		Messages: []ai.Message{{Role: "user", Parts: []ai.Part{{Text: text}, {AudioWAV: call.WAV}}}},
	})
	if err != nil {
		return ai.ASRResult{}, err
	}
	return ai.ASRResult{Text: ai.StripReasoning(res.Text), Language: call.Language, Usage: res.Usage, Cost: res.Cost}, nil
}
