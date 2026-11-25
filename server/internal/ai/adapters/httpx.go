// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

// Package adapters speaks the wire protocols of AI providers: OpenAI-compatible chat, embeddings and
// transcription, Anthropic, rerank routes, rerank and transcription through chat, and model discovery.
package adapters

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"strings"

	"github.com/syvoray/sfm/server/internal/ai"
)

// maxReply is the largest reply body read, in bytes.
const maxReply = 64 << 20

// maxErrorBody is how much of a non-2xx body is read to build the ProviderError.
const maxErrorBody = 1 << 20

// postJSON sends body as JSON to joinURL(ep.BaseURL, path) with ep.Header and decodes a 2xx reply into
// out; any other status becomes *ai.ProviderError. Replies are read up to 64 MiB.
func postJSON(ctx context.Context, ep ai.Endpoint, path string, body, out any) error {
	b, err := json.Marshal(body)
	if err != nil {
		return fmt.Errorf("adapters: request body: %w", err)
	}
	return send(ctx, ep, http.MethodPost, path, bytes.NewReader(b), "application/json", out)
}

// getJSON sends a GET to joinURL(ep.BaseURL, path) and decodes a 2xx reply into out.
func getJSON(ctx context.Context, ep ai.Endpoint, path string, out any) error {
	return send(ctx, ep, http.MethodGet, path, nil, "", out)
}

// send makes one request and decodes the 2xx reply into out (nil: the body is read and dropped).
func send(ctx context.Context, ep ai.Endpoint, method, path string, body io.Reader, contentType string, out any) error {
	resp, err := do(ctx, ep, method, path, body, contentType, "application/json")
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxReply+1))
	if err != nil {
		return err
	}
	if len(data) > maxReply {
		return ai.NewProviderError(http.StatusBadGateway, nil, []byte("the reply is larger than 64 MiB"))
	}
	if out == nil {
		return nil
	}
	if err := json.Unmarshal(data, out); err != nil {
		return ai.NewProviderError(http.StatusBadGateway, nil, []byte("the reply is not JSON: "+string(data)))
	}
	return nil
}

// do sends a request with the endpoint's headers and returns a 2xx response, whose body the caller
// closes; any other status is read into an *ai.ProviderError.
func do(ctx context.Context, ep ai.Endpoint, method, path string, body io.Reader, contentType, accept string) (*http.Response, error) {
	if ep.Client == nil {
		// Never http.DefaultClient: only a netguard client may reach a provider.
		return nil, errors.New("adapters: the endpoint has no HTTP client")
	}
	req, err := http.NewRequestWithContext(ctx, method, joinURL(ep.BaseURL, path), body)
	if err != nil {
		return nil, fmt.Errorf("adapters: %w", err)
	}
	for k, vs := range ep.Header {
		for _, v := range vs {
			req.Header.Add(k, v)
		}
	}
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	req.Header.Set("Accept", accept)
	resp, err := ep.Client.Do(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		defer func() { _ = resp.Body.Close() }()
		b, _ := io.ReadAll(io.LimitReader(resp.Body, maxErrorBody))
		return nil, ai.NewProviderError(resp.StatusCode, resp.Header, b)
	}
	return resp, nil
}

// Bounds of an event stream: one line, and the whole stream (the bound of a reply).
const (
	maxStreamLine  = 1 << 20
	maxStreamBytes = maxReply
)

// streamEnd is how a stream ended: whether "[DONE]" came, and how many events fn received.
type streamEnd struct {
	done   bool
	events int
}

// postStream sends body and calls fn for every server-sent event (event name, data) until the body ends
// or data is "[DONE]"; comment lines (":...") are skipped; a non-2xx answer becomes *ai.ProviderError.
// The data lines of one event are joined with "\n". A 200 in JSON (a server that ignored stream, or an
// error it sent as a 200), a line over 1 MiB and a stream over 64 MiB are a 502.
func postStream(ctx context.Context, ep ai.Endpoint, path string, body any, fn func(event, data string) error) (streamEnd, error) {
	var end streamEnd
	b, err := json.Marshal(body)
	if err != nil {
		return end, fmt.Errorf("adapters: request body: %w", err)
	}
	resp, err := do(ctx, ep, http.MethodPost, path, bytes.NewReader(b), "application/json", "text/event-stream")
	if err != nil {
		return end, err
	}
	defer func() { _ = resp.Body.Close() }()
	if mt, _, _ := mime.ParseMediaType(resp.Header.Get("Content-Type")); mt == "application/json" {
		reply, _ := io.ReadAll(io.LimitReader(resp.Body, maxErrorBody))
		return end, badReply("the reply is not an event stream: %s", reply)
	}
	limited := &io.LimitedReader{R: resp.Body, N: maxStreamBytes + 1}
	r := bufio.NewReaderSize(limited, 64<<10)
	var (
		event string
		data  []string
		have  bool
	)
	// dispatch delivers the event gathered so far; done is true after "[DONE]".
	dispatch := func() (done bool, err error) {
		if !have {
			event = ""
			return false, nil
		}
		ev, d := event, strings.Join(data, "\n")
		event, data, have = "", nil, false
		if d == "[DONE]" {
			end.done = true
			return true, nil
		}
		end.events++
		return false, fn(ev, d)
	}
	for {
		line, readErr := readLine(r)
		if errors.Is(readErr, errLongLine) {
			return end, badReply("a line of the event stream is longer than %d bytes", maxStreamLine)
		}
		if limited.N <= 0 {
			return end, badReply("the event stream is larger than %d bytes", maxStreamBytes)
		}
		if line != "" {
			line = strings.TrimRight(line, "\r\n")
			switch {
			case line == "":
				done, err := dispatch()
				if err != nil || done {
					return end, err
				}
			case strings.HasPrefix(line, ":"):
			default:
				field, value, _ := strings.Cut(line, ":")
				value = strings.TrimPrefix(value, " ")
				switch field {
				case "data":
					data = append(data, value)
					have = true
				case "event":
					event = value
				}
			}
		}
		if readErr != nil {
			if !errors.Is(readErr, io.EOF) {
				return end, readErr
			}
			_, err := dispatch() // an event the body ended without a blank line after
			return end, err
		}
	}
}

// errLongLine is a line of an event stream past maxStreamLine.
var errLongLine = errors.New("adapters: event stream line too long")

// readLine is bufio.Reader.ReadString('\n') with lines bounded by maxStreamLine.
func readLine(r *bufio.Reader) (string, error) {
	var line []byte
	for {
		chunk, err := r.ReadSlice('\n')
		line = append(line, chunk...)
		if len(line) > maxStreamLine {
			return "", errLongLine
		}
		if !errors.Is(err, bufio.ErrBufferFull) {
			return string(line), err
		}
	}
}

// joinURL appends path, which may carry a query string, to base.
func joinURL(base, path string) string {
	if path == "" {
		return strings.TrimRight(base, "/")
	}
	return strings.TrimRight(base, "/") + "/" + strings.TrimLeft(path, "/")
}

// deepMerge copies src into dst: objects merge key by key, anything else replaces. dst never shares
// a map with src, so later merges into dst leave src alone.
func deepMerge(dst, src map[string]any) {
	for k, v := range src {
		obj, ok := v.(map[string]any)
		if !ok {
			dst[k] = v
			continue
		}
		into, ok := dst[k].(map[string]any)
		if !ok {
			into = map[string]any{}
			dst[k] = into
		}
		deepMerge(into, obj)
	}
}
