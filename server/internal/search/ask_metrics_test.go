// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package search

import (
	"context"
	"errors"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promhttp"

	"github.com/syvoray/sfm/server/internal/ai"
)

func askScrape(t *testing.T, reg *prometheus.Registry) string {
	t.Helper()
	rec := httptest.NewRecorder()
	promhttp.HandlerFor(reg, promhttp.HandlerOpts{}).ServeHTTP(rec, httptest.NewRequest("GET", "/metrics", nil))
	return rec.Body.String()
}

func TestAskMetricsCountOutcomesPhasesAndCitations(t *testing.T) {
	reg := prometheus.NewRegistry()
	m := NewAskMetrics(reg)
	found := func() *askStubPassages { return &askStubPassages{passages: askTwoPassages()} }
	ask := func(passages AskPassages, chat AskChat, question string, sink AskSink) {
		_ = NewAsker(passages, chat, AskOptions{Metrics: m}).Ask(context.Background(), askUserA, AskRequest{Question: question}, sink)
	}
	down := askReadyChat(nil)
	down.status.Available = false
	broken := askReadyChat(func(_ context.Context, _ ai.ChatRequest, onDelta func(string)) (ai.ChatResponse, error) {
		onDelta("O reajuste ")
		return ai.ChatResponse{}, errors.New("connection reset")
	})

	ask(found(), askReadyChat(askSay(ai.Usage{}, "A [1]. B [9].")), "secret question", &askRecorder{})           // answered: one valid, one unknown citation
	ask(found(), askReadyChat(askSay(ai.Usage{}, "No citation at all.")), "q", &askRecorder{})                   // answered, uncited
	ask(&askStubPassages{}, askReadyChat(nil), "q", &askRecorder{})                                              // no_sources
	ask(found(), askReadyChat(nil), " ", &askRecorder{})                                                         // rejected
	ask(found(), down, "q", &askRecorder{})                                                                      // unavailable
	ask(&askStubPassages{err: errors.New("qdrant: connection refused")}, askReadyChat(nil), "q", &askRecorder{}) // failed before the stream
	ask(found(), broken, "q", &askRecorder{})                                                                    // failed after the stream started
	ask(found(), askReadyChat(askSay(ai.Usage{}, "ok [1]")), "q", &askRecorder{failDeltas: 1})                   // cancelled

	out := askScrape(t, reg)
	for _, want := range []string{
		`sfm_ask_requests_total{outcome="answered"} 2`,
		`sfm_ask_requests_total{outcome="cancelled"} 1`,
		`sfm_ask_requests_total{outcome="failed"} 2`,
		`sfm_ask_requests_total{outcome="no_sources"} 1`,
		`sfm_ask_requests_total{outcome="rejected"} 1`,
		`sfm_ask_requests_total{outcome="unavailable"} 1`,
		`sfm_ask_duration_seconds_count{phase="retrieval"} 5`,
		`sfm_ask_duration_seconds_count{phase="first_delta"} 4`,
		`sfm_ask_duration_seconds_count{phase="total"} 3`,
		`sfm_ask_unknown_citations_total 1`,
		`sfm_ask_answers_without_citation_total 1`,
		`sfm_ask_passages_dropped_total 0`,
		`sfm_ask_in_flight 0`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %s", want)
		}
	}
	if strings.Contains(out, "secret question") {
		t.Error("the question leaked into the metrics")
	}
}

func TestAskMetricsCountDroppedPassagesAndQuestionsInFlight(t *testing.T) {
	reg := prometheus.NewRegistry()
	running, release := make(chan struct{}), make(chan struct{})
	chat := askReadyChat(func(_ context.Context, _ ai.ChatRequest, onDelta func(string)) (ai.ChatResponse, error) {
		close(running)
		<-release
		onDelta("ok [1]")
		return ai.ChatResponse{}, nil
	})
	chat.limits = ai.Limits{ContextTokens: 8192, MaxOutputTokens: 2048} // room for the best 5 of 12 (see TestAskDropsTheLowestRankedPassagesToFitTheContext)
	asker := NewAsker(&askStubPassages{passages: askTestPassages(12, 3000)}, chat, AskOptions{Metrics: NewAskMetrics(reg)})

	done := make(chan error)
	go func() { done <- asker.Ask(context.Background(), askUserA, AskRequest{Question: "q"}, &askRecorder{}) }()
	<-running
	if out := askScrape(t, reg); !strings.Contains(out, "sfm_ask_in_flight 1") {
		t.Errorf("in flight while answering:\n%s", out)
	}
	close(release)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	out := askScrape(t, reg)
	if !strings.Contains(out, "sfm_ask_in_flight 0") || !strings.Contains(out, "sfm_ask_passages_dropped_total 7") {
		t.Errorf("after the answer:\n%s", out)
	}
}

// The time to the first piece of the answer is observed once per answer, streamed or not, and
// every outcome is a series from the start, at zero.
func TestAskMetricsTimeTheFirstPieceOnce(t *testing.T) {
	reg := prometheus.NewRegistry()
	m := NewAskMetrics(reg)
	if out := askScrape(t, reg); !strings.Contains(out, `sfm_ask_requests_total{outcome="cancelled"} 0`) {
		t.Errorf("every outcome must be a series from the start:\n%s", out)
	}
	whole := askReadyChat(func(context.Context, ai.ChatRequest, func(string)) (ai.ChatResponse, error) {
		return ai.ChatResponse{Text: "ok [1]"}, nil
	})
	for _, chat := range []*askStubChat{askReadyChat(askSay(ai.Usage{}, "um ", "dois ", "[1]")), whole} {
		err := NewAsker(&askStubPassages{passages: askTwoPassages()}, chat, AskOptions{Metrics: m}).
			Ask(context.Background(), askUserA, AskRequest{Question: "q"}, &askRecorder{})
		if err != nil {
			t.Fatal(err)
		}
	}
	if out := askScrape(t, reg); !strings.Contains(out, `sfm_ask_duration_seconds_count{phase="first_delta"} 2`) {
		t.Errorf("first_delta must be observed once per answer, streamed or not:\n%s", out)
	}
}
