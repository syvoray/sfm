// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package gen_test

import (
	"context"
	"reflect"
	"slices"
	"testing"

	"github.com/syvoray/sfm/server/internal/httpapi/gen"
)

func TestAskContract(t *testing.T) {
	spec := loadContract(t)
	if err := spec.Validate(context.Background()); err != nil {
		t.Fatalf("contract is invalid: %v", err)
	}
	item := spec.Paths.Find("/v1/ask")
	if item == nil || item.Post == nil {
		t.Fatal("POST /v1/ask is missing from the contract")
	}
	op := item.Post
	if op.OperationID != "askFiles" || !slices.Equal(op.Tags, []string{"raw"}) {
		t.Errorf("operationId = %q, tags = %v, want askFiles and [raw]", op.OperationID, op.Tags)
	}
	if op.Security != nil {
		t.Error("the route must inherit the global bearer security, not declare its own")
	}
	if ref := op.RequestBody.Value.Content["application/json"].Schema.Ref; ref != "#/components/schemas/AskRequest" {
		t.Errorf("request body schema = %q", ref)
	}
	if ok := op.Responses.Status(200); ok == nil || ok.Value.Content["text/event-stream"] == nil {
		t.Error("the 200 response must be text/event-stream")
	}
	if def := op.Responses.Default(); def == nil || def.Ref != "#/components/responses/Problem" {
		t.Error("the default response must be the shared Problem response")
	}

	schemas := spec.Components.Schemas
	for _, name := range []string{"AskRequest", "AskSource", "AskSourcesEvent", "AskDeltaEvent", "AskUsage", "AskDoneEvent"} {
		if schemas[name] == nil {
			t.Fatalf("schema %s is missing", name)
		}
	}
	// Schemas of other plans are referenced, never copied.
	refs := []struct{ got, want string }{
		{schemas["AskRequest"].Value.Properties["filters"].Ref, "#/components/schemas/SearchFilters"},
		{schemas["AskSource"].Value.Properties["locator"].Ref, "#/components/schemas/Locator"},
		{schemas["AskSourcesEvent"].Value.Properties["sources"].Value.Items.Ref, "#/components/schemas/AskSource"},
		{schemas["AskDoneEvent"].Value.Properties["usage"].Ref, "#/components/schemas/AskUsage"},
		{schemas["AskDoneEvent"].Value.Properties["degraded"].Value.Items.Ref, "#/components/schemas/Degraded"},
	}
	for _, r := range refs {
		if r.got != r.want {
			t.Errorf("$ref = %q, want %q", r.got, r.want)
		}
	}

	req := schemas["AskRequest"].Value
	question := req.Properties["question"].Value
	if !slices.Equal(req.Required, []string{"question"}) || question.MaxLength == nil || *question.MaxLength != 2000 {
		t.Errorf("AskRequest must require only question, at most 2000 characters long")
	}
	if max := req.Properties["space_ids"].Value.MaxItems; max == nil || *max != 50 {
		t.Errorf("AskRequest.space_ids must allow at most 50 items, like SearchRequest (P06)")
	}
	if got := schemas["AskDoneEvent"].Value.Properties["outcome"].Value.Enum; !slices.Equal(got, []any{"answered", "no_sources"}) {
		t.Errorf("AskDoneEvent.outcome enum = %v", got)
	}
}

// A raw route is served by hand: it must not show up in the generated strict interface.
func TestAskIsNotGenerated(t *testing.T) {
	iface := reflect.TypeOf((*gen.StrictServerInterface)(nil)).Elem()
	if _, ok := iface.MethodByName("AskFiles"); ok {
		t.Error("askFiles must carry the raw tag and stay out of the generated code")
	}
}
