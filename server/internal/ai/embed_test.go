// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package ai_test

import (
	"context"
	"errors"
	"math"
	"reflect"
	"regexp"
	"slices"
	"testing"

	"github.com/google/uuid"

	"github.com/syvoray/sfm/server/internal/ai"
	"github.com/syvoray/sfm/server/internal/ai/adapters"
	"github.com/syvoray/sfm/server/internal/ai/catalog"
	"github.com/syvoray/sfm/server/internal/fakeai"
)

func norm(v []float32) float64 {
	var s float64
	for _, x := range v {
		s += float64(x) * float64(x)
	}
	return math.Sqrt(s)
}

// The fake hashes words into 64 positions; every word of "q: hello world", and of four of the five
// documents, lands past position 16, so the reduction keeps 48, where each text keeps a word.
func TestEmbedFormatsReducesAndNormalises(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	rec := &recorder{Protocols: adapters.New()}
	svc := e.withProtocols(rec)
	c := e.fakeConn("Fake")
	m := e.readyWith(ai.RoleEmbed, c.ID, fakeai.EmbedModel, &catalog.Profile{Embed: &catalog.EmbedProfile{
		QueryFormat: ptr("q: {text}"), DocumentFormat: ptr("d: {text}"), OutputDimension: ptr(48), MaxBatch: ptr(2)}})
	ai.ReloadForTest(t, svc)
	em, ok := svc.EmbedModel(ctx)
	if !ok || em.ID != m.ID || em.Family != fakeai.EmbedModel || em.Dimension != 48 || !regexp.MustCompile(`^fmt-[0-9a-f]{8}$`).MatchString(em.FormatVersion) {
		t.Errorf("EmbedModel = %+v, %v", em, ok)
	}
	vs, err := svc.Embed(ctx, m.ID, ai.EmbedQuery, []string{"hello world"}, false)
	if err != nil || len(vs) != 1 || len(vs[0]) != 48 || math.Abs(norm(vs[0])-1) > 1e-6 {
		t.Fatalf("query vectors = %v, %v", vs, err)
	}
	if got := rec.embeds[0].Inputs; !slices.Equal(got, []string{"q: hello world"}) {
		t.Errorf("query inputs = %q", got)
	}
	docs := []string{"one", "two", "three", "four", "five"}
	before := len(rec.embeds)
	vs, err = svc.Embed(ctx, m.ID, ai.EmbedDocument, docs, true)
	if err != nil || len(vs) != 5 || len(rec.embeds)-before != 3 {
		t.Fatalf("documents: %d vectors, %d calls, %v", len(vs), len(rec.embeds)-before, err)
	}
	if got := rec.embeds[before].Inputs; !slices.Equal(got, []string{"d: one", "d: two"}) {
		t.Errorf("document inputs = %q", got)
	}
	single, _ := svc.Embed(ctx, m.ID, ai.EmbedDocument, []string{"four"}, true)
	if !reflect.DeepEqual(single[0], vs[3]) {
		t.Error("batching must keep the order")
	}
	if got, err := svc.Embed(ctx, m.ID, ai.EmbedDocument, nil, true); err != nil || len(got) != 0 {
		t.Errorf("no texts: %v, %v", got, err)
	}
}

func TestEmbedAcceptsAnUnboundModelOfTheIndex(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	c := e.fakeConn("Fake")
	e.ready(ai.RoleEmbed, c.ID, fakeai.EmbedModel)
	old := e.model(c.ID, "fake-embed-old", ai.RoleEmbed)
	if _, ok := e.svc.EmbedModelByID(ctx, old.ID); !ok {
		t.Error("EmbedModelByID must find any model with the embed role")
	}
	if _, err := e.svc.Embed(ctx, old.ID, ai.EmbedDocument, []string{"x"}, true); !errors.Is(err, ai.ErrUnavailable) {
		t.Errorf("a model without a passed embedding test: %v", err)
	}
	if _, ok := e.svc.EmbedModelByID(ctx, uuid.Must(uuid.NewV7())); ok {
		t.Error("unknown id")
	}
}
