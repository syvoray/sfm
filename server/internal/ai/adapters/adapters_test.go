// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package adapters_test

import (
	"testing"

	"github.com/syvoray/sfm/server/internal/ai"
	"github.com/syvoray/sfm/server/internal/ai/adapters"
	"github.com/syvoray/sfm/server/internal/ai/catalog"
)

var _ ai.Protocols = adapters.Protocols{}

func TestProtocolsBuildsEveryAdapter(t *testing.T) {
	p, ep := adapters.New(), endpoint(t, "vllm", "http://127.0.0.1:1")
	if c, err := p.Chat(catalog.AdapterOpenAI, ep); err != nil || c == nil {
		t.Errorf("openai chat: %v", err)
	}
	if c, err := p.Chat(catalog.AdapterAnthropic, ep); err != nil || c == nil {
		t.Errorf("anthropic chat: %v", err)
	}
	if _, err := p.Chat(catalog.AdapterRerankHTTP, ep); err == nil {
		t.Error("rerank-http cannot chat")
	}
	if _, err := p.Embed(catalog.AdapterAnthropic, ep); err == nil {
		t.Error("anthropic cannot embed")
	}
	if _, err := p.Rerank(catalog.AdapterRerankLLM, ep, ai.ChatRef{}); err == nil {
		t.Error("rerank-llm without a chat protocol must fail")
	}
	chat, _ := p.Chat(catalog.AdapterOpenAI, ep)
	if r, err := p.Rerank(catalog.AdapterRerankLLM, ep, ai.ChatRef{Chat: chat, Tier: catalog.TierJSONSchema}); err != nil || r == nil {
		t.Errorf("rerank-llm: %v", err)
	}
	if a, err := p.ASR(catalog.AdapterASRChat, ep, ai.ChatRef{Chat: chat}); err != nil || a == nil {
		t.Errorf("asr-chat: %v", err)
	}
	if _, err := p.ASR("whisper", ep, ai.ChatRef{}); err == nil {
		t.Error("unknown adapter must fail")
	}
}

func TestProtocolsNameTheProblem(t *testing.T) {
	p, ep := adapters.New(), endpoint(t, "vllm", "http://127.0.0.1:1")
	if _, err := p.Chat(catalog.AdapterRerankHTTP, ep); err == nil || err.Error() != `adapters: adapter "rerank-http" cannot chat` {
		t.Errorf("err = %v", err)
	}
	if _, err := p.Embed("cohere", ep); err == nil || err.Error() != `adapters: unknown adapter "cohere"` {
		t.Errorf("err = %v", err)
	}
	if _, err := p.ASR(catalog.AdapterASRChat, ep, ai.ChatRef{}); err == nil {
		t.Error("asr-chat without a chat protocol must fail")
	}
}
