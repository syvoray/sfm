// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

// Package events fans server events out to the SSE streams of every process, through
// PostgreSQL LISTEN/NOTIFY.
package events

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"sync"
	"sync/atomic"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/prometheus/client_golang/prometheus"
)

// Event is what a component publishes.
type Event struct {
	Type    string     // SSE event name
	UserID  *uuid.UUID // deliver to this user only
	SpaceID *uuid.UUID // else deliver to the members of this space
	Data    any        // JSON payload; with both ids nil the event goes to every authenticated stream
}

// Message is what a subscriber receives: the SSE event name and its JSON data.
type Message struct {
	Type string
	Data json.RawMessage
}

// Channel is the Postgres notification channel every process listens on.
const Channel = "sfm_events"

// SubscriberBuffer is how many messages a subscriber may fall behind before it is dropped.
const SubscriberBuffer = 256

const (
	queueSize = 1024
	// maxPayload keeps a notification under PostgreSQL's 8000-byte limit.
	maxPayload     = 7900
	reconnectAfter = time.Second
)

// wire is the JSON of a notification, whether it comes from Publish or from the trigger on
// the changes table.
type wire struct {
	Type    string          `json:"type"`
	UserID  *uuid.UUID      `json:"user_id,omitempty"`
	SpaceID *uuid.UUID      `json:"space_id,omitempty"`
	Data    json.RawMessage `json:"data"`
}

// Hub delivers events to the subscriptions of this process.
type Hub struct {
	pool  *pgxpool.Pool
	log   *slog.Logger
	queue chan []byte

	listening     chan struct{}
	listeningOnce sync.Once

	mu     sync.Mutex
	subs   map[*Subscription]struct{}
	closed bool // after Shutdown: streams end and new ones start closed

	dropped     *prometheus.CounterVec
	subscribers prometheus.Gauge
}

// NewHub returns a hub that delivers through LISTEN/NOTIFY, so that what any process
// publishes (serve, or the worker of P02 part B) reaches the streams of every process.
func NewHub(pool *pgxpool.Pool, log *slog.Logger) *Hub {
	return &Hub{
		pool:      pool,
		log:       log,
		queue:     make(chan []byte, queueSize),
		listening: make(chan struct{}),
		subs:      map[*Subscription]struct{}{},
		dropped: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "sfm_events_dropped_total",
			Help: "Events not delivered: the publish queue was full, the event was too large, or a subscriber fell behind.",
		}, []string{"reason"}),
		subscribers: prometheus.NewGauge(prometheus.GaugeOpts{
			Name: "sfm_event_subscribers",
			Help: "Open event streams in this process.",
		}),
	}
}

// Collectors are sfm_events_dropped_total{reason="queue_full|too_large|slow_subscriber"} and
// sfm_event_subscribers (gauge).
func (h *Hub) Collectors() []prometheus.Collector {
	return []prometheus.Collector{h.dropped, h.subscribers}
}

// Run listens and sends published events until ctx ends, reconnecting after a lost connection.
// Every process that publishes or streams events runs it. It returns nil once ctx ends.
func (h *Hub) Run(ctx context.Context) error {
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		h.send(ctx)
	}()
	for {
		err := h.listen(ctx)
		if ctx.Err() != nil {
			break
		}
		h.log.Warn("event listener lost its connection; reconnecting", slog.String("error", err.Error()))
		select {
		case <-ctx.Done():
		case <-time.After(reconnectAfter):
		}
	}
	wg.Wait()
	return nil
}

// WaitListening returns once LISTEN is active (or ctx ends).
func (h *Hub) WaitListening(ctx context.Context) error {
	select {
	case <-h.listening:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// listen holds one connection in LISTEN and delivers its notifications until an error.
func (h *Hub) listen(ctx context.Context) error {
	pooled, err := h.pool.Acquire(ctx)
	if err != nil {
		return err
	}
	// The connection leaves the pool at once and for good: one that ran LISTEN would keep
	// receiving if it went back, and a pool waits for its checked-out connections when it closes,
	// which this one is never going to be before ctx ends.
	conn := pooled.Hijack()
	defer func() {
		closeCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		_ = conn.Close(closeCtx)
	}()
	if _, err := conn.Exec(ctx, "LISTEN "+Channel); err != nil {
		return err
	}
	h.listeningOnce.Do(func() { close(h.listening) })
	for {
		n, err := conn.WaitForNotification(ctx)
		if err != nil {
			return err
		}
		h.deliver(n.Payload)
	}
}

// send drains the publish queue with pg_notify. A failed send is logged and the event is lost.
func (h *Hub) send(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case payload := <-h.queue:
			if _, err := h.pool.Exec(ctx, "SELECT pg_notify($1, $2)", Channel, string(payload)); err != nil {
				if ctx.Err() != nil {
					return
				}
				h.log.Warn("event not sent", slog.String("error", err.Error()))
			}
		}
	}
}

