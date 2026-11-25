// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package httpapi

import (
	"encoding/json"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/google/uuid"

	"github.com/syvoray/sfm/server/internal/files"
	"github.com/syvoray/sfm/server/internal/httpapi/gen"
)

func loadContractFile(t *testing.T) *openapi3.T {
	t.Helper()
	doc, err := openapi3.NewLoader().LoadFromFile("../../../api/openapi.yaml")
	if err != nil {
		t.Fatalf("load contract: %v", err)
	}
	return doc
}

func TestPipelineStatusConversion(t *testing.T) {
	id := uuid.MustParse("018f3b5e-7c1a-7000-8000-000000000002")
	at := time.Date(2026, 11, 22, 10, 0, 0, 0, time.UTC)
	got := pipelineStatus(&files.PipelineView{VersionID: id, Status: "partial", Stages: map[string]files.PipelineStageView{
		"probe":    {State: "done", UpdatedAt: at},
		"describe": {State: "waiting_model", Reason: "model:vision", UpdatedAt: at},
	}})
	want := &gen.PipelineStatus{VersionId: id, Status: gen.PipelinePartial, Stages: map[string]gen.PipelineStage{
		"probe":    {State: gen.StageDone, UpdatedAt: at},
		"describe": {State: gen.StageWaitingModel, Reason: new("model:vision"), UpdatedAt: at},
	}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v\nwant %+v", got, want)
	}
	if pipelineStatus(nil) != nil {
		t.Error("nil must stay nil")
	}

	spec := loadContractFile(t)
	raw, _ := json.Marshal(got)
	var doc any
	_ = json.Unmarshal(raw, &doc)
	if err := spec.Components.Schemas["PipelineStatus"].Value.VisitJSON(doc); err != nil {
		t.Errorf("%s does not match the PipelineStatus schema: %v", raw, err)
	}
	file := spec.Components.Schemas["File"].Value
	if ref := file.Properties["pipeline"].Ref; ref != "#/components/schemas/PipelineStatus" || slices.Contains(file.Required, "pipeline") {
		t.Errorf("File.pipeline: ref %q, required %v", ref, file.Required)
	}
}
