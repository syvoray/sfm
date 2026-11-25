// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package httpapi_test

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	neturl "net/url"
	"os"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/google/uuid"

	"github.com/syvoray/sfm/server/internal/ai"
	"github.com/syvoray/sfm/server/internal/apperr"
	"github.com/syvoray/sfm/server/internal/auth"
	"github.com/syvoray/sfm/server/internal/httpapi"
	"github.com/syvoray/sfm/server/internal/httpapi/gen"
	"github.com/syvoray/sfm/server/internal/metrics"
	"github.com/syvoray/sfm/server/internal/pipeline"
	"github.com/syvoray/sfm/server/internal/search"
)

var askPrincipal = auth.Principal{UserID: uuid.MustParse("018f3b5e-7c1a-7000-8000-0000000000a1"), Role: auth.RoleUser}

// askStubAsker plays *search.Asker: script drives the sink. It records what the handler passed.
type askStubAsker struct {
	script func(ctx context.Context, sink search.AskSink) error

	mu    sync.Mutex
	calls int
	who   auth.Principal
	req   search.AskRequest
}

func (a *askStubAsker) Ask(ctx context.Context, p auth.Principal, req search.AskRequest, sink search.AskSink) error {
	a.mu.Lock()
	a.calls++
	a.who, a.req = p, req
	a.mu.Unlock()
	if a.script == nil {
		return nil
	}
	return a.script(ctx, sink)
}

func (a *askStubAsker) last() (int, auth.Principal, search.AskRequest) {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.calls, a.who, a.req
}

// askServer serves h on a real listener behind RequestID, AccessLog, the HTTP metrics and Recover,
// in NewHandler's order. "Authorization: Bearer test" authenticates the request as askPrincipal.
func askServer(t *testing.T, h *httpapi.AskHandler, tune func(*http.Server)) string {
	t.Helper()
	if h.Logger == nil {
		h.Logger = slog.New(slog.NewTextHandler(io.Discard, nil))
	}
	if h.Filters == nil {
		h.Filters = func(gen.SearchFilters) (search.Filters, error) { return search.Filters{}, nil }
	}
	mux := http.NewServeMux()
	mux.Handle("POST /v1/ask", h)
	inner := httpapi.AccessLog(h.Logger)(metrics.New().HTTPMiddleware()(httpapi.Recover(h.Logger)(mux)))
	authn := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r = r.WithContext(httpapi.WithLogger(r.Context(), h.Logger)) // as NewHandler does: WriteError logs there
		if r.Header.Get("Authorization") == "Bearer test" {
			r = r.WithContext(auth.WithPrincipal(r.Context(), askPrincipal))
		}
		inner.ServeHTTP(w, r)
	})
	srv := httptest.NewUnstartedServer(httpapi.RequestID(authn))
	if tune != nil {
		tune(srv.Config)
	}
	srv.Start()
	t.Cleanup(srv.Close)
	return srv.URL + "/v1/ask"
}

// askResponse is what the tests read of a response. Body is closed when the test ends.
type askResponse struct {
	StatusCode int
	Header     http.Header
	Body       io.Reader
}

// askPost sends body to url, with the test token when token is true.
func askPost(t *testing.T, ctx context.Context, url, body string, token bool) askResponse {
	t.Helper()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	if token {
		req.Header.Set("Authorization", "Bearer test")
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = resp.Body.Close() })
	return askResponse{StatusCode: resp.StatusCode, Header: resp.Header, Body: resp.Body}
}

// askEvent is one server-sent event as read off the wire. A comment is an event named ":".
type askEvent struct{ Name, Data string }

// askNextEvent reads the next event, or returns false at the end of the stream.
func askNextEvent(br *bufio.Reader) (askEvent, bool) {
	var ev askEvent
	for {
		line, err := br.ReadString('\n')
		if err != nil {
			return askEvent{}, false
		}
		line = strings.TrimSuffix(line, "\n")
		switch {
		case line == "" && ev.Name != "":
			return ev, true
		case strings.HasPrefix(line, ": "):
			ev = askEvent{Name: ":", Data: strings.TrimPrefix(line, ": ")}
		case strings.HasPrefix(line, "event: "):
			ev.Name = strings.TrimPrefix(line, "event: ")
		case strings.HasPrefix(line, "data: "):
			ev.Data = strings.TrimPrefix(line, "data: ")
		}
	}
}

