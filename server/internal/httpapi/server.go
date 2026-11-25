// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package httpapi

import (
	"context"
	"errors"
	"log/slog"
	"mime"
	"net/http"
	"net/netip"
	"time"

	"github.com/google/uuid"

	"github.com/syvoray/sfm/server/internal/ai"
	"github.com/syvoray/sfm/server/internal/analysis"
	"github.com/syvoray/sfm/server/internal/auth"
	"github.com/syvoray/sfm/server/internal/blob"
	"github.com/syvoray/sfm/server/internal/events"
	"github.com/syvoray/sfm/server/internal/files"
	"github.com/syvoray/sfm/server/internal/httpapi/gen"
	"github.com/syvoray/sfm/server/internal/jobs"
	"github.com/syvoray/sfm/server/internal/metrics"
	"github.com/syvoray/sfm/server/internal/notes"
	"github.com/syvoray/sfm/server/internal/pipeline"
	"github.com/syvoray/sfm/server/internal/search"
	"github.com/syvoray/sfm/server/internal/thumbs"
	"github.com/syvoray/sfm/server/internal/upload"
)

// ReadyChecker reports whether the server's dependencies are usable. *store.Store implements it (Task 6).
type ReadyChecker interface {
	Ready(ctx context.Context) error
}

// Deps are what the API handler needs.
type Deps struct {
	Logger     *slog.Logger
	Ready      ReadyChecker
	InstanceID uuid.UUID
	Metrics    *metrics.Registry // nil: no HTTP metrics

	Auth           *auth.Service  // nil only in the P01 tests: then every request is anonymous
	TrustedProxies []netip.Prefix // SFM_TRUSTED_PROXIES; empty: X-Forwarded-For is ignored

	Files   *files.Service
	Content *auth.ContentSigner // used by the content route (Task 14)
	Blobs   blob.Store          // used by the content route (Task 14)

	// Copied into GET /v1/server-info (nil gives [] and {}).
	Features []string
	Limits   map[string]int64

	Uploads *upload.Service // the tus routes; nil leaves them out

	Clock func() time.Time // the credential rate limiter's clock; nil means time.Now

	Events    *events.Hub
	Heartbeat time.Duration // interval of the SSE comment line; zero means 25s

	Queue  *jobs.Queue   // GET /v1/admin/queue; nil answers 503 queue_unavailable (P02 part B)
	Thumbs *thumbs.Store // GET /v1/files/{id}/thumbnail; nil leaves the route unregistered (P02 part B)

	AI *ai.Service // /v1/ai/status and /v1/admin/ai/*; nil answers 503 ai_unavailable (P04)

	// The routes of the file's AI results and of notes (P05); nil answers 503 pipeline_unavailable.
	Artifacts *pipeline.Artifacts
	Analyses  *analysis.Store
	Notes     *notes.Service
	Ingest    *pipeline.Ingest

	Search *search.Service // nil: the search routes answer 503 search_unavailable (P06)
	Index  IndexService    // nil: the index admin routes answer 503 index_unavailable (P06)
	Ask    Asker           // POST /v1/ask; nil leaves the route out (P07)
}

