//go:build live

// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package evalset_test

import (
	"context"
	"net/http"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/syvoray/sfm/server/internal/evalset"
)

// TestEvalClassification scores the default set against a live model. Run it with make eval.
func TestEvalClassification(t *testing.T) {
	base := os.Getenv("SFM_EVAL_BASE_URL")
	if base == "" {
		t.Skip("SFM_EVAL_BASE_URL is not set")
	}
	set, err := evalset.Default()
	if err != nil {
		t.Fatal(err)
	}
	c := evalset.OpenAI{BaseURL: base, APIKey: os.Getenv("SFM_EVAL_API_KEY"), Model: os.Getenv("SFM_EVAL_MODEL"),
		ResponseFormat: os.Getenv("SFM_EVAL_RESPONSE_FORMAT"), HTTP: &http.Client{Timeout: 5 * time.Minute}}
	rep, err := evalset.Run(context.Background(), set, c)
	if err != nil {
		t.Fatal(err)
	}
	var out strings.Builder
	rep.Write(&out)
	t.Log("\n" + out.String())
	if min := os.Getenv("SFM_EVAL_MIN_ACCURACY"); min != "" {
		want, err := strconv.ParseFloat(min, 64)
		if err != nil {
			t.Fatalf("SFM_EVAL_MIN_ACCURACY: %v", err)
		}
		if rep.Accuracy < want {
			t.Errorf("accuracy %.3f is below %.3f", rep.Accuracy, want)
		}
	}
}