func askReadAll(r io.Reader) []askEvent {
	br := bufio.NewReader(r)
	var out []askEvent
	for ev, ok := askNextEvent(br); ok; ev, ok = askNextEvent(br) {
		out = append(out, ev)
	}
	return out
}

func askNames(events []askEvent) string {
	names := make([]string, len(events))
	for i, ev := range events {
		names[i] = ev.Name
	}
	return strings.Join(names, " ")
}

func TestAskHandlerStreamsTheEventsInOrder(t *testing.T) {
	page, coverage := 3, 0.8
	asker := &askStubAsker{script: func(_ context.Context, sink search.AskSink) error {
		err := sink.Sources([]search.AskSource{{
			Number: 1, NodeID: uuid.MustParse("018f3b5e-7c1a-7000-8000-000000000a01"),
			ChunkID: uuid.MustParse("018f3b5e-7c1a-7000-8000-000000000a02"), FileName: "contrato-aluguel.pdf",
			Title: "Contrato de locação", Kind: "content", Text: "Cláusula 5ª. O aluguel será reajustado pelo IGP-M.",
			Locator: pipeline.Locator{Page: &page},
		}})
		for _, piece := range []string{"O reajuste ", "segue o IGP-M [1]."} {
			err = errors.Join(err, sink.Delta(piece))
		}
		return errors.Join(err, sink.Done(search.AskDone{
			Outcome: search.AskOutcomeAnswered, Usage: ai.Usage{InputTokens: 120, OutputTokens: 9},
			Degraded: []search.Degraded{{Code: "dense_incomplete", Coverage: &coverage}}, Citations: []int{1},
		}))
	}}
	resp := askPost(t, context.Background(), askServer(t, &httpapi.AskHandler{Asker: asker}, nil), `{"question":"onde falo do reajuste?"}`, true)

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d", resp.StatusCode)
	}
	for k, v := range map[string]string{"Content-Type": "text/event-stream", "Cache-Control": "no-cache", "X-Accel-Buffering": "no"} {
		if got := resp.Header.Get(k); got != v {
			t.Errorf("%s = %q, want %q", k, got, v)
		}
	}
	body, _ := io.ReadAll(resp.Body)
	want := "event: sources\n" +
		`data: {"sources":[{"number":1,"node_id":"018f3b5e-7c1a-7000-8000-000000000a01",` +
		`"chunk_id":"018f3b5e-7c1a-7000-8000-000000000a02","file_name":"contrato-aluguel.pdf",` +
		`"title":"Contrato de locação","kind":"content","text":"Cláusula 5ª. O aluguel será reajustado pelo IGP-M.",` +
		`"locator":{"page":3}}]}` + "\n\n" +
		"event: delta\n" + `data: {"text":"O reajuste "}` + "\n\n" +
		"event: delta\n" + `data: {"text":"segue o IGP-M [1]."}` + "\n\n" +
		"event: done\n" + `data: {"outcome":"answered","usage":{"input_tokens":120,"output_tokens":9},` +
		`"degraded":[{"code":"dense_incomplete","coverage":0.8}],"citations":[1]}` + "\n\n"
	if string(body) != want {
		t.Errorf("stream:\n%s\nwant:\n%s", body, want)
	}
}

func TestAskHandlerFlushesEveryEvent(t *testing.T) {
	received := make(chan struct{})
	asker := &askStubAsker{script: func(_ context.Context, sink search.AskSink) error {
		if err := sink.Sources(nil); err != nil {
			return err
		}
		select {
		case <-received:
		case <-time.After(5 * time.Second):
			return errors.New("the sources event did not reach the client while the answer was running")
		}
		return sink.Done(search.AskDone{Outcome: search.AskOutcomeNoSources})
	}}
	resp := askPost(t, context.Background(), askServer(t, &httpapi.AskHandler{Asker: asker}, nil), `{"question":"q"}`, true)

	br := bufio.NewReader(resp.Body)
	if ev, ok := askNextEvent(br); !ok || ev.Name != "sources" || ev.Data != `{"sources":[]}` {
		t.Fatalf("first event = %+v (ok=%v), want sources with an empty list", ev, ok)
	}
	close(received)
	if ev, ok := askNextEvent(br); !ok || ev.Name != "done" ||
		ev.Data != `{"outcome":"no_sources","usage":{"input_tokens":0,"output_tokens":0},"degraded":[],"citations":[]}` {
		t.Fatalf("second event = %+v (ok=%v)", ev, ok)
	}
}

