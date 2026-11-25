// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package adapters

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"

	"github.com/syvoray/sfm/server/internal/ai"
	"github.com/syvoray/sfm/server/internal/ai/netguard"
)

func TestJoinURL(t *testing.T) {
	for _, tc := range [][3]string{
		{"http://h:8000/v1", "/chat/completions", "http://h:8000/v1/chat/completions"},
		{"http://h:8000/v1/", "chat/completions", "http://h:8000/v1/chat/completions"},
		{"https://api.anthropic.com", "/v1/models?limit=1", "https://api.anthropic.com/v1/models?limit=1"},
		{"http://h", "", "http://h"},
	} {
		if got := joinURL(tc[0], tc[1]); got != tc[2] {
			t.Errorf("joinURL(%q, %q) = %q, want %q", tc[0], tc[1], got, tc[2])
		}
	}
}

// The body may be merged again later (call.Extra after Settings.Chat.ExtraBody): src must stay as it was.
func TestDeepMergeNeverSharesAMapWithTheSource(t *testing.T) {
	settings := map[string]any{"provider": map[string]any{"data_collection": "deny"}, "store": false}
	body := map[string]any{"model": "m"}
	deepMerge(body, settings)
	deepMerge(body, map[string]any{"provider": map[string]any{"order": []any{"x"}}, "store": true})
	want := map[string]any{"model": "m", "store": true, "provider": map[string]any{"data_collection": "deny", "order": []any{"x"}}}
	if !reflect.DeepEqual(body, want) {
		t.Errorf("body = %v", body)
	}
	if !reflect.DeepEqual(settings, map[string]any{"provider": map[string]any{"data_collection": "deny"}, "store": false}) {
		t.Errorf("the source changed: %v", settings)
	}
}

func TestNoClientNoRequest(t *testing.T) {
	err := postJSON(context.Background(), ai.Endpoint{BaseURL: "http://127.0.0.1:1"}, "/x", map[string]any{}, nil)
	if err == nil {
		t.Fatal("an endpoint without a netguard client must not fall back to http.DefaultClient")
	}
}

func sse(t *testing.T, body string) ai.Endpoint {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, body)
	}))
	t.Cleanup(srv.Close)
	return ai.Endpoint{BaseURL: srv.URL, Header: http.Header{}, Client: netguard.Policy{}.NewClient(netguard.ClientOptions{})}
}

func TestPostStreamParsesEvents(t *testing.T) {
	ep := sse(t, ": keep-alive\r\nevent: message_start\r\ndata: {\"a\":\r\ndata: 1}\r\n\r\nevent: ping\ndata: {}\n\ndata: last")
	var got [][2]string
	end, err := postStream(context.Background(), ep, "/s", map[string]any{}, func(event, data string) error {
		got = append(got, [2]string{event, data})
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if end.done || end.events != 3 {
		t.Errorf("end = %+v, want 3 events and no [DONE]", end)
	}
	want := [][2]string{{"message_start", "{\"a\":\n1}"}, {"ping", "{}"}, {"", "last"}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("events = %q, want %q", got, want)
	}
}

func TestPostStreamStopsAtDoneAndOnAnError(t *testing.T) {
	ep := sse(t, "data: 1\n\ndata: [DONE]\n\ndata: 2\n\n")
	n := 0
	if end, err := postStream(context.Background(), ep, "/s", map[string]any{}, func(string, string) error { n++; return nil }); err != nil || n != 1 || !end.done || end.events != 1 {
		t.Errorf("after [DONE]: %d events, %+v, %v", n, end, err)
	}
	stop := errors.New("stop")
	ep = sse(t, "data: 1\n\ndata: 2\n\n")
	n = 0
	if _, err := postStream(context.Background(), ep, "/s", map[string]any{}, func(string, string) error { n++; return stop }); !errors.Is(err, stop) || n != 1 {
		t.Errorf("fn's error: %d events, %v", n, err)
	}
}

func TestGetJSONSendsTheHeadersAndReadsErrors(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.Header.Get("Authorization") != "Bearer k" || r.URL.RawQuery != "limit=1" {
			t.Errorf("request = %s %s?%s auth %q", r.Method, r.URL.Path, r.URL.RawQuery, r.Header.Get("Authorization"))
		}
		if r.URL.Path == "/v1/missing" {
			w.WriteHeader(http.StatusNotFound)
			_, _ = io.WriteString(w, `{"error":{"message":"no such route","type":"not_found"}}`)
			return
		}
		_, _ = io.WriteString(w, `{"data":[{"id":"m"}]}`)
	}))
	defer srv.Close()
	ep := ai.Endpoint{BaseURL: srv.URL + "/v1", Header: http.Header{"Authorization": {"Bearer k"}},
		Client: netguard.Policy{}.NewClient(netguard.ClientOptions{})}
	var out struct {
		Data []struct{ ID string } `json:"data"`
	}
	if err := getJSON(context.Background(), ep, "/models?limit=1", &out); err != nil || len(out.Data) != 1 || out.Data[0].ID != "m" {
		t.Errorf("out = %+v, %v", out, err)
	}
	var pe *ai.ProviderError
	if err := getJSON(context.Background(), ep, "/missing?limit=1", &out); !errors.As(err, &pe) || pe.Status != 404 || pe.Type != "not_found" {
		t.Errorf("err = %v", err)
	}
}
