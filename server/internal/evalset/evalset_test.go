// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package evalset_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/syvoray/sfm/server/internal/analysis"
	"github.com/syvoray/sfm/server/internal/evalset"
	"github.com/syvoray/sfm/server/internal/pipeline"
)

func TestDefaultSetIsComplete(t *testing.T) {
	set, err := evalset.Default()
	if err != nil {
		t.Fatal(err)
	}
	if len(set.Cases) != 15 {
		t.Fatalf("%d cases, want 15", len(set.Cases))
	}
	keys := map[string]bool{}
	for _, c := range analysis.DefaultTaxonomy() {
		keys[c.Key] = false
	}
	seen := map[string]bool{}
	for _, c := range set.Cases {
		if _, ok := keys[c.Category]; !ok {
			t.Errorf("%s: %q is not a taxonomy key", c.File, c.Category)
		}
		keys[c.Category] = true
		if seen[c.File] {
			t.Errorf("%s appears twice", c.File)
		}
		seen[c.File] = true
		req, err := set.Request(c)
		if err != nil {
			t.Fatalf("%s: %v", c.File, err)
		}
		text := req.Messages[0].Parts[0].Text
		if !strings.Contains(text, pipeline.DataBlock("file_name", c.File)) || !strings.Contains(text, "<<<BEGIN content>>>") {
			t.Errorf("%s: the request does not carry the file:\n%s", c.File, text)
		}
		if c.Note != "" && !strings.Contains(text, c.Note) {
			t.Errorf("%s: the owner's note is missing", c.File)
		}
	}
	for k, covered := range keys {
		if !covered {
			t.Errorf("no case for category %q", k)
		}
	}
}

func TestScore(t *testing.T) {
	r := evalset.Score([]evalset.Outcome{
		{File: "a", Want: "finance", Got: "finance", TagCase: true, TagHit: true},
		{File: "b", Want: "legal", Got: "finance", TagCase: true},
		{File: "c", Want: "other", Err: "timeout"},
		{File: "d", Want: "travel", Got: "travel"},
	})
	if r.Correct != 2 || r.Total != 4 || r.Errors != 1 || r.Accuracy != 0.5 || r.TagHits != 1 || r.TagCases != 2 ||
		r.Confusion["legal"]["finance"] != 1 || r.Confusion["other"][""] != 1 || len(r.Confusion) != 2 {
		t.Errorf("report = %+v", r)
	}
}

// fakeEndpoint answers like an OpenAI-compatible server, with the category of answers[file].
func fakeEndpoint(t *testing.T, answers map[string]string, wrap func(string) string) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Model    string `json:"model"`
			Messages []struct {
				Role    string `json:"role"`
				Content string `json:"content"`
			} `json:"messages"`
			ResponseFormat struct {
				Type string `json:"type"`
			} `json:"response_format"`
		}
		if r.URL.Path != "/v1/chat/completions" || r.Header.Get("Authorization") != "Bearer k" ||
			json.NewDecoder(r.Body).Decode(&body) != nil || body.Model != "m" || body.ResponseFormat.Type != "json_schema" ||
			len(body.Messages) != 2 || body.Messages[0].Role != "system" {
			http.Error(w, "unexpected request", http.StatusBadRequest)
			return
		}
		category := ""
		for file, want := range answers {
			if strings.Contains(body.Messages[1].Content, pipeline.DataBlock("file_name", file)) {
				category = want
			}
		}
		reply := fmt.Sprintf(`{"title":"t","summary":"s","category":%q,"doc_type":"d","tags":["Aluguel"],"language":"pt-BR","entities":{"people":[],"organizations":[],"places":[],"products":[]},"key_dates":[],"amounts":[],"sensitivity":"none","suggested_name":"","confidence":0.9}`, category)
		_ = json.NewEncoder(w).Encode(map[string]any{"choices": []map[string]any{{"message": map[string]any{"role": "assistant", "content": wrap(reply)}}}})
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestRunAgainstAnOpenAICompatibleEndpoint(t *testing.T) {
	set, err := evalset.Default()
	if err != nil {
		t.Fatal(err)
	}
	answers := map[string]string{}
	for _, c := range set.Cases {
		answers[c.File] = c.Category
	}
	answers["teste-impressora.txt"] = "tech"
	srv := fakeEndpoint(t, answers, func(s string) string { return s })
	rep, err := evalset.Run(context.Background(), set, evalset.OpenAI{BaseURL: srv.URL + "/v1", APIKey: "k", Model: "m", HTTP: srv.Client()})
	if err != nil {
		t.Fatal(err)
	}
	if rep.Total != 15 || rep.Correct != 14 || rep.Errors != 0 || rep.Confusion["other"]["tech"] != 1 {
		t.Errorf("report = %+v", rep)
	}
	if rep.TagHits != 2 { // "aluguel" is expected only for scan001.txt and the rental contract
		t.Errorf("tag hits = %d, want 2", rep.TagHits)
	}
	var out strings.Builder
	rep.Write(&out)
	if !strings.Contains(out.String(), "accuracy 14/15 (93.3%), tags 2/14, errors 0") || !strings.Contains(out.String(), "MISS") {
		t.Errorf("report text:\n%s", out.String())
	}
}

func TestOpenAIReplyCleanupAndErrors(t *testing.T) {
	set, _ := evalset.Default()
	answers := map[string]string{set.Cases[0].File: set.Cases[0].Category}
	srv := fakeEndpoint(t, answers, func(s string) string { return "<think>hmm</think>\n```json\n" + s + "\n```" })
	o := evalset.OpenAI{BaseURL: srv.URL + "/v1", APIKey: "k", Model: "m", HTTP: srv.Client()}
	req, _ := set.Request(set.Cases[0])
	raw, err := o.Classify(context.Background(), req)
	if err != nil || !json.Valid(raw) || !strings.Contains(string(raw), `"category":"finance"`) {
		t.Errorf("Classify = %s, %v", raw, err)
	}
	if _, err := (evalset.OpenAI{BaseURL: srv.URL + "/v1", APIKey: "wrong", Model: "m", HTTP: srv.Client()}).Classify(context.Background(), req); err == nil {
		t.Error("an HTTP error must be an error")
	}
}