// NewHandler returns the complete API handler: generated routes on a ServeMux, wrapped,
// outermost first, by the logger middleware (WithLogger with Deps.Logger), RequestID,
// ResolveClientIP, Authenticate (when Deps.Auth is set), AccessLog, the HTTP metrics (when
// Deps.Metrics is set), Recover and the 404/405 problem fallback. The middlewares that replace
// the *http.Request all sit outside the metrics middleware, so the metrics can read the matched
// pattern. The credential routes also pass through the rate limiter, a strict middleware.
func NewHandler(d Deps) http.Handler {
	mux := http.NewServeMux()
	impl := API{
		System:     System{log: d.Logger, ready: d.Ready, instanceID: d.InstanceID, features: d.Features, limits: d.Limits},
		Auth:       Auth{Svc: d.Auth},
		Admin:      Admin{Svc: d.Auth},
		AdminQueue: AdminQueue{Queue: d.Queue},
		Nodes:      Nodes{Svc: d.Files},
		Files:      Files{Svc: d.Files},
		Tags:       Tags{Svc: d.Files},
		AI:         AI{Svc: d.AI},
		Insights:   Insights{Files: d.Files, Artifacts: d.Artifacts, Analyses: d.Analyses, Ingest: d.Ingest},
		Notes:      Notes{Svc: d.Notes, Content: d.Content},
		Taxonomy:   Taxonomy{Analyses: d.Analyses},
		Search:     Search{Service: d.Search},
		IndexAdmin: IndexAdmin{Index: d.Index},
	}
	attempts := newAuthAttempts()
	if d.Metrics != nil {
		d.Metrics.Registerer().MustRegister(attempts)
	}
	limiter := newAuthLimiter(attempts)
	if d.Clock != nil {
		limiter.now = d.Clock
	}
	strict := gen.NewStrictHandlerWithOptions(impl, []gen.StrictMiddlewareFunc{limiter.middleware()}, gen.StrictHTTPServerOptions{
		RequestErrorHandlerFunc: func(w http.ResponseWriter, r *http.Request, err error) {
			var tooLarge *http.MaxBytesError
			if errors.As(err, &tooLarge) {
				WriteProblem(w, r, http.StatusRequestEntityTooLarge, CodeBodyTooLarge, "the request body is larger than the server accepts")
				return
			}
			WriteProblem(w, r, http.StatusBadRequest, CodeBadRequest, err.Error())
		},
		ResponseErrorHandlerFunc: func(w http.ResponseWriter, r *http.Request, err error) {
			// A body read inside a handler (the recording of a voice note) can pass the limit too.
			var tooLarge *http.MaxBytesError
			if errors.As(err, &tooLarge) {
				WriteProblem(w, r, http.StatusRequestEntityTooLarge, CodeBodyTooLarge, "the request body is larger than the server accepts")
				return
			}
			WriteError(w, r, err)
		},
	})
	gen.HandlerWithOptions(strict, gen.StdHTTPServerOptions{
		BaseRouter:  mux,
		Middlewares: []gen.MiddlewareFunc{limitBody},
		ErrorHandlerFunc: func(w http.ResponseWriter, r *http.Request, err error) {
			WriteProblem(w, r, http.StatusBadRequest, CodeBadRequest, err.Error())
		},
	})
	if d.Files != nil && d.Content != nil && d.Blobs != nil {
		// Raw routes: served outside the generated strict server (contract §3.2).
		mux.Handle("GET /v1/files/{id}/content", contentHandler(d))
	}
	if d.Notes != nil && d.Content != nil {
		mux.Handle("GET /v1/notes/{id}/audio", NoteAudio(d.Notes, d.Content))
	}
	if d.Files != nil && d.Content != nil && d.Thumbs != nil {
		mux.Handle("GET /v1/files/{id}/thumbnail", NewThumbnailHandler(d.Files, d.Content, d.Thumbs))
	}
	if d.Uploads != nil {
		d.Uploads.Register(mux, renderError)
	}
	if d.Events != nil {
		mux.Handle("GET /v1/events", eventsHandler(d))
	}
	if d.Ask != nil {
		mux.Handle("POST /v1/ask", &AskHandler{Asker: d.Ask, Filters: search.FiltersFromAPI, Logger: d.Logger})
	}

	h := withProblemFallback(mux)
	h = Recover(d.Logger)(h)
	if d.Metrics != nil {
		h = d.Metrics.HTTPMiddleware()(h)
	}
	h = AccessLog(d.Logger)(h)
	if d.Auth != nil {
		h = Authenticate(d.Auth)(h)
	}
	h = ResolveClientIP(d.TrustedProxies)(h)
	h = RequestID(h)
	return withRequestLogger(d.Logger, h)
}

// withRequestLogger stores log in the request context for WriteError. It replaces the request,
// so it stays outside the metrics middleware.
func withRequestLogger(log *slog.Logger, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		next.ServeHTTP(w, r.WithContext(WithLogger(r.Context(), log)))
	})
}

// withProblemFallback serves matched routes through the mux and turns the mux's built-in
// 404 and 405 text responses into problem+json.
func withProblemFallback(mux *http.ServeMux) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h, pattern := mux.Handler(r)
		if pattern != "" {
			// Not h.ServeHTTP: only mux.ServeHTTP sets path values and r.Pattern on the request.
			mux.ServeHTTP(w, r)
			return
		}
		probe := &statusProbe{header: http.Header{}}
		h.ServeHTTP(probe, r) // the mux's own not-found or method-not-allowed handler
		if probe.status == http.StatusMethodNotAllowed {
			w.Header().Set("Allow", probe.header.Get("Allow"))
			WriteProblem(w, r, http.StatusMethodNotAllowed, CodeMethodNotAllowed, "")
			return
		}
		WriteProblem(w, r, http.StatusNotFound, CodeNotFound, "")
	})
}

// statusProbe is a ResponseWriter that keeps only the status and the headers.
type statusProbe struct {
	header http.Header
	status int
}

func (p *statusProbe) Header() http.Header { return p.header }

func (p *statusProbe) Write(b []byte) (int, error) {
	if p.status == 0 {
		p.status = http.StatusOK
	}
	return len(b), nil
}

func (p *statusProbe) WriteHeader(code int) {
	if p.status == 0 {
		p.status = code
	}
}

// maxJSONBody bounds the body of every generated route (all JSON, all small). The raw routes,
// such as the tus upload, are registered apart and keep their own limits.
const maxJSONBody = 1 << 20

// maxMultipartBody bounds the multipart body of voiceNoteRoute: a recording of
// notes.MaxAudioBytes, the other parts and the boundaries.
const maxMultipartBody = notes.MaxAudioBytes + 1<<20

// voiceNoteRoute is the only route that takes a multipart body (the ServeMux pattern).
const voiceNoteRoute = "POST /v1/files/{id}/notes"

func limitBody(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Body != nil {
			// The route decides, never the client's Content-Type alone: JSON handlers decode their
			// body before any authentication, whatever type the client announced.
			limit := int64(maxJSONBody)
			if mt, _, err := mime.ParseMediaType(r.Header.Get("Content-Type")); err == nil && mt == "multipart/form-data" && r.Pattern == voiceNoteRoute {
				limit = maxMultipartBody // the handler checks the caller before it reads a byte of it
			}
			r.Body = http.MaxBytesReader(w, r.Body, limit)
		}
		next.ServeHTTP(w, r)
	})
}
