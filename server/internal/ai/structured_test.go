// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package ai_test

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/syvoray/sfm/server/internal/ai"
	"github.com/syvoray/sfm/server/internal/ai/catalog"
)

type scripted struct {
	replies []ai.ChatResult
	errs    []error
	calls   []ai.ChatCall
}

func (s *scripted) Chat(_ context.Context, c ai.ChatCall) (ai.ChatResult, error) {
	i := len(s.calls)
	s.calls = append(s.calls, c)
	if i < len(s.errs) && s.errs[i] != nil {
		return ai.ChatResult{}, s.errs[i]
	}
	if i >= len(s.replies) {
		i = len(s.replies) - 1
	}
	return s.replies[i], nil
}

func (s *scripted) ChatStream(ctx context.Context, c ai.ChatCall, _ func(string)) (ai.ChatResult, error) {
	return s.Chat(ctx, c)
}

const personSchema = `{"type":"object","additionalProperties":false,"required":["name","age"],
"properties":{"name":{"type":"string","minLength":1},"age":{"type":"integer","minimum":0}}}`

func reply(text string) ai.ChatResult {
	return ai.ChatResult{Text: text, FinishReason: ai.FinishStop, Usage: ai.Usage{InputTokens: 10, OutputTokens: 5}}
}

func mustSchema(t *testing.T, raw string) *ai.Schema {
	t.Helper()
	s, err := ai.CompileSchema(json.RawMessage(raw))
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func lastText(c ai.ChatCall) string {
	m := c.Messages[len(c.Messages)-1]
	return m.Parts[len(m.Parts)-1].Text
}

func TestChatJSONRepairsUpToTwiceThenFails(t *testing.T) {
	chat := &scripted{replies: []ai.ChatResult{reply(`{"name":""}`)}}
	call := ai.ChatCall{Model: "m", System: "Extract the person.", Messages: []ai.Message{{Role: "user", Parts: []ai.Part{{Text: "Ana, 30"}}}}}
	_, res, err := ai.StructuredChat(context.Background(), chat, call, mustSchema(t, personSchema), catalog.TierJSONSchema)
	if !errors.Is(err, ai.ErrInvalidOutput) {
		t.Fatalf("err = %v, want ErrInvalidOutput", err)
	}
	if len(chat.calls) != 1+ai.MaxRepairs {
		t.Fatalf("calls = %d, want 3", len(chat.calls))
	}
	second := chat.calls[1]
	prev := second.Messages[len(second.Messages)-2]
	if prev.Role != "assistant" || prev.Parts[0].Text != `{"name":""}` {
		t.Errorf("the invalid reply must go back as the assistant turn: %+v", prev)
	}
	want := "Your previous reply is not valid. Problems:\n- /: missing property 'age'\n- /name: minLength: got 0, want 1\nReply again with only the corrected JSON value."
	if got := lastText(second); got != want {
		t.Errorf("repair request:\n%s\nwant:\n%s", got, want)
	}
	if res.Usage.InputTokens != 30 || res.Usage.OutputTokens != 15 {
		t.Errorf("usage = %+v, want the three attempts summed", res.Usage)
	}
}

func TestChatJSONRepairSucceedsOnTheSecondAttempt(t *testing.T) {
	chat := &scripted{replies: []ai.ChatResult{reply(`{"name":"Ana"}`), reply(`{"name":"Ana","age":30}`)}}
	got, _, err := ai.StructuredChat(context.Background(), chat, ai.ChatCall{Model: "m"}, mustSchema(t, personSchema), catalog.TierJSONSchema)
	if err != nil || string(got) != `{"name":"Ana","age":30}` || len(chat.calls) != 2 {
		t.Errorf("got %s, %v after %d calls", got, err, len(chat.calls))
	}
}

func TestChatJSONAcceptsFencedAndReasoningWrappedJSON(t *testing.T) {
	chat := &scripted{replies: []ai.ChatResult{reply("<think>planning {\"x\":1}</think>Here:\n```json\n{\"name\":\"Ana\",\"age\":30}\n```")}}
	got, _, err := ai.StructuredChat(context.Background(), chat, ai.ChatCall{Model: "m"}, mustSchema(t, personSchema), catalog.TierPrompt)
	if err != nil || string(got) != `{"name":"Ana","age":30}` || len(chat.calls) != 1 {
		t.Errorf("got %s, %v after %d calls", got, err, len(chat.calls))
	}
}

func TestTiersShapeTheRequest(t *testing.T) {
	for _, tier := range []string{catalog.TierJSONSchema, catalog.TierJSONObject, catalog.TierPrompt} {
		chat := &scripted{replies: []ai.ChatResult{reply(`{"name":"Ana","age":30}`)}}
		if _, _, err := ai.StructuredChat(context.Background(), chat, ai.ChatCall{Model: "m", System: "Base."}, mustSchema(t, personSchema), tier); err != nil {
			t.Fatal(err)
		}
		c := chat.calls[0]
		schemaInPrompt := strings.Contains(c.System, `"minLength":1`)
		switch tier {
		case catalog.TierJSONSchema:
			if c.Output != catalog.TierJSONSchema || string(c.Schema) != personSchema || schemaInPrompt {
				t.Errorf("json_schema: output %q, schema %q, in prompt %v", c.Output, c.Schema, schemaInPrompt)
			}
		case catalog.TierJSONObject:
			if c.Output != catalog.TierJSONObject || c.Schema != nil || !schemaInPrompt {
				t.Errorf("json_object: output %q, in prompt %v", c.Output, schemaInPrompt)
			}
		case catalog.TierPrompt:
			if c.Output != "" || c.Schema != nil || !schemaInPrompt {
				t.Errorf("prompt: output %q, in prompt %v", c.Output, schemaInPrompt)
			}
		}
		if !strings.HasPrefix(c.System, "Base.") {
			t.Errorf("%s: the caller's system prompt must come first: %q", tier, c.System)
		}
	}
}

func TestTruncatedReplyIsRepairedWithACutOffNote(t *testing.T) {
	cut := reply(`{"name":"Ana","ag`)
	cut.FinishReason = ai.FinishLength
	chat := &scripted{replies: []ai.ChatResult{cut, reply(`{"name":"Ana","age":30}`)}}
	if _, _, err := ai.StructuredChat(context.Background(), chat, ai.ChatCall{Model: "m"}, mustSchema(t, personSchema), catalog.TierJSONSchema); err != nil {
		t.Fatal(err)
	}
	if got := lastText(chat.calls[1]); !strings.Contains(got, "- the reply was cut off before the JSON ended; answer more briefly\n") ||
		!strings.Contains(got, "- no JSON value was found in the reply\n") {
		t.Errorf("repair request = %q", got)
	}
}

func TestRefusalIsNotRepaired(t *testing.T) {
	no := ai.ChatResult{FinishReason: ai.FinishRefusal, Refusal: "I can't help with that."}
	chat := &scripted{replies: []ai.ChatResult{no}}
	_, _, err := ai.StructuredChat(context.Background(), chat, ai.ChatCall{Model: "m"}, mustSchema(t, personSchema), catalog.TierJSONSchema)
	if !errors.Is(err, ai.ErrInvalidOutput) || !strings.Contains(err.Error(), "refused") || len(chat.calls) != 1 {
		t.Errorf("err = %v after %d calls", err, len(chat.calls))
	}
}

func TestProviderErrorsPassThrough(t *testing.T) {
	chat := &scripted{errs: []error{&ai.ProviderError{Status: 503}}, replies: []ai.ChatResult{reply("{}")}}
	_, _, err := ai.StructuredChat(context.Background(), chat, ai.ChatCall{Model: "m"}, mustSchema(t, personSchema), catalog.TierJSONSchema)
	var pe *ai.ProviderError
	if !errors.As(err, &pe) || pe.Status != 503 || len(chat.calls) != 1 {
		t.Errorf("err = %v after %d calls", err, len(chat.calls))
	}
}

func TestValidateSortsErrors(t *testing.T) {
	s := mustSchema(t, `{"type":"object","additionalProperties":false,"required":["title","tags","confidence"],
	"properties":{"title":{"type":"string","minLength":1},"tags":{"type":"array","items":{"type":"string"},"maxItems":3},
	"confidence":{"type":"number","minimum":0,"maximum":1},"category":{"type":"string","enum":["finance","legal"]}}}`)
	if errs := s.Validate(json.RawMessage(`{"title":"a","tags":["x"],"confidence":0.5}`)); errs != nil {
		t.Errorf("valid doc: %v", errs)
	}
	want := []string{
		"/: additional properties 'extra' not allowed",
		"/category: value must be one of 'finance', 'legal'",
		"/confidence: maximum: got 2, want 1",
		"/tags: maxItems: got 4, want 3",
		"/title: minLength: got 0, want 1",
	}
	for i := 0; i < 20; i++ {
		got := s.Validate(json.RawMessage(`{"title":"","tags":["x","y","z","w"],"confidence":2,"extra":1,"category":"zzz"}`))
		if !slices.Equal(got, want) {
			t.Fatalf("run %d:\ngot  %q\nwant %q", i, got, want)
		}
	}
	if got := s.Validate(json.RawMessage(`{"a":1} trailing`)); len(got) != 1 || !strings.HasPrefix(got[0], "not JSON") {
		t.Errorf("trailing garbage: %v", got)
	}
}

func TestCompileSchemaRejectsAnInvalidSchema(t *testing.T) {
	if _, err := ai.CompileSchema(json.RawMessage(`{"type":"nope"}`)); err == nil {
		t.Error("want an error")
	}
}

func TestStripKeywordsRemovesOnlyListedKeywordsAtAnyDepth(t *testing.T) {
	in := `{"type":"object","additionalProperties":false,"required":["minimum","items"],
	"properties":{"minimum":{"type":"integer","minimum":0,"maximum":9},
	"items":{"type":"array","minItems":2,"maxItems":5,"items":{"type":"string","minLength":1}}}}`
	got, err := ai.StripKeywords(json.RawMessage(in), []string{"minimum", "maximum", "minLength", "minItems", "maxItems"})
	if err != nil {
		t.Fatal(err)
	}
	want := `{"additionalProperties":false,"properties":{"items":{"items":{"type":"string"},"type":"array"},"minimum":{"type":"integer"}},"required":["minimum","items"],"type":"object"}`
	if string(got) != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}

func TestStructuredChatLeavesTheCallersCallAlone(t *testing.T) {
	chat := &scripted{replies: []ai.ChatResult{reply(`{}`), reply(`{}`), reply(`{"name":"Ana","age":30}`)}}
	call := ai.ChatCall{Model: "m", System: "Base.", Messages: make([]ai.Message, 1, 8)}
	call.Messages[0] = ai.Message{Role: "user", Parts: []ai.Part{{Text: "Ana, 30"}}}
	if _, _, err := ai.StructuredChat(context.Background(), chat, call, mustSchema(t, personSchema), catalog.TierJSONSchema); err != nil {
		t.Fatal(err)
	}
	if call.System != "Base." || len(call.Messages) != 1 || call.Output != "" || call.Schema != nil {
		t.Errorf("the call changed: %+v", call)
	}
	if extra := call.Messages[:cap(call.Messages)][1]; extra.Role != "" {
		t.Errorf("a repair was written into the caller's slice: %+v", extra)
	}
	if n := len(chat.calls[2].Messages); n != 5 {
		t.Errorf("third attempt has %d messages, want the question and two repair exchanges", n)
	}
}

func TestStructuredChatSumsTheCostOfEveryAttempt(t *testing.T) {
	first, second := reply(`{}`), reply(`{"name":"Ana","age":30}`)
	c1, c2 := 0.25, 0.5
	first.Cost, second.Cost = &c1, &c2
	chat := &scripted{replies: []ai.ChatResult{first, second}}
	_, res, err := ai.StructuredChat(context.Background(), chat, ai.ChatCall{Model: "m"}, mustSchema(t, personSchema), catalog.TierJSONObject)
	if err != nil || res.Cost == nil || *res.Cost != 0.75 {
		t.Errorf("cost = %v, %v; want 0.75", res.Cost, err)
	}
}

// A schema compiles in memory: a $ref outside the document reads no file and no URL.
func TestCompileSchemaReachesNothingOutside(t *testing.T) {
	local := filepath.Join(t.TempDir(), "string.json")
	if err := os.WriteFile(local, []byte(`{"type":"string"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, ref := range []string{"file://" + filepath.ToSlash(local), "https://example.com/schema.json"} {
		if _, err := ai.CompileSchema(json.RawMessage(`{"$ref":"` + ref + `"}`)); err == nil {
			t.Errorf("%s: want an error", ref)
		}
	}
	if _, err := ai.CompileSchema(json.RawMessage(`{"$schema":"https://json-schema.org/draft/2020-12/schema","type":"object"}`)); err != nil {
		t.Errorf("a schema naming the 2020-12 metaschema: %v", err)
	}
}

// A reply with no text (all of it went to thinking) is echoed as a placeholder in the repair turn:
// some providers (Anthropic) refuse an empty assistant turn.
func TestRepairEchoesAPlaceholderForAnEmptyReply(t *testing.T) {
	chat := &scripted{replies: []ai.ChatResult{reply(""), reply(`{"name":"Ana","age":3}`)}}
	call := ai.ChatCall{Model: "m", Messages: []ai.Message{{Role: "user", Parts: []ai.Part{{Text: "who?"}}}}}
	if _, _, err := ai.StructuredChat(context.Background(), chat, call, mustSchema(t, personSchema), "json_schema"); err != nil {
		t.Fatal(err)
	}
	echo := chat.calls[1].Messages[1]
	if echo.Role != "assistant" || len(echo.Parts) != 1 || strings.TrimSpace(echo.Parts[0].Text) == "" {
		t.Errorf("repair turn echoes %+v", echo)
	}
}