func TestAskHandlerPassesTheRequestToTheAsker(t *testing.T) {
	converted := make(chan gen.SearchFilters, 1)
	asker := &askStubAsker{}
	h := &httpapi.AskHandler{Asker: asker, Filters: func(f gen.SearchFilters) (search.Filters, error) {
		converted <- f
		return search.Filters{Tags: []string{"aluguel"}}, nil
	}}
	body := `{"question":"  onde falo do reajuste?  ","space_ids":["018f3b5e-7c1a-7000-8000-00000000005a"],` +
		`"filters":{"tags":["aluguel"]},"language":"pt-BR","unknown_field":1}`
	resp := askPost(t, context.Background(), askServer(t, h, nil), body, true)
	_, _ = io.Copy(io.Discard, resp.Body)

	calls, who, req := asker.last()
	if calls != 1 || who != askPrincipal {
		t.Fatalf("calls = %d, principal = %+v", calls, who)
	}
	want := search.AskRequest{
		Question: "  onde falo do reajuste?  ", // the Asker trims it
		SpaceIDs: []uuid.UUID{uuid.MustParse("018f3b5e-7c1a-7000-8000-00000000005a")},
		Filters:  search.Filters{Tags: []string{"aluguel"}},
		Language: "pt-BR",
	}
	if !reflect.DeepEqual(req, want) {
		t.Errorf("request = %+v\nwant      %+v", req, want)
	}
	select {
	case f := <-converted:
		if f.Tags == nil || !slices.Equal(*f.Tags, []string{"aluguel"}) {
			t.Errorf("the conversion received %+v, want the tags of the body", f)
		}
	default:
		t.Error("the filters were not converted with the search conversion")
	}

	// Without filters in the body there is nothing to convert.
	resp = askPost(t, context.Background(), askServer(t, h, nil), `{"question":"q"}`, true)
	_, _ = io.Copy(io.Discard, resp.Body)
	if _, _, req := asker.last(); len(converted) != 0 || !reflect.DeepEqual(req.Filters, search.Filters{}) {
		t.Errorf("no filters: %d conversions, filters = %+v", len(converted), req.Filters)
	}
}

