// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package httpapi

import (
	"fmt"
	"net/http"
	"time"

	"github.com/syvoray/sfm/server/internal/auth"
)

// defaultHeartbeat is how often an idle stream gets a comment line, under the idle timeout of
// common proxies (often 30 s or more).
const defaultHeartbeat = 25 * time.Second

// eventsHandler serves GET /v1/events (a raw route).
func eventsHandler(d Deps) http.Handler {
	heartbeat := d.Heartbeat
	if heartbeat <= 0 {
		heartbeat = defaultHeartbeat
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx := r.Context()
		p, err := auth.Require(ctx)
		if err != nil {
			WriteError(w, r, err) // 401, or 503 with the database down: before any byte of the stream
			return
		}
		spaces, err := d.Files.AccessibleSpaces(ctx, p.UserID)
		if err != nil {
			WriteError(w, r, err)
			return
		}
		sub := d.Events.Subscribe(p.UserID, spaces)
		defer sub.Close()

		// Flush reaches the connection through the Unwrap of every wrapper in the chain.
		rc := http.NewResponseController(w)
		h := w.Header()
		h.Set("Content-Type", "text/event-stream")
		h.Set("Cache-Control", "no-cache")
		h.Set("X-Accel-Buffering", "no") // nginx must not buffer the stream
		w.WriteHeader(http.StatusOK)
		send := func(format string, args ...any) bool {
			if _, err := fmt.Fprintf(w, format, args...); err != nil {
				return false
			}
			return rc.Flush() == nil
		}
		if !send(": connected\n\n") {
			return
		}
		ticker := time.NewTicker(heartbeat)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case m, ok := <-sub.C():
				if !ok {
					return // the hub dropped a subscriber that fell behind: the client reconnects
				}
				if !send("event: %s\ndata: %s\n\n", m.Type, m.Data) {
					return
				}
			case <-ticker.C:
				// A revoked or expired session ends the stream; a database error does not: the
				// next heartbeat checks again.
				if active, err := d.Auth.SessionActive(ctx, p.SessionID); err == nil && !active {
					return
				}
				if !send(": ping\n\n") {
					return
				}
			}
		}
	})
}
