// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package fakeai

import (
	"bytes"
	"encoding/json"
	"errors"
	"math"
	"slices"
	"strings"
)

// maxSchemaDepth bounds the walk through nested schemas.
const maxSchemaDepth = 32

// minimalInstance is the smallest value that validates against schema, by these rules: const; else
// the first value of enum; else the first branch of anyOf (or oneOf); for a type list with null, null;
// an object with the properties of required, in alphabetical order; an array of minItems items; a
// string of minLength letters x; a number at minimum, or 0; a boolean false.
func minimalInstance(schema json.RawMessage) (json.RawMessage, error) {
	dec := json.NewDecoder(bytes.NewReader(schema))
	dec.UseNumber() // const and enum values come back as written
	var doc any
	if err := dec.Decode(&doc); err != nil {
		return nil, err
	}
	v, err := instanceOf(doc, 0)
	if err != nil {
		return nil, err
	}
	return json.Marshal(v)
}

func instanceOf(node any, depth int) (any, error) {
	if depth > maxSchemaDepth {
		return nil, errors.New("fakeai: the schema nests too deep")
	}
	s, ok := node.(map[string]any)
	if !ok {
		return nil, nil // true, or an empty schema: anything validates, null included
	}
	if _, ref := s["$ref"]; ref {
		return nil, errors.New("fakeai: $ref is not supported")
	}
	if c, ok := s["const"]; ok {
		return c, nil
	}
	if enum, ok := s["enum"].([]any); ok && len(enum) > 0 {
		return enum[0], nil
	}
	for _, k := range []string{"anyOf", "oneOf"} {
		if branches, ok := s[k].([]any); ok && len(branches) > 0 {
			return instanceOf(branches[0], depth+1)
		}
	}
	switch t := typeOf(s); t {
	case "null":
		return nil, nil
	case "object":
		obj := map[string]any{}
		props, _ := s["properties"].(map[string]any)
		var required []string
		if list, ok := s["required"].([]any); ok {
			for _, r := range list {
				if name, ok := r.(string); ok {
					required = append(required, name)
				}
			}
		}
		slices.Sort(required)
		for _, name := range required {
			v, err := instanceOf(props[name], depth+1)
			if err != nil {
				return nil, err
			}
			obj[name] = v
		}
		return obj, nil
	case "array":
		n := count(s["minItems"])
		items := make([]any, 0, n)
		for i := 0; i < n; i++ {
			v, err := instanceOf(s["items"], depth+1)
			if err != nil {
				return nil, err
			}
			items = append(items, v)
		}
		return items, nil
	case "string":
		return strings.Repeat("x", count(s["minLength"])), nil
	case "integer":
		if m, ok := number(s["minimum"]); ok {
			return int64(math.Ceil(m)), nil
		}
		return int64(0), nil
	case "number":
		if m, ok := number(s["minimum"]); ok {
			return m, nil
		}
		return float64(0), nil
	case "boolean":
		return false, nil
	}
	return nil, nil
}

// typeOf: the schema's type; a list with null gives null, another list its first type; no type but
// properties gives object.
func typeOf(s map[string]any) string {
	switch t := s["type"].(type) {
	case string:
		return t
	case []any:
		var first string
		for _, e := range t {
			name, _ := e.(string)
			if name == "null" {
				return "null"
			}
			if first == "" {
				first = name
			}
		}
		return first
	}
	if _, ok := s["properties"]; ok {
		return "object"
	}
	return ""
}

func number(v any) (float64, bool) {
	n, ok := v.(json.Number)
	if !ok {
		return 0, false
	}
	f, err := n.Float64()
	return f, err == nil
}

// count reads minItems or minLength; absent or unreadable is 0, and it is capped so a schema cannot
// make the fake build a huge value.
func count(v any) int {
	f, ok := number(v)
	if !ok || f <= 0 {
		return 0
	}
	return int(math.Min(math.Ceil(f), 10000))
}
