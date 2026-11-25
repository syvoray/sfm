// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package ai

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/santhosh-tekuri/jsonschema/v6"

	"github.com/syvoray/sfm/server/internal/ai/catalog"
)

// Schema is a compiled JSON Schema and the document it came from.
type Schema struct {
	raw      json.RawMessage
	compiled *jsonschema.Schema
}

// schemaURL names the schema in memory, so no local path ever shows in a message.
const schemaURL = "mem://sfm/schema.json"

// CompileSchema compiles a JSON Schema held in memory (resource URL mem://sfm/schema.json). A $ref to
// anything outside the document fails: the compiler has no loader, so it reads no file and no URL.
func CompileSchema(raw json.RawMessage) (*Schema, error) {
	doc, err := jsonschema.UnmarshalJSON(bytes.NewReader(raw))
	if err != nil {
		return nil, fmt.Errorf("ai: the schema is not JSON: %w", err)
	}
	c := jsonschema.NewCompiler()
	c.UseLoader(jsonschema.SchemeURLLoader{})
	if err := c.AddResource(schemaURL, doc); err != nil {
		return nil, fmt.Errorf("ai: schema: %w", err)
	}
	compiled, err := c.Compile(schemaURL)
	if err != nil {
		return nil, fmt.Errorf("ai: schema: %w", err)
	}
	return &Schema{raw: slices.Clone(raw), compiled: compiled}, nil
}

// Raw returns a copy of the schema document as it was given.
func (s *Schema) Raw() json.RawMessage { return slices.Clone(s.raw) }

// Validate returns the violations of doc as "<location>: <message>" ("/" for the root), sorted, or
// nil when doc is valid. A doc that is not JSON gives one violation that starts with "not JSON".
func (s *Schema) Validate(doc json.RawMessage) []string {
	v, err := jsonschema.UnmarshalJSON(bytes.NewReader(doc))
	if err != nil {
		return []string{"not JSON: " + err.Error()}
	}
	err = s.compiled.Validate(v)
	if err == nil {
		return nil
	}
	var ve *jsonschema.ValidationError
	if !errors.As(err, &ve) {
		return []string{err.Error()}
	}
	var out []string
	var walk func(u jsonschema.OutputUnit)
	walk = func(u jsonschema.OutputUnit) {
		if u.Error != nil {
			loc := u.InstanceLocation
			if loc == "" {
				loc = "/"
			}
			out = append(out, loc+": "+u.Error.String())
		}
		for _, child := range u.Errors {
			walk(child)
		}
	}
	walk(*ve.BasicOutput())
	if len(out) == 0 {
		return []string{"/: " + err.Error()}
	}
	// The library reports in no fixed order: sort, so the same reply always gets the same text.
	slices.Sort(out)
	return slices.Compact(out)
}

// Keys whose values are not schemas: property names (each maps to a schema) and data.
var (
	schemaNameKeys = map[string]bool{"properties": true, "patternProperties": true, "$defs": true, "definitions": true, "dependentSchemas": true}
	schemaDataKeys = map[string]bool{"enum": true, "const": true, "required": true, "default": true, "examples": true}
)

// StripKeywords removes keywords at any depth without touching property names (keys under
// properties, patternProperties, $defs, definitions, dependentSchemas) nor the values of enum, const,
// required, default and examples.
func StripKeywords(raw json.RawMessage, keywords []string) (json.RawMessage, error) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber() // numbers come back as written
	var doc any
	if err := dec.Decode(&doc); err != nil {
		return nil, fmt.Errorf("ai: the schema is not JSON: %w", err)
	}
	drop := map[string]bool{}
	for _, k := range keywords {
		drop[k] = true
	}
	return json.Marshal(stripSchema(doc, drop))
}

func stripSchema(v any, drop map[string]bool) any {
	switch t := v.(type) {
	case map[string]any:
		out := make(map[string]any, len(t))
		for k, val := range t {
			switch {
			case drop[k]:
			case schemaDataKeys[k]:
				out[k] = val
			case schemaNameKeys[k]:
				named, ok := val.(map[string]any)
				if !ok {
					out[k] = val
					continue
				}
				m := make(map[string]any, len(named))
				for name, sub := range named {
					m[name] = stripSchema(sub, drop)
				}
				out[k] = m
			default:
				out[k] = stripSchema(val, drop)
			}
		}
		return out
	case []any:
		out := make([]any, len(t))
		for i, e := range t {
			out[i] = stripSchema(e, drop)
		}
		return out
	}
	return v
}

