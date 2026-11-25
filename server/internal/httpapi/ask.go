// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"runtime/debug"
	"time"

	"github.com/google/uuid"

	"github.com/syvoray/sfm/server/internal/ai"
	"github.com/syvoray/sfm/server/internal/apperr"
	"github.com/syvoray/sfm/server/internal/auth"
	"github.com/syvoray/sfm/server/internal/httpapi/gen"
	"github.com/syvoray/sfm/server/internal/search"
)

const (
	AskMaxBodyBytes        = 64 << 10
	AskDefaultKeepAlive    = 15 * time.Second
	AskDefaultWriteTimeout = 30 * time.Second
)

// Asker is the part of *search.Asker the handler uses.
type Asker interface {
	Ask(ctx context.Context, p auth.Principal, req search.AskRequest, sink search.AskSink) error
}

// AskHandler serves POST /v1/ask, a raw route that answers with server-sent events.
type AskHandler struct {
	Asker   Asker
	Filters func(gen.SearchFilters) (search.Filters, error) // search.FiltersFromAPI, the conversion POST /v1/search uses
	Logger  *slog.Logger

	KeepAlive    time.Duration // comment line after this much silence; 0 means AskDefaultKeepAlive
	WriteTimeout time.Duration // deadline renewed before every write; 0 means AskDefaultWriteTimeout
}

// askBody is the JSON body of the request (schema AskRequest). The raw route has no generated type.
type askBody struct {
	Question string             `json:"question"`
	SpaceIDs []uuid.UUID        `json:"space_ids"`
	Filters  *gen.SearchFilters `json:"filters"`
	Language string             `json:"language"`
}

// ServeHTTP answers one question. Failures before the first event are problem responses; after
// it, an error event ends the stream. The body is read whole before the search starts, so that
// net/http watches the connection meanwhile: a client that leaves cancels the request at once.
// The question and the answer never reach a log.
func (h *AskHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	p, err := auth.Require(ctx)
	if err != nil {
		WriteError(w, r, err)
		return
	}
	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, AskMaxBodyBytes))
	if err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			WriteProblem(w, r, http.StatusRequestEntityTooLarge, CodeBodyTooLarge, "the request body is larger than 64 KiB")
			return
		}
		WriteProblem(w, r, http.StatusBadRequest, CodeBadRequest, "the request body could not be read")
		return
	}
	var body askBody
	if err := json.Unmarshal(raw, &body); err != nil {
		WriteProblem(w, r, http.StatusBadRequest, CodeBadRequest, "the request body is not a valid AskRequest")
		return
	}
	var filters search.Filters
	if body.Filters != nil {
		if filters, err = h.Filters(*body.Filters); err != nil {
			var ae *apperr.Error
			if errors.As(err, &ae) {
				WriteError(w, r, err)
				return
			}
			WriteProblem(w, r, http.StatusBadRequest, CodeBadRequest, "the filters are not valid")
			return
		}
	}

	stream := askStreamFor(w, h.keepAlive(), h.writeTimeout())
	defer stream.close()
	defer func() {
		// Once the stream started, Recover's problem body would land inside it: the stream ends with
		// an internal error event instead. Before it, and for an abort, the panic goes on.
		v := recover()
		if v == nil {
			return
		}
		if abort, ok := v.(error); ok && errors.Is(abort, http.ErrAbortHandler) || !stream.started() {
			panic(v)
		}
		h.logger().ErrorContext(ctx, "ask panicked", "request_id", RequestIDFrom(ctx), "panic", fmt.Sprint(v), "stack", string(debug.Stack()))
		_ = stream.fail(NewProblem(ctx, http.StatusInternalServerError, CodeInternal, ""))
	}()
	err = h.Asker.Ask(ctx, p, search.AskRequest{Question: body.Question, SpaceIDs: body.SpaceIDs, Filters: filters, Language: body.Language}, stream)
	switch {
	case err == nil:
		return
	case ctx.Err() != nil || errors.Is(err, context.Canceled): // the client left: nothing can be sent, whatever err says
		h.logger().DebugContext(ctx, "ask: client gone", "request_id", RequestIDFrom(ctx))
		return
	case !stream.started():
		WriteError(w, r, err)
		return
	}
	status, code, detail := askProblem(err)
	if status >= http.StatusInternalServerError {
		h.logger().WarnContext(ctx, "ask failed", "request_id", RequestIDFrom(ctx), "code", code, "cause", askLogCause(err))
	}
	_ = stream.fail(NewProblem(ctx, status, code, detail)) // an error here means the client left
}

func (h *AskHandler) keepAlive() time.Duration {
	if h.KeepAlive > 0 {
		return h.KeepAlive
	}
	return AskDefaultKeepAlive
}

func (h *AskHandler) writeTimeout() time.Duration {
	if h.WriteTimeout > 0 {
		return h.WriteTimeout
	}
	return AskDefaultWriteTimeout
}

func (h *AskHandler) logger() *slog.Logger {
	if h.Logger != nil {
		return h.Logger
	}
	return slog.Default()
}

// askLogCause is what the log keeps of a failure's cause. A provider's message can quote the
// model's reply or the prompt, so a cause that holds an *ai.ProviderError is logged by the
// provider's status and type only; any other cause whole.
func askLogCause(err error) string {
	var pe *ai.ProviderError
	switch {
	case !errors.As(err, &pe):
		return err.Error()
	case pe.Type != "":
		return fmt.Sprintf("provider answered %d (%s)", pe.Status, pe.Type)
	}
	return fmt.Sprintf("provider answered %d", pe.Status)
}

// askProblem maps an error to the status, code and detail of the error event, as WriteError
// does for a problem response. Anything that is not an *apperr.Error is a 500 "internal" without detail.
func askProblem(err error) (status int, code, detail string) {
	var ae *apperr.Error
	if !errors.As(err, &ae) || StatusOf(ae.Kind) == http.StatusInternalServerError {
		return http.StatusInternalServerError, CodeInternal, ""
	}
	code = ae.Code
	if code == "" {
		code = string(ae.Kind)
	}
	return StatusOf(ae.Kind), code, ae.Detail
}
