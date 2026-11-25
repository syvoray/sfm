// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package search

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/syvoray/sfm/server/internal/ai"
	"github.com/syvoray/sfm/server/internal/apperr"
	"github.com/syvoray/sfm/server/internal/fakeai"
	"github.com/syvoray/sfm/server/internal/store"
	"github.com/syvoray/sfm/server/internal/testutil/pgtest"
)

// askFakeAI returns a real ai.Service whose five roles are bound to a fresh fakeai server.
func askFakeAI(t *testing.T) (*ai.Service, *fakeai.Server) {
	t.Helper()
	ctx := context.Background()
	dsn := pgtest.NewDatabase(t)
	if _, err := store.Migrate(ctx, dsn); err != nil {
		t.Fatal(err)
	}
	st, err := store.Open(ctx, dsn, 10*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(st.Close)
	return fakeai.NewService(t, st)
}

func TestAskWithFakeAIStreamsTheScriptedAnswer(t *testing.T) {
	svc, fake := askFakeAI(t)
	fake.Script("ask-rent", "O reajuste segue o IGP-M [1], como diz a vistoria [2]. Veja também [7].")
	sink := &askRecorder{}

	err := NewAsker(&askStubPassages{passages: askTwoPassages()}, svc, AskOptions{}).
		Ask(context.Background(), askUserA, AskRequest{Question: "FAKE:ask-rent onde falo do reajuste?"}, sink)
	if err != nil {
		t.Fatal(err)
	}
	if got := sink.events(); !strings.HasPrefix(got, "sources delta") || !strings.HasSuffix(got, " done") {
		t.Fatalf("events = %q", got)
	}
	if got := strings.Join(sink.deltas, ""); got != "O reajuste segue o IGP-M [1], como diz a vistoria [2]. Veja também [7]." {
		t.Errorf("answer = %q", got)
	}
	if d := sink.done; d.Outcome != AskOutcomeAnswered || !slices.Equal(d.Citations, []int{1, 2}) {
		t.Errorf("done = %+v, want answered citing 1 and 2 (7 is not a source)", d)
	}
}

// Without a script the fake model repeats the user message, so the answer is what Ask sent.
func TestAskWithFakeAISendsThePromptThroughTheChatRole(t *testing.T) {
	svc, _ := askFakeAI(t)
	sink := &askRecorder{}

	err := NewAsker(&askStubPassages{passages: askTwoPassages()}, svc, AskOptions{Nonce: askFixedNonce}).
		Ask(context.Background(), askUserA, AskRequest{Question: "onde falo do reajuste?"}, sink)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := strings.Join(sink.deltas, ""), askUserPrompt("N0NCE", sink.sources, "onde falo do reajuste?"); got != want {
		t.Errorf("the model received:\n%s\n\nwant:\n%s", got, want)
	}
}

func TestAskWithFakeAIReportsAChatOutage(t *testing.T) {
	svc, fake := askFakeAI(t)
	fake.Down(ai.RoleChat, true)
	sink := &askRecorder{}

	err := NewAsker(&askStubPassages{passages: askTwoPassages()}, svc, AskOptions{}).
		Ask(context.Background(), askUserA, AskRequest{Question: "q"}, sink)
	// Before the health check notices, the outage shows up in the middle of the call instead.
	if kind, code := askCode(t, err); kind != apperr.Unavailable || (code != AskCodeUnavailable && code != AskCodeFailed) {
		t.Errorf("kind = %q, code = %q, want unavailable and chat_unavailable or chat_failed", kind, code)
	}
	if sink.done != nil {
		t.Error("an outage must never end in done")
	}
}
