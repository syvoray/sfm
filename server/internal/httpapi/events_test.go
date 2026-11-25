// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package httpapi_test

import (
	"bufio"
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/syvoray/sfm/server/internal/httpapi"
	"github.com/syvoray/sfm/server/internal/metrics"
)

type stream struct {
	lines chan string
	resp  *http.Response
}

// openStream connects to /v1/events and waits for the ": connected" comment.
func openStream(t *testing.T, srv *httptest.Server, token string) *stream {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	req, _ := http.NewRequestWithContext(ctx, "GET", srv.URL+"/v1/events", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := srv.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != 200 || resp.Header.Get("Content-Type") != "text/event-stream" ||
		resp.Header.Get("Cache-Control") != "no-cache" || resp.Header.Get("X-Accel-Buffering") != "no" {
		t.Fatalf("stream = %d %v", resp.StatusCode, resp.Header)
	}
	s := &stream{lines: make(chan string, 100), resp: resp}
	go func() {
		defer close(s.lines)
		sc := bufio.NewScanner(resp.Body)
		for sc.Scan() {
			s.lines <- sc.Text()
		}
	}()
	if l := s.line(t); l != ": connected" {
		t.Fatalf("first line = %q", l)
	}
	s.line(t) // the blank line after the comment
	return s
}

// line returns the next line, or "<closed>" when the server ended the stream.
func (s *stream) line(t *testing.T) string {
	t.Helper()
	select {
	case l, ok := <-s.lines:
		if !ok {
			return "<closed>"
		}
		return l
	case <-time.After(5 * time.Second):
		t.Fatal("no line within 5 s")
		return ""
	}
}

// event skips heartbeats and returns the next event's name and data.
func (s *stream) event(t *testing.T) (name, data string) {
	t.Helper()
	for {
		l := s.line(t)
		switch {
		case l == "<closed>":
			t.Fatal("stream closed")
		case strings.HasPrefix(l, "event: "):
			name = strings.TrimPrefix(l, "event: ")
		case strings.HasPrefix(l, "data: "):
			data = strings.TrimPrefix(l, "data: ")
		case l == "" && name != "":
			return name, data
		}
	}
}

func TestEventsNeedASession(t *testing.T) {
	e := newTestEnv(t)
	e.setup()
	req := request("GET", "/v1/events", "", nil)
	rec := httptest.NewRecorder()
	e.h.ServeHTTP(rec, req)
	if code := problemCode(t, rec, 401); code != "unauthenticated" {
		t.Errorf("code = %q", code)
	}
	// The contract case of this raw route (Task 14's helper). Only the refusal is checked: kin-openapi
	// has no decoder for text/event-stream, so a 200 stream cannot go through ValidateResponse.
	assertMatchesFileContract(t, req, rec)
}

func TestEventsStreamNodeChanges(t *testing.T) {
	// With the metrics middleware in the chain, as serve runs it: flushing must get through it.
	e := newTestEnv(t, func(d *httpapi.Deps) { d.Heartbeat = time.Hour; d.Metrics = metrics.New() })
	a := e.setup()
	srv := e.server()
	s := openStream(t, srv, a.AccessToken)
	id := e.mkdir(a.AccessToken, e.root(a.AccessToken), "Docs")
	name, data := s.event(t)
	if name != "node.changed" || !strings.Contains(data, `"node_id":"`+id.String()+`"`) || !strings.Contains(data, `"op":"node_created"`) {
		t.Errorf("event %q %s", name, data)
	}
}

func TestEventsOnlyReachMembers(t *testing.T) {
	e := newTestEnv(t, func(d *httpapi.Deps) { d.Heartbeat = 200 * time.Millisecond })
	a := e.setup()
	bob := e.addUser(a.AccessToken, "bob@example.com")
	srv := e.server()
	s := openStream(t, srv, bob.AccessToken)
	e.mkdir(a.AccessToken, e.root(a.AccessToken), "Private")
	for range 3 { // three heartbeats and nothing else
		if l := s.line(t); l != ": ping" {
			t.Fatalf("bob received %q", l)
		}
		if l := s.line(t); l != "" {
			t.Fatalf("after the heartbeat: %q", l)
		}
	}
}

func TestEventsEndWhenTheSessionIsRevoked(t *testing.T) {
	e := newTestEnv(t, func(d *httpapi.Deps) { d.Heartbeat = 100 * time.Millisecond })
	a := e.setup()
	other := e.login("admin@example.com", adminPassword)
	srv := e.server()
	s := openStream(t, srv, other.AccessToken)
	if rec := e.call("DELETE", "/v1/me/sessions/"+other.Session.Id.String(), a.AccessToken, nil); rec.Code != 204 {
		t.Fatal(rec.Code)
	}
	deadline := time.After(3 * time.Second)
	for {
		select {
		case l, ok := <-s.lines:
			if !ok {
				return // the server ended the stream
			}
			if l != ": ping" && l != "" {
				t.Fatalf("unexpected line %q", l)
			}
		case <-deadline:
			t.Fatal("the stream of a revoked session is still open")
		}
	}
}
