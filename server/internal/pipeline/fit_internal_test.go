// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package pipeline

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/syvoray/sfm/server/internal/ai"
	"github.com/syvoray/sfm/server/internal/analysis"
	"github.com/syvoray/sfm/server/internal/notes"
)

// windowAI is an AI with a chat context of window tokens whose chat answers every part summary
// with a short text.
type windowAI struct{ window int }

func (w windowAI) Chat(context.Context, ai.Role, ai.ChatRequest) (ai.ChatResponse, error) {
	return ai.ChatResponse{Text: "Resumo curto da parte."}, nil
}
func (w windowAI) Transcribe(context.Context, string, string, bool) (string, string, error) {
	return "", "", errors.New("no call expected")
}
func (w windowAI) Limits(ai.Role) (ai.Limits, bool) { return ai.Limits{ContextTokens: w.window}, true }
func (w windowAI) Status(role ai.Role) ai.RoleStatus {
	return ai.RoleStatus{Role: role, Bound: true, Available: true}
}

// A file dense with "<<<" (merge-conflict markers) grows when DataBlock neutralises it: the budget
// must count the neutralised text, or the request leaves no room for the answer.
func TestFitBudgetsTheNeutralisedText(t *testing.T) {
	window := 8192
	in := NewIngest(IngestDeps{AI: windowAI{window: window}})
	base := AnalysisInput{FileName: "conflitos.txt", Taxonomy: analysis.DefaultTaxonomy()}
	req := BuildAnalysisRequest(base)
	budget := max(256, window-AnalysisOutputTokens-EstimateTokens(req.System)-EstimateTokens(string(req.Schema))-EstimateTokens(analysisMessage(base))-64)
	input := base
	input.Content = strings.Repeat("<<<<<<< HEAD\n", (3*budget)/13) // just inside the budget before neutralising
	if err := in.fit(context.Background(), uuid.Nil, &input); err != nil {
		t.Fatal(err)
	}
	if room := window - ai.EstimatePrompt(BuildAnalysisRequest(input)); room < ai.MinOutputTokens {
		t.Errorf("the request leaves %d tokens for the answer (minimum %d); summarised: %v", room, ai.MinOutputTokens, input.Summarised)
	}
}

// One note above the cap, or one dense page, is cut to the cap, never dropped whole.
func TestFitCutsTheLastNoteAndItemInsteadOfDroppingThem(t *testing.T) {
	for _, window := range []int{8192, 32768, 131072} {
		in := NewIngest(IngestDeps{AI: windowAI{window: window}})
		day := time.Date(2026, 11, 20, 0, 0, 0, 0, time.UTC)
		long := "COMEÇO " + strings.Repeat("O inquilino pagou o aluguel de março com atraso e combinou multa de 2%. ", 90)
		input := AnalysisInput{FileName: "contrato.pdf", Content: "texto curto", Notes: []notes.Note{
			{ID: uuid.New(), Text: "Contrato da casa da praia.", CreatedAt: day},
			{ID: uuid.New(), Text: long, CreatedAt: day.Add(time.Hour)},
		}}
		page := 1
		input.Visual = []VisualItem{{Page: &page, Caption: "Contrato", VisibleText: strings.Repeat("Cláusula 7. O locatário obriga-se a conservar o imóvel. ", 120)}}
		if err := in.fit(context.Background(), uuid.Nil, &input); err != nil {
			t.Fatal(err)
		}
		capped := min(NotesMaxTokens, (window-AnalysisOutputTokens)/4)
		if len(input.Notes) != 1 || !strings.HasPrefix(input.Notes[0].Text, "COMEÇO") || EstimateTokens(notesText(input.Notes)) > capped {
			t.Errorf("window %d: notes %d, the newest must stay, cut to the cap", window, len(input.Notes))
		}
		if len(input.Visual) != 1 || input.Visual[0].Caption != "Contrato" || EstimateTokens(visualText(input.Visual)) > capped {
			t.Errorf("window %d: visual items %d, the page must stay, cut to the cap", window, len(input.Visual))
		}
	}
}
