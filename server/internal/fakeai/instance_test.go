// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package fakeai

import (
	"encoding/json"
	"testing"

	"github.com/syvoray/sfm/server/internal/ai"
)

func TestMinimalInstanceValidates(t *testing.T) {
	schemas := map[string]string{
		`{"type":"object","additionalProperties":false,"required":["invoice_number","total","currency","paid"],"properties":{"invoice_number":{"type":"string"},"total":{"type":"number"},"currency":{"type":"string","enum":["BRL","USD","EUR"]},"paid":{"type":"boolean"}}}`:                                                                                                                                `{"currency":"BRL","invoice_number":"","paid":false,"total":0}`,
		`{"type":"object","additionalProperties":false,"required":["title","tags","when","n","nested"],"properties":{"title":{"type":"string","minLength":2},"tags":{"type":"array","minItems":1,"items":{"type":"string"}},"when":{"type":["string","null"]},"n":{"type":"integer","minimum":3},"nested":{"type":"object","additionalProperties":false,"required":["k"],"properties":{"k":{"const":"v"}}}}}`: `{"n":3,"nested":{"k":"v"},"tags":[""],"title":"xx","when":null}`,
		`{"type":"array","items":{"type":"number"}}`:                  `[]`,
		`{"anyOf":[{"type":"integer","enum":[7]},{"type":"string"}]}`: `7`,
	}
	for raw, want := range schemas {
		got, err := minimalInstance(json.RawMessage(raw))
		if err != nil || string(got) != want {
			t.Errorf("minimalInstance(%s) = %s, %v; want %s", raw, got, err, want)
			continue
		}
		s, err := ai.CompileSchema(json.RawMessage(raw))
		if err != nil {
			t.Fatal(err)
		}
		if errs := s.Validate(got); errs != nil {
			t.Errorf("%s does not validate: %v", got, errs)
		}
	}
}