func TestAskHandlerReturnsProblemsBeforeTheStream(t *testing.T) {
	tooLarge := `{"question":"` + strings.Repeat("a", httpapi.AskMaxBodyBytes) + `"}`
	cases := []struct {
		name       string
		token      bool
		body       string
		filtersErr error
		askErr     error
		status     int
		code       string
		detail     string
	}{
		{"no token", false, `{"question":"q"}`, nil, nil, 401, "unauthenticated", ""},
		{"not JSON", true, `{"question":`, nil, nil, 400, "bad_request", "the request body is not a valid AskRequest"},
		{"space id that is not a UUID", true, `{"question":"q","space_ids":["nope"]}`, nil, nil, 400, "bad_request", "the request body is not a valid AskRequest"},
		{"body over 64 KiB", true, tooLarge, nil, nil, 413, "body_too_large", "the request body is larger than 64 KiB"},
		{"filters the search rejects", true, `{"question":"q","filters":{}}`,
			apperr.New(apperr.Invalid, "filters_invalid", "date.from must come before date.to"), nil, 422, "filters_invalid", "date.from must come before date.to"},
		{"filters that do not convert", true, `{"question":"q","filters":{}}`, errors.New("parse 10.0.0.5"), nil, 400, "bad_request", "the filters are not valid"},
		{"question rejected", true, `{"question":""}`, nil,
			apperr.New(apperr.Invalid, search.AskCodeQuestionRequired, "question must not be empty"), 422, "question_required", "question must not be empty"},
		{"too many questions", true, `{"question":"q"}`, nil,
			apperr.New(apperr.RateLimited, search.AskCodeInProgress, "another question from this account is still being answered"), 429, "ask_in_progress", "another question from this account is still being answered"},
		{"chat not configured", true, `{"question":"q"}`, nil,
			apperr.New(apperr.Unavailable, search.AskCodeNotConfigured, "no chat model is configured"), 503, "chat_not_configured", "no chat model is configured"},
		{"unexpected failure", true, `{"question":"q"}`, nil, errors.New("dial tcp 10.0.0.5:5432: connection refused"), 500, "internal", ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			asker := &askStubAsker{script: func(context.Context, search.AskSink) error { return tc.askErr }}
			h := &httpapi.AskHandler{Asker: asker, Filters: func(gen.SearchFilters) (search.Filters, error) {
				return search.Filters{}, tc.filtersErr
			}}
			resp := askPost(t, context.Background(), askServer(t, h, nil), tc.body, tc.token)
			raw, _ := io.ReadAll(resp.Body)

			if resp.StatusCode != tc.status || resp.Header.Get("Content-Type") != "application/problem+json" {
				t.Fatalf("status = %d, content-type = %q, body = %s", resp.StatusCode, resp.Header.Get("Content-Type"), raw)
			}
			var p map[string]any
			if err := json.Unmarshal(raw, &p); err != nil {
				t.Fatal(err)
			}
			if p["code"] != tc.code || p["status"] != float64(tc.status) || p["request_id"] != resp.Header.Get("X-Request-Id") {
				t.Errorf("problem = %v", p)
			}
			if got, _ := p["detail"].(string); tc.detail != "" && got != tc.detail {
				t.Errorf("detail = %q, want %q", got, tc.detail)
			}
			if _, ok := p["detail"]; tc.status == 500 && ok {
				t.Errorf("a 500 problem has no detail: %v", p)
			}
			if bytes.Contains(raw, []byte("10.0.0.5")) {
				t.Errorf("the problem leaks the cause: %s", raw)
			}
			if calls, _, _ := asker.last(); tc.askErr == nil && calls != 0 {
				t.Error("a request refused by the handler must not reach the Asker")
			}
		})
	}
}

func TestAskHandlerSendsAnErrorEventAfterTheStreamStarted(t *testing.T) {
	cases := []struct {
		name   string
		err    error
		status float64
		code   string
		detail string
	}{
		{"model failure", apperr.Wrap(apperr.Unavailable, search.AskCodeFailed, "the chat model failed while answering",
			errors.New("read tcp 10.0.0.9:8000: connection reset by peer")), 503, "chat_failed", "the chat model failed while answering"},
		{"unexpected failure", errors.New("nil map write at 10.0.0.9"), 500, "internal", ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			asker := &askStubAsker{script: func(_ context.Context, sink search.AskSink) error {
				return errors.Join(sink.Sources(nil), sink.Delta("O reajuste "), tc.err)
			}}
			resp := askPost(t, context.Background(), askServer(t, &httpapi.AskHandler{Asker: asker}, nil), `{"question":"q"}`, true)
			events := askReadAll(resp.Body)

			if resp.StatusCode != http.StatusOK || askNames(events) != "sources delta error" {
				t.Fatalf("status = %d, events = %q", resp.StatusCode, askNames(events))
			}
			var p map[string]any
			if err := json.Unmarshal([]byte(events[2].Data), &p); err != nil {
				t.Fatal(err)
			}
			if p["status"] != tc.status || p["code"] != tc.code || p["request_id"] != resp.Header.Get("X-Request-Id") {
				t.Errorf("error event = %v", p)
			}
			if got, _ := p["detail"].(string); got != tc.detail {
				t.Errorf("detail = %q, want %q", got, tc.detail)
			}
			if strings.Contains(events[2].Data, "10.0.0.9") {
				t.Errorf("the error event leaks the cause: %s", events[2].Data)
			}
		})
	}
}

