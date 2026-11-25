// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package gen_test

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/getkin/kin-openapi/openapi3"

	"github.com/syvoray/sfm/server/internal/httpapi/gen"
)

// loadContract reads the contract file itself. The copy embedded in the generated code is not
// byte-identical: the generator rewrites operation ids (getHealthz becomes GetHealthz).
func loadContract(t *testing.T) *openapi3.T {
	t.Helper()
	doc, err := openapi3.NewLoader().LoadFromFile("../../../../api/openapi.yaml")
	if err != nil {
		t.Fatalf("load contract: %v", err)
	}
	return doc
}

func TestContractIsValidAndDeclaresSystemRoutes(t *testing.T) {
	spec := loadContract(t)
	if err := spec.Validate(context.Background()); err != nil {
		t.Fatalf("contract is invalid: %v", err)
	}
	if spec.OpenAPI != "3.0.3" {
		t.Errorf("openapi = %q, want 3.0.3", spec.OpenAPI)
	}
	want := map[string]string{
		"/healthz":        "getHealthz",
		"/readyz":         "getReadyz",
		"/v1/server-info": "getServerInfo",
	}
	for path, opID := range want {
		item := spec.Paths.Find(path)
		if item == nil || item.Get == nil {
			t.Errorf("GET %s is missing", path)
			continue
		}
		if item.Get.OperationID != opID {
			t.Errorf("%s operationId = %q, want %q", path, item.Get.OperationID, opID)
		}
	}
	problem := spec.Components.Schemas["Problem"].Value
	for _, f := range []string{"type", "title", "status", "code"} {
		if !slices.Contains(problem.Required, f) {
			t.Errorf("Problem.%s must be required", f)
		}
	}
}

// The generated code must come from the current contract: same set of paths.
func TestGeneratedCodeMatchesContractPaths(t *testing.T) {
	embedded, err := gen.GetSpec()
	if err != nil {
		t.Fatalf("GetSpec: %v", err)
	}
	contract := loadContract(t)
	for path := range contract.Paths.Map() {
		if embedded.Paths.Find(path) == nil {
			t.Errorf("path %s is in the contract but not in the generated code: run make server-generate", path)
		}
	}
	if got, want := len(embedded.Paths.Map()), len(contract.Paths.Map()); got != want {
		t.Errorf("generated code has %d paths, contract has %d: run make server-generate", got, want)
	}
}

func TestContractDeclaresBearerAuthAndProblemDefaults(t *testing.T) {
	spec := loadContract(t)
	scheme := spec.Components.SecuritySchemes["bearerAuth"]
	if scheme == nil || scheme.Value.Type != "http" || scheme.Value.Scheme != "bearer" {
		t.Fatalf("components.securitySchemes.bearerAuth is missing or not http bearer")
	}
	if len(spec.Security) != 1 {
		t.Fatalf("global security = %v, want exactly bearerAuth", spec.Security)
	}
	if _, ok := spec.Security[0]["bearerAuth"]; !ok {
		t.Fatalf("global security = %v, want bearerAuth", spec.Security)
	}
	public := map[string]bool{"getHealthz": true, "getReadyz": true, "getServerInfo": true}
	for path, item := range spec.Paths.Map() {
		for method, op := range item.Operations() {
			if public[op.OperationID] && (op.Security == nil || len(*op.Security) != 0) {
				t.Errorf("%s must declare security: []", op.OperationID)
			}
			if strings.HasPrefix(path, "/v1/") && op.Responses.Default() == nil {
				t.Errorf("%s %s has no default Problem response", method, path)
			}
		}
	}
	for _, name := range []string{"Id", "Limit", "Cursor"} {
		if spec.Components.Parameters[name] == nil {
			t.Errorf("components.parameters.%s is missing", name)
		}
	}
}

// Every tag an operation uses is declared in the top-level tag list.
func TestOperationTagsAreDeclared(t *testing.T) {
	spec := loadContract(t)
	declared := map[string]bool{}
	for _, tag := range spec.Tags {
		declared[tag.Name] = true
	}
	for path, item := range spec.Paths.Map() {
		for method, op := range item.Operations() {
			for _, tag := range op.Tags {
				if !declared[tag] {
					t.Errorf("%s %s uses the tag %q, missing from the top-level tags", method, path, tag)
				}
			}
		}
	}
}