// MaxRepairs is how many corrections StructuredChat asks for after the first reply (spec §9.8).
const MaxRepairs = 2

// The fixed texts of spec §9.8, in English for every model.
const (
	schemaInstruction = "\n\nReply with only one JSON value that validates against this JSON Schema, with no other text:\n"
	jsonOnly          = "\n\nReply with only the JSON value."
	repairIntro       = "Your previous reply is not valid. Problems:\n"
	repairOutro       = "Reply again with only the corrected JSON value."
	problemCutOff     = "the reply was cut off before the JSON ended; answer more briefly"
	problemNoJSON     = "no JSON value was found in the reply"
	maxEchoedReply    = 4000 // bytes of the invalid reply sent back in a repair request
)

// StructuredChat asks chat for JSON at tier (spec §9.8), extracts the JSON from every reply, validates
// it and asks for a correction at most MaxRepairs times. It returns the JSON and the last result with
// the usage of every attempt summed. Nothing valid after the repairs: ErrInvalidOutput wrapped with
// the last violations. A refusal returns ErrInvalidOutput at once. Provider and transport errors are
// returned unchanged.
func StructuredChat(ctx context.Context, chat ChatProtocol, call ChatCall, schema *Schema, tier string) (json.RawMessage, ChatResult, error) {
	c := call
	c.Messages = slices.Clone(call.Messages) // repairs grow a copy; the caller's call stays as it was
	switch tier {
	case catalog.TierJSONSchema:
		c.System, c.Output, c.Schema = call.System+jsonOnly, catalog.TierJSONSchema, schema.Raw()
	case catalog.TierJSONObject:
		c.System, c.Output, c.Schema = call.System+schemaInstruction+string(schema.raw), catalog.TierJSONObject, nil
	default: // catalog.TierPrompt
		c.System, c.Output, c.Schema = call.System+schemaInstruction+string(schema.raw), "", nil
	}
	var (
		usage    Usage
		cost     float64
		haveCost bool
		last     ChatResult
		problems []string
	)
	for attempt := 0; attempt <= MaxRepairs; attempt++ {
		res, err := chat.Chat(ctx, c)
		if err != nil {
			return nil, last, err
		}
		usage = addUsage(usage, res.Usage)
		res.Usage = usage
		if res.Cost != nil {
			cost += *res.Cost
			haveCost = true
		}
		if haveCost {
			total := cost
			res.Cost = &total
		}
		last = res
		if res.FinishReason == FinishRefusal || res.Refusal != "" {
			return nil, res, fmt.Errorf("%w: the model refused: %s", ErrInvalidOutput, cutUTF8(res.Refusal, maxProviderMessage))
		}
		problems = problems[:0]
		if res.FinishReason == FinishLength {
			problems = append(problems, problemCutOff)
		}
		doc, ok := ExtractJSON(res.Text)
		switch {
		case !ok:
			problems = append(problems, problemNoJSON)
		default:
			violations := schema.Validate(doc)
			if violations == nil {
				return doc, res, nil
			}
			problems = append(problems, violations...)
		}
		if attempt < MaxRepairs {
			echo := cutUTF8(res.Text, maxEchoedReply)
			if strings.TrimSpace(echo) == "" {
				echo = emptyReplyEcho // a turn with no text is refused by some providers (Anthropic)
			}
			c.Messages = append(c.Messages,
				Message{Role: "assistant", Parts: []Part{{Text: echo}}},
				Message{Role: "user", Parts: []Part{{Text: repairRequest(problems)}}})
		}
	}
	return nil, last, fmt.Errorf("%w: %s", ErrInvalidOutput, strings.Join(problems, "; "))
}

// emptyReplyEcho stands for a reply with no text in the repair turn.
const emptyReplyEcho = "(no reply)"

// repairRequest is the user turn that asks for a corrected reply.
func repairRequest(problems []string) string {
	var b strings.Builder
	b.WriteString(repairIntro)
	for _, p := range problems {
		b.WriteString("- ")
		b.WriteString(p)
		b.WriteString("\n")
	}
	b.WriteString(repairOutro)
	return b.String()
}