func TestAskHandlerStopsWhenTheClientDisconnects(t *testing.T) {
	stopped := make(chan error, 1)
	asker := &askStubAsker{script: func(ctx context.Context, sink search.AskSink) error {
		if err := sink.Sources(nil); err != nil {
			return err
		}
		select {
		case <-ctx.Done():
			stopped <- ctx.Err()
		case <-time.After(5 * time.Second):
			stopped <- errors.New("the request context was still alive 5s after the client left")
		}
		return ctx.Err()
	}}
	ctx, cancel := context.WithCancel(context.Background())
	resp := askPost(t, ctx, askServer(t, &httpapi.AskHandler{Asker: asker}, nil), `{"question":"q"}`, true)
	if ev, ok := askNextEvent(bufio.NewReader(resp.Body)); !ok || ev.Name != "sources" {
		t.Fatalf("first event = %+v (ok=%v)", ev, ok)
	}
	cancel() // the user leaves the screen: the client closes the connection

	if err := <-stopped; !errors.Is(err, context.Canceled) {
		t.Errorf("Asker context: %v, want context.Canceled", err)
	}
}

func TestAskHandlerGivesUpOnAClientThatStopsReading(t *testing.T) {
	gaveUp := make(chan error, 1)
	piece := strings.Repeat("y", 64<<10)
	asker := &askStubAsker{script: func(_ context.Context, sink search.AskSink) error {
		err := sink.Sources(nil)
		for err == nil {
			err = sink.Delta(piece)
		}
		gaveUp <- err
		return err
	}}
	u, _ := neturl.Parse(askServer(t, &httpapi.AskHandler{Asker: asker, WriteTimeout: 200 * time.Millisecond}, nil))
	conn, err := net.Dial("tcp", u.Host)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	body := `{"question":"q"}`
	if _, err := fmt.Fprintf(conn, "POST /v1/ask HTTP/1.1\r\nHost: sfm\r\nAuthorization: Bearer test\r\n"+
		"Content-Type: application/json\r\nContent-Length: %d\r\n\r\n%s", len(body), body); err != nil {
		t.Fatal(err)
	}
	// The client never reads: the socket buffers fill up and the next write blocks.

	select {
	case err := <-gaveUp:
		if !errors.Is(err, os.ErrDeadlineExceeded) {
			t.Errorf("sink error = %v, want a write deadline error", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the handler kept writing to a client that stopped reading")
	}
}

func TestAskHandlerSendsKeepAliveWhileTheModelIsSilent(t *testing.T) {
	asker := &askStubAsker{script: func(_ context.Context, sink search.AskSink) error {
		err := sink.Sources(nil)
		time.Sleep(300 * time.Millisecond) // the model is loading
		return errors.Join(err, sink.Delta("ok"), sink.Done(search.AskDone{Outcome: search.AskOutcomeAnswered}))
	}}
	h := &httpapi.AskHandler{Asker: asker, KeepAlive: 50 * time.Millisecond}
	resp := askPost(t, context.Background(), askServer(t, h, nil), `{"question":"q"}`, true)
	events := askReadAll(resp.Body)

	names := askNames(events)
	if !strings.HasPrefix(names, "sources : : :") || !strings.HasSuffix(names, ": delta done") {
		t.Fatalf("events = %q, want sources, at least three keep-alive comments, delta and done", names)
	}
	for _, ev := range events {
		if ev.Name == ":" && ev.Data != "keep-alive" {
			t.Errorf("comment = %q", ev.Data)
		}
	}
}

func TestAskHandlerOutlivesTheServerWriteTimeout(t *testing.T) {
	asker := &askStubAsker{script: func(_ context.Context, sink search.AskSink) error {
		err := sink.Sources(nil)
		for i := range 6 {
			time.Sleep(100 * time.Millisecond)
			err = errors.Join(err, sink.Delta(fmt.Sprintf("%d ", i)))
		}
		return errors.Join(err, sink.Done(search.AskDone{Outcome: search.AskOutcomeAnswered}))
	}}
	url := askServer(t, &httpapi.AskHandler{Asker: asker, WriteTimeout: time.Second},
		func(s *http.Server) { s.WriteTimeout = 250 * time.Millisecond })
	resp := askPost(t, context.Background(), url, `{"question":"q"}`, true)

	if got := askNames(askReadAll(resp.Body)); got != "sources delta delta delta delta delta delta done" {
		t.Errorf("events = %q: the stream was cut by the server's WriteTimeout", got)
	}
}

// The raw route is not in the embedded contract (see "Fatos verificados"): validate against the file.
func TestAskHandlerEventsMatchTheContract(t *testing.T) {
	doc, err := openapi3.NewLoader().LoadFromFile("../../../api/openapi.yaml")
	if err != nil {
		t.Fatal(err)
	}
	page, start, end, coverage := 3, int64(761000), int64(818000), 0.8
	note := uuid.MustParse("018f3b5e-7c1a-7000-8000-00000000000a")
	node, chunk := uuid.MustParse("018f3b5e-7c1a-7000-8000-000000000a01"), uuid.MustParse("018f3b5e-7c1a-7000-8000-000000000a02")
	scripts := []func(context.Context, search.AskSink) error{
		func(_ context.Context, sink search.AskSink) error {
			return errors.Join(sink.Sources([]search.AskSource{
				{Number: 1, NodeID: node, ChunkID: chunk, FileName: "a.pdf", Title: "A", Kind: "content", Text: "x", Locator: pipeline.Locator{Page: &page}},
				{Number: 2, NodeID: node, ChunkID: chunk, FileName: "b.mp4", Kind: "transcript", Text: "y", Locator: pipeline.Locator{StartMS: &start, EndMS: &end}},
				{Number: 3, NodeID: node, ChunkID: chunk, FileName: "c.txt", Kind: "note", Text: "z", Locator: pipeline.Locator{NoteID: &note}},
				{Number: 4, NodeID: node, ChunkID: chunk, FileName: "d.txt", Kind: "card", Text: "w"},
			}), sink.Delta("x [1]"), sink.Done(search.AskDone{
				Outcome: search.AskOutcomeAnswered, Usage: ai.Usage{InputTokens: 10, OutputTokens: 2}, Citations: []int{1},
				Degraded: []search.Degraded{{Code: "dense_incomplete", Coverage: &coverage}, {Code: "rerank_unavailable"}},
			}))
		},
		func(_ context.Context, sink search.AskSink) error {
			return errors.Join(sink.Sources(nil), sink.Done(search.AskDone{Outcome: search.AskOutcomeNoSources}))
		},
		func(_ context.Context, sink search.AskSink) error {
			return errors.Join(sink.Sources(nil), apperr.New(apperr.Unavailable, search.AskCodeEmptyAnswer, "the chat model returned an empty answer"))
		},
	}
	schemaOf := map[string]string{"sources": "AskSourcesEvent", "delta": "AskDeltaEvent", "done": "AskDoneEvent", "error": "Problem"}
	for i, script := range scripts {
		resp := askPost(t, context.Background(), askServer(t, &httpapi.AskHandler{Asker: &askStubAsker{script: script}}, nil), `{"question":"q"}`, true)
		for _, ev := range askReadAll(resp.Body) {
			var v any
			if err := json.Unmarshal([]byte(ev.Data), &v); err != nil {
				t.Fatalf("script %d, %s: %v", i, ev.Name, err)
			}
			if err := doc.Components.Schemas[schemaOf[ev.Name]].Value.VisitJSON(v); err != nil {
				t.Errorf("script %d: %s event does not match %s: %v", i, ev.Name, schemaOf[ev.Name], err)
			}
		}
	}
}

func TestAskHandlerKeepsQuestionAndAnswerOutOfTheLogs(t *testing.T) {
	var logs bytes.Buffer
	asker := &askStubAsker{script: func(_ context.Context, sink search.AskSink) error {
		return errors.Join(sink.Sources(nil), sink.Delta("secret-answer"),
			apperr.Wrap(apperr.Unavailable, search.AskCodeFailed, "the chat model failed while answering", errors.New("upstream 502")))
	}}
	h := &httpapi.AskHandler{Asker: asker, Logger: slog.New(slog.NewJSONHandler(&logs, &slog.HandlerOptions{Level: slog.LevelDebug}))}
	resp := askPost(t, context.Background(), askServer(t, h, nil), `{"question":"secret-question"}`, true)
	_, _ = io.Copy(io.Discard, resp.Body)

	if !strings.Contains(logs.String(), "chat_failed") {
		t.Errorf("the failure was not logged:\n%s", logs.String())
	}
	if strings.Contains(logs.String(), "secret-question") || strings.Contains(logs.String(), "secret-answer") {
		t.Errorf("the logs hold the question or the answer:\n%s", logs.String())
	}
}

// askLogBuffer is a log buffer safe for the handler's writes and the test's reads.
type askLogBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (l *askLogBuffer) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}

func (l *askLogBuffer) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.String()
}

