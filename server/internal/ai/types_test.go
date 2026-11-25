// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package ai_test

import (
	"errors"
	"fmt"
	"slices"
	"testing"

	"github.com/syvoray/sfm/server/internal/ai"
)

func TestParkReason(t *testing.T) {
	cases := []struct {
		role ai.Role
		err  error
		want string
		ok   bool
	}{
		{ai.RoleVision, ai.ErrUnavailable, "model:vision", true},
		{ai.RoleASR, ai.ErrNoModel, "nomodel:asr", true},
		{ai.RoleChat, ai.ErrBudget, "budget:chat", true},
		{ai.RoleEmbed, fmt.Errorf("embed batch 3: %w", ai.ErrUnavailable), "model:embed", true},
		{ai.RoleChat, ai.ErrInvalidOutput, "", false},
		{ai.RoleChat, errors.New("boom"), "", false},
		{ai.RoleChat, nil, "", false},
	}
	for _, tc := range cases {
		got, ok := ai.ParkReason(tc.role, tc.err)
		if got != tc.want || ok != tc.ok {
			t.Errorf("ParkReason(%s, %v) = (%q, %v), want (%q, %v)", tc.role, tc.err, got, ok, tc.want, tc.ok)
		}
	}
}

func TestParseRole(t *testing.T) {
	if len(ai.Roles) != 5 {
		t.Fatalf("Roles = %v", ai.Roles)
	}
	for _, r := range ai.Roles {
		if got, err := ai.ParseRole(string(r)); err != nil || got != r {
			t.Errorf("ParseRole(%q) = %q, %v", r, got, err)
		}
	}
	for _, bad := range []string{"", "Chat", "llm", "chat ", "embedding"} {
		if _, err := ai.ParseRole(bad); err == nil {
			t.Errorf("ParseRole(%q) must fail", bad)
		}
	}
}

func TestUsesBelongToTheirRole(t *testing.T) {
	want := map[ai.Use]ai.Role{
		ai.UseAnalyze: ai.RoleChat, ai.UseQuery: ai.RoleChat, ai.UseAsk: ai.RoleChat,
		ai.UseDescribeImage: ai.RoleVision, ai.UseDescribeVideo: ai.RoleVision,
	}
	for u, r := range want {
		if u.Role() != r {
			t.Errorf("%s.Role() = %s, want %s", u, u.Role(), r)
		}
	}
	if got := ai.UsesOf(ai.RoleChat); !slices.Equal(got, []ai.Use{ai.UseAnalyze, ai.UseQuery, ai.UseAsk}) {
		t.Errorf("UsesOf(chat) = %v", got)
	}
	if got := ai.UsesOf(ai.RoleVision); !slices.Equal(got, []ai.Use{ai.UseDescribeImage, ai.UseDescribeVideo}) {
		t.Errorf("UsesOf(vision) = %v", got)
	}
	for _, r := range []ai.Role{ai.RoleASR, ai.RoleEmbed, ai.RoleRerank} {
		if got := ai.UsesOf(r); len(got) != 0 {
			t.Errorf("UsesOf(%s) = %v, want none", r, got)
		}
	}
}

// The strings other plans park on, store and switch on.
func TestContractValues(t *testing.T) {
	pairs := [][2]string{
		{string(ai.RoleChat), "chat"}, {string(ai.RoleVision), "vision"}, {string(ai.RoleASR), "asr"},
		{string(ai.RoleEmbed), "embed"}, {string(ai.RoleRerank), "rerank"},
		{string(ai.UseAnalyze), "analyze"}, {string(ai.UseQuery), "query"}, {string(ai.UseAsk), "ask"},
		{string(ai.UseDescribeImage), "describe_image"}, {string(ai.UseDescribeVideo), "describe_video"},
		{string(ai.EmbedQuery), "query"}, {string(ai.EmbedDocument), "document"},
		{ai.EventStatus, "ai.status"},
	}
	for _, p := range pairs {
		if p[0] != p[1] {
			t.Errorf("got %q, want %q", p[0], p[1])
		}
	}
	if ai.ErrNoModel.Error() != "ai: the role has no model" || ai.ErrBudget.Error() != "ai: the daily budget is exhausted" {
		t.Errorf("error texts differ from the contract: %q, %q", ai.ErrNoModel, ai.ErrBudget)
	}
	if ai.MinOutputTokens != 64 || ai.ErrPromptTooLong.Error() != "ai: the prompt leaves no room for the answer in the model's context window" {
		t.Errorf("MinOutputTokens = %d, ErrPromptTooLong = %q; differ from the contract", ai.MinOutputTokens, ai.ErrPromptTooLong)
	}
}
