// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package adapters

import (
	"errors"
	"fmt"

	"github.com/syvoray/sfm/server/internal/ai"
	"github.com/syvoray/sfm/server/internal/ai/catalog"
)

// Protocols implements ai.Protocols.
type Protocols struct{}

// New returns the production implementation of ai.Protocols.
func New() Protocols { return Protocols{} }

// errNoChat: an adapter that works through chat was asked for without its model's chat protocol.
var errNoChat = errors.New("needs the chat protocol of its model")

// cannot is the error for an adapter that is unknown or does not serve the role.
func cannot(adapter, what string) error {
	switch adapter {
	case catalog.AdapterOpenAI, catalog.AdapterAnthropic, catalog.AdapterRerankHTTP, catalog.AdapterRerankLLM, catalog.AdapterASRChat:
		return fmt.Errorf("adapters: adapter %q cannot %s", adapter, what)
	}
	return fmt.Errorf("adapters: unknown adapter %q", adapter)
}

// Chat builds the chat (and vision) protocol: openai, anthropic.
func (Protocols) Chat(adapter string, ep ai.Endpoint) (ai.ChatProtocol, error) {
	switch adapter {
	case catalog.AdapterOpenAI:
		return NewOpenAI(ep), nil
	case catalog.AdapterAnthropic:
		return NewAnthropic(ep), nil
	}
	return nil, cannot(adapter, "chat")
}

// Embed builds the embedding protocol: openai.
func (Protocols) Embed(adapter string, ep ai.Endpoint) (ai.EmbedProtocol, error) {
	if adapter == catalog.AdapterOpenAI {
		return NewOpenAI(ep), nil
	}
	return nil, cannot(adapter, "embed")
}

// Rerank builds the rerank protocol: rerank-http; rerank-llm needs chat.Chat.
func (Protocols) Rerank(adapter string, ep ai.Endpoint, chat ai.ChatRef) (ai.RerankProtocol, error) {
	switch adapter {
	case catalog.AdapterRerankHTTP:
		return NewRerankHTTP(ep), nil
	case catalog.AdapterRerankLLM:
		if chat.Chat == nil {
			return nil, fmt.Errorf("adapters: %s %w", adapter, errNoChat)
		}
		return NewRerankLLM(chat), nil
	}
	return nil, cannot(adapter, "rerank")
}

// ASR builds the transcription protocol: openai; asr-chat needs chat.Chat.
func (Protocols) ASR(adapter string, ep ai.Endpoint, chat ai.ChatRef) (ai.ASRProtocol, error) {
	switch adapter {
	case catalog.AdapterOpenAI:
		return NewOpenAI(ep), nil
	case catalog.AdapterASRChat:
		if chat.Chat == nil {
			return nil, fmt.Errorf("adapters: %s %w", adapter, errNoChat)
		}
		return NewASRChat(chat), nil
	}
	return nil, cannot(adapter, "transcribe")
}

// Discoverer builds the model listing of a discovery method.
func (Protocols) Discoverer(method string, ep ai.Endpoint) (ai.Discoverer, error) {
	return NewDiscoverer(method, ep)
}