// A client that leaves is not a failure: nothing about it is logged above debug, and no error
// event is written to the dead connection.
func TestAskHandlerDoesNotReportAClientThatLeft(t *testing.T) {
	logs := &askLogBuffer{}
	stopped := make(chan struct{})
	asker := &askStubAsker{script: func(ctx context.Context, sink search.AskSink) error {
		if err := sink.Sources(nil); err != nil {
			return err
		}
		<-ctx.Done()
		close(stopped)
		return fmt.Errorf("ask: %w", ctx.Err())
	}}
	h := &httpapi.AskHandler{Asker: asker, Logger: slog.New(slog.NewJSONHandler(logs, &slog.HandlerOptions{Level: slog.LevelInfo}))}
	ctx, cancel := context.WithCancel(context.Background())
	resp := askPost(t, ctx, askServer(t, h, nil), `{"question":"q"}`, true)
	if ev, ok := askNextEvent(bufio.NewReader(resp.Body)); !ok || ev.Name != "sources" {
		t.Fatalf("first event = %+v (ok=%v)", ev, ok)
	}
	cancel()
	<-stopped
	// The access log writes its line once the handler has returned.
	for deadline := time.Now().Add(5 * time.Second); !strings.Contains(logs.String(), `"msg":"request"`); {
		if time.Now().After(deadline) {
			t.Fatalf("the request never finished:\n%s", logs.String())
		}
		time.Sleep(10 * time.Millisecond)
	}
	if out := logs.String(); strings.Contains(out, "ask failed") || strings.Contains(out, `"level":"WARN"`) || strings.Contains(out, `"level":"ERROR"`) {
		t.Errorf("a client that left was reported as a failure:\n%s", out)
	}
}