// Publish never blocks: the event is queued (1024 places) and sent with pg_notify; when the
// queue is full or the JSON exceeds 7900 bytes it is dropped and counted.
func (h *Hub) Publish(e Event) {
	data, err := json.Marshal(e.Data)
	if err != nil {
		h.log.Error("event data does not encode as JSON", slog.String("type", e.Type), slog.String("error", err.Error()))
		return
	}
	payload, err := json.Marshal(wire{Type: e.Type, UserID: e.UserID, SpaceID: e.SpaceID, Data: data})
	if err != nil {
		h.log.Error("event does not encode as JSON", slog.String("type", e.Type), slog.String("error", err.Error()))
		return
	}
	if len(payload) > maxPayload {
		h.dropped.WithLabelValues("too_large").Inc()
		h.log.Warn("event dropped: too large", slog.String("type", e.Type), slog.Int("bytes", len(payload)))
		return
	}
	select {
	case h.queue <- payload:
	default:
		h.dropped.WithLabelValues("queue_full").Inc()
	}
}

// deliver hands one notification to every matching subscription, without ever blocking.
func (h *Hub) deliver(payload string) {
	var w wire
	if err := json.Unmarshal([]byte(payload), &w); err != nil {
		h.log.Warn("unreadable event notification", slog.String("error", err.Error()))
		return
	}
	if w.Type == "" {
		h.log.Warn("event notification without a type")
		return
	}
	msg := Message{Type: w.Type, Data: compact(w.Data)}
	h.mu.Lock()
	defer h.mu.Unlock()
	for s := range h.subs {
		if !s.matches(w.UserID, w.SpaceID) {
			continue
		}
		select {
		case s.ch <- msg:
		default:
			s.overflowed.Store(true)
			h.dropped.WithLabelValues("slow_subscriber").Inc()
			h.removeLocked(s)
		}
	}
}

// compact removes the whitespace PostgreSQL's json_build_object puts in, so every message
// reads the same whoever produced it.
func compact(raw json.RawMessage) json.RawMessage {
	if len(raw) == 0 {
		return json.RawMessage("null")
	}
	var b bytes.Buffer
	if err := json.Compact(&b, raw); err != nil {
		return raw
	}
	return b.Bytes()
}

// Shutdown ends every stream of this process and every stream started afterwards: the server is
// stopping, and an open stream would otherwise hold its graceful shutdown until the timeout.
// http.Server.RegisterOnShutdown calls it.
func (h *Hub) Shutdown() {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.closed = true
	for s := range h.subs {
		h.removeLocked(s)
	}
}

// Subscribe registers a stream of userID, a member of spaceIDs. Close it when the stream ends.
func (h *Hub) Subscribe(userID uuid.UUID, spaceIDs []uuid.UUID) *Subscription {
	s := &Subscription{
		hub:    h,
		userID: userID,
		spaces: make(map[uuid.UUID]struct{}, len(spaceIDs)),
		ch:     make(chan Message, SubscriberBuffer),
	}
	for _, id := range spaceIDs {
		s.spaces[id] = struct{}{}
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.closed {
		close(s.ch) // the server is stopping: the stream ends at once
		return s
	}
	h.subs[s] = struct{}{}
	h.subscribers.Inc()
	return s
}

// removeLocked ends a subscription once; h.mu must be held.
func (h *Hub) removeLocked(s *Subscription) {
	if _, ok := h.subs[s]; !ok {
		return
	}
	delete(h.subs, s)
	close(s.ch)
	h.subscribers.Dec()
}

// Subscription is one stream's view of the hub.
type Subscription struct {
	hub        *Hub
	userID     uuid.UUID
	spaces     map[uuid.UUID]struct{}
	ch         chan Message
	overflowed atomic.Bool
}

// C delivers the messages. It is closed by Close, or by the hub when the subscriber fell
// SubscriberBuffer messages behind.
func (s *Subscription) C() <-chan Message { return s.ch }

// Close ends the subscription. Closing twice is harmless.
func (s *Subscription) Close() {
	s.hub.mu.Lock()
	defer s.hub.mu.Unlock()
	s.hub.removeLocked(s)
}

// Overflowed reports whether the hub ended the subscription because it fell behind.
func (s *Subscription) Overflowed() bool { return s.overflowed.Load() }

func (s *Subscription) matches(userID, spaceID *uuid.UUID) bool {
	switch {
	case userID != nil:
		return *userID == s.userID
	case spaceID != nil:
		_, ok := s.spaces[*spaceID]
		return ok
	default:
		return true
	}
}
