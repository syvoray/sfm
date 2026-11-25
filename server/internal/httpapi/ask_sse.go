// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package httpapi

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/syvoray/sfm/server/internal/httpapi/gen"
	"github.com/syvoray/sfm/server/internal/pipeline"
	"github.com/syvoray/sfm/server/internal/search"
)

// The data of each event, in the shape of the Ask*Event schemas: empty lists are [], never null;
// title and coverage are left out when empty.
type (
	askSourceJSON struct {
		Number   int              `json:"number"`
		NodeID   uuid.UUID        `json:"node_id"`
		ChunkID  uuid.UUID        `json:"chunk_id"`
		FileName string           `json:"file_name"`
		Title    string           `json:"title,omitempty"`
		Kind     string           `json:"kind"`
		Text     string           `json:"text"`
		Locator  pipeline.Locator `json:"locator"`
	}
	askSourcesJSON struct {
		Sources []askSourceJSON `json:"sources"`
	}
	askDeltaJSON struct {
		Text string `json:"text"`
	}
	askUsageJSON struct {
		InputTokens  int `json:"input_tokens"`
		OutputTokens int `json:"output_tokens"`
	}
	askDegradedJSON struct {
		Code     string   `json:"code"`
		Coverage *float64 `json:"coverage,omitempty"`
	}
	askDoneJSON struct {
		Outcome   string            `json:"outcome"`
		Usage     askUsageJSON      `json:"usage"`
		Degraded  []askDegradedJSON `json:"degraded"`
		Citations []int             `json:"citations"`
	}
)

// askStream is the search.AskSink of one response. It writes server-sent events, renews the write
// deadline before every write, and writes a keep-alive comment after keepAlive of silence. The
// first failed write means the client is gone: that call and every later one return the error.
type askStream struct {
	w            http.ResponseWriter
	rc           *http.ResponseController
	keepAlive    time.Duration
	writeTimeout time.Duration

	mu     sync.Mutex
	begun  bool
	closed bool
	err    error
	pinger *time.Timer
}

// askStreamFor is the stream of one response. Through wrappers that implement Unwrap (the access
// log's, the metrics'), the response controller reaches the connection: it flushes each event and
// sets the write deadline.
func askStreamFor(w http.ResponseWriter, keepAlive, writeTimeout time.Duration) *askStream {
	return &askStream{w: w, rc: http.NewResponseController(w), keepAlive: keepAlive, writeTimeout: writeTimeout}
}

// Sources sends the header (200, text/event-stream, no caching, no proxy buffering) with the
// sources event, and starts the keep-alive.
func (s *askStream) Sources(sources []search.AskSource) error {
	data := askSourcesJSON{Sources: make([]askSourceJSON, 0, len(sources))}
	for _, src := range sources {
		data.Sources = append(data.Sources, askSourceJSON{
			Number: src.Number, NodeID: src.NodeID, ChunkID: src.ChunkID, FileName: src.FileName, Title: src.Title,
			Kind: src.Kind, Text: src.Text, Locator: src.Locator,
		})
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.begun && !s.closed {
		h := s.w.Header()
		h.Set("Content-Type", "text/event-stream")
		h.Set("Cache-Control", "no-cache")
		h.Set("X-Accel-Buffering", "no") // a reverse proxy in front must not hold the events back
		s.w.WriteHeader(http.StatusOK)
		s.begun = true
		s.pinger = time.AfterFunc(s.keepAlive, s.ping)
	}
	return s.event("sources", data)
}

// Delta sends the next piece of the answer.
func (s *askStream) Delta(text string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.event("delta", askDeltaJSON{Text: text})
}

// Done sends the done event.
func (s *askStream) Done(d search.AskDone) error {
	data := askDoneJSON{
		Outcome:   d.Outcome,
		Usage:     askUsageJSON{InputTokens: d.Usage.InputTokens, OutputTokens: d.Usage.OutputTokens},
		Degraded:  make([]askDegradedJSON, 0, len(d.Degraded)),
		Citations: d.Citations,
	}
	for _, g := range d.Degraded {
		data.Degraded = append(data.Degraded, askDegradedJSON{Code: g.Code, Coverage: g.Coverage})
	}
	if data.Citations == nil {
		data.Citations = []int{}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	defer s.finish()
	return s.event("done", data)
}

// fail sends the error event.
func (s *askStream) fail(p gen.Problem) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	defer s.finish()
	return s.event("error", p)
}

// finish ends the stream after its last event: nothing, not even a keep-alive comment, follows
// done or error. s.mu is held.
func (s *askStream) finish() {
	s.closed = true
	if s.pinger != nil {
		s.pinger.Stop()
	}
}

// started reports whether the header and the sources were sent.
func (s *askStream) started() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.begun
}

// close stops the keep-alive; nothing is written after it.
func (s *askStream) close() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.finish()
}

func (s *askStream) ping() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.closed && s.err == nil {
		_ = s.write(": keep-alive\n\n")
	}
}

// event writes one event; s.mu is held. json.Marshal escapes line breaks, so data is one line.
func (s *askStream) event(name string, data any) error {
	b, err := json.Marshal(data)
	if err != nil {
		return err
	}
	return s.write("event: " + name + "\ndata: " + string(b) + "\n\n")
}

// write sends chunk at once; s.mu is held.
func (s *askStream) write(chunk string) error {
	switch {
	case s.err != nil:
		return s.err
	case s.closed:
		return errors.New("ask: the stream is closed")
	}
	_ = s.rc.SetWriteDeadline(time.Now().Add(s.writeTimeout)) // ErrNotSupported only without a connection
	if _, err := io.WriteString(s.w, chunk); err != nil {
		s.err = err
		return err
	}
	if err := s.rc.Flush(); err != nil {
		s.err = err
		return err
	}
	if s.pinger != nil {
		s.pinger.Reset(s.keepAlive)
	}
	return nil
}