// An error of a kind without a status of its own is an internal error event: its code and detail
// stay out of the stream.
func TestAskHandlerHidesAnUnclassifiedErrorAfterTheStreamStarted(t *testing.T) {
	asker := &askStubAsker{script: func(_ context.Context, sink search.AskSink) error {
		return errors.Join(sink.Sources(nil), apperr.New(apperr.Kind("broken"), "secret_code", "detail with 10.0.0.9"))
	}}
	resp := askPost(t, context.Background(), askServer(t, &httpapi.AskHandler{Asker: asker}, nil), `{"question":"q"}`, true)
	events := askReadAll(resp.Body)
	if askNames(events) != "sources error" {
		t.Fatalf("events = %q", askNames(events))
	}
	var p map[string]any
	if err := json.Unmarshal([]byte(events[1].Data), &p); err != nil {
		t.Fatal(err)
	}
	if _, ok := p["detail"]; p["status"] != float64(500) || p["code"] != "internal" || ok {
		t.Errorf("error event = %v, want a 500 internal without detail", p)
	}
}

// askWaitForTheEnd waits until the access log wrote the request's line, once the handler returned.
func askWaitForTheEnd(t *testing.T, logs *askLogBuffer) string {
	t.Helper()
	for deadline := time.Now().Add(5 * time.Second); !strings.Contains(logs.String(), `"msg":"request"`); {
		if time.Now().After(deadline) {
			t.Fatalf("the request never finished:\n%s", logs.String())
		}
		time.Sleep(10 * time.Millisecond)
	}
	return logs.String()
}

// A client that leaves while its question is being searched is not a failure, whatever error the
// search makes of the cancellation (gRPC's Canceled comes back as index_unavailable).
func TestAskHandlerDoesNotReportAClientThatLeftDuringTheSearch(t *testing.T) {
	logs := &askLogBuffer{}
	searching := make(chan struct{})
	asker := &askStubAsker{script: func(ctx context.Context, _ search.AskSink) error {
		close(searching)
		<-ctx.Done()
		return apperr.New(apperr.Unavailable, "index_unavailable", "the search index is unavailable")
	}}
	h := &httpapi.AskHandler{Asker: asker, Logger: slog.New(slog.NewJSONHandler(logs, &slog.HandlerOptions{Level: slog.LevelInfo}))}
	url := askServer(t, h, nil)
	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		<-searching
		cancel()
	}()
	req, _ := http.NewRequestWithContext(ctx, http.MethodPost, url, strings.NewReader(`{"question":"q"}`))
	req.Header.Set("Authorization", "Bearer test")
	if resp, err := http.DefaultClient.Do(req); err == nil {
		_ = resp.Body.Close()
	}
	if out := askWaitForTheEnd(t, logs); strings.Contains(out, `"level":"ERROR"`) || strings.Contains(out, `"level":"WARN"`) {
		t.Errorf("a client that left during the search was reported as a failure:\n%s", out)
	}
}

// The cause of a failed answer reaches the log without what a provider's message can quote: the
// model's reply, or the prompt.
func TestAskHandlerKeepsTheProvidersMessageOutOfTheLog(t *testing.T) {
	logs := &askLogBuffer{}
	asker := &askStubAsker{script: func(_ context.Context, sink search.AskSink) error {
		cause := fmt.Errorf("%w: %w", ai.ErrUnavailable, &ai.ProviderError{Status: 502, Type: "bad_gateway",
			Message: `the reply is not an event stream: {"choices":[{"message":{"content":"SECRET-ANSWER [1]"}}]}`})
		return errors.Join(sink.Sources(nil), apperr.Wrap(apperr.Unavailable, search.AskCodeUnavailable, "the chat model is unavailable", cause))
	}}
	h := &httpapi.AskHandler{Asker: asker, Logger: slog.New(slog.NewJSONHandler(logs, nil))}
	resp := askPost(t, context.Background(), askServer(t, h, nil), `{"question":"q"}`, true)
	_, _ = io.Copy(io.Discard, resp.Body)
	out := askWaitForTheEnd(t, logs)
	if !strings.Contains(out, "chat_unavailable") || !strings.Contains(out, "provider answered 502 (bad_gateway)") {
		t.Errorf("the failure and the provider's status must be logged:\n%s", out)
	}
	if strings.Contains(out, "SECRET-ANSWER") {
		t.Errorf("the provider's message reached the log:\n%s", out)
	}
}

// A panic after the stream started ends it with an internal error event, never with a problem body
// written into the event stream.
func TestAskHandlerEndsAStreamThatPanicsWithAnErrorEvent(t *testing.T) {
	asker := &askStubAsker{script: func(_ context.Context, sink search.AskSink) error {
		if err := sink.Sources(nil); err != nil {
			return err
		}
		panic("the model adapter broke")
	}}
	resp := askPost(t, context.Background(), askServer(t, &httpapi.AskHandler{Asker: asker}, nil), `{"question":"q"}`, true)
	raw, _ := io.ReadAll(resp.Body)
	events := askReadAll(bytes.NewReader(raw))
	if askNames(events) != "sources error" || bytes.Contains(raw, []byte("\n{")) {
		t.Fatalf("stream = %q", raw)
	}
	var p map[string]any
	if err := json.Unmarshal([]byte(events[1].Data), &p); err != nil || p["status"] != float64(500) || p["code"] != "internal" {
		t.Errorf("error event = %v (%v)", p, err)
	}
}

// Nothing follows done: no keep-alive comment between the last event and the end of the handler.
func TestAskHandlerSendsNothingAfterDone(t *testing.T) {
	asker := &askStubAsker{script: func(_ context.Context, sink search.AskSink) error {
		err := errors.Join(sink.Sources(nil), sink.Done(search.AskDone{Outcome: search.AskOutcomeNoSources}))
		time.Sleep(50 * time.Millisecond) // the Asker still runs: the keep-alive would fire meanwhile
		return err
	}}
	h := &httpapi.AskHandler{Asker: asker, KeepAlive: time.Millisecond}
	resp := askPost(t, context.Background(), askServer(t, h, nil), `{"question":"q"}`, true)
	if names := askNames(askReadAll(resp.Body)); !strings.HasSuffix(names, "done") {
		t.Errorf("events = %q, want nothing after done", names)
	}
}
