// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package ai

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/syvoray/sfm/server/internal/ai/catalog"
	"github.com/syvoray/sfm/server/internal/ai/netguard"
	"github.com/syvoray/sfm/server/internal/events"
	"github.com/syvoray/sfm/server/internal/secrets"
	"github.com/syvoray/sfm/server/internal/store"
	"github.com/syvoray/sfm/server/internal/store/db"
)

// Config is the AI part of the server configuration.
type Config struct {
	External       string        // SFM_AI_EXTERNAL: allow | deny
	LocalHosts     string        // SFM_AI_LOCAL_HOSTS
	HealthInterval time.Duration // SFM_AI_HEALTH_INTERVAL
}

// Publisher is the part of *events.Hub the service uses.
type Publisher interface{ Publish(e events.Event) }

// JobQueue is the part of *jobs.Queue the service uses.
type JobQueue interface {
	Release(ctx context.Context, reason string) (released int, err error)
	Every(name string, interval time.Duration, fn func(ctx context.Context) error)
}

// Deps are what the service is built from.
type Deps struct {
	Store     *store.Store
	Keyring   *secrets.Keyring
	Protocols Protocols                                                            // adapters.New() in production
	Catalog   *catalog.Catalog                                                     // nil: catalog.Default()
	Events    Publisher                                                            // nil: no events
	Logger    *slog.Logger                                                         // nil: discard
	Resolver  netguard.Resolver                                                    // nil: net.DefaultResolver
	Dial      func(ctx context.Context, network, address string) (net.Conn, error) // tests only
	Now       func() time.Time                                                     // nil: time.Now
}

// credentialsPurpose is the keyring purpose of API keys and extra headers (contract §4.2).
const credentialsPurpose = "ai-credentials"

// Timings of the service.
const (
	loadTimeout          = 30 * time.Second
	defaultReloadEvery   = 2 * time.Second
	defaultHealthEvery   = 15 * time.Second
	defaultRetryBase     = 500 * time.Millisecond
	discoverTimeout      = 15 * time.Second
	coldIdle             = 5 * time.Minute // a model idle this long is cold again (spec §9.6)
	defaultMaxConcurrent = 4
)

// Service is the AI layer: the configured connections, models and role bindings, their status, and
// the calls the rest of the server makes.
type Service struct {
	cfg       Config
	store     *store.Store
	keyring   *secrets.Keyring
	protocols Protocols
	catalog   *catalog.Catalog
	events    Publisher
	log       *slog.Logger
	now       func() time.Time
	policy    netguard.Policy

	snap      atomic.Pointer[snapshot]
	announced *snapshot // the state this process last published and released for; under reloadMu

	reloadMu    sync.Mutex // one reload at a time
	writeMu     sync.Mutex // one administrative write at a time in this process
	reloadEvery time.Duration
	retryBase   time.Duration

	mu          sync.Mutex
	queue       JobQueue
	subscribers []func(RoleStatus)
	clients     map[clientKey]clientEntry
	gates       map[uuid.UUID]*gate // per connection: max_concurrency and requests_per_minute
	roleGates   map[Role]*gate      // per role: the binding's concurrency

	warmth  *warmth
	meter   meter
	metrics *aiMetrics

	pending  PendingWork             // the pipeline's count of waiting work (SetPendingWork); under mu
	healthMu sync.Mutex              // one round of the health checker at a time (TryLock)
	nextList map[uuid.UUID]time.Time // when the health checker lists each connection's models next (list_seconds); under mu
}

// New checks cfg, loads the configuration from the database (at most 30 s) and returns a service
// ready to answer Status and calls. It does not start goroutines.
func New(cfg Config, d Deps) (*Service, error) {
	switch cfg.External {
	case "":
		cfg.External = "allow"
	case "allow", "deny":
	default:
		return nil, fmt.Errorf("ai: SFM_AI_EXTERNAL must be allow or deny, not %q", cfg.External)
	}
	lh, err := netguard.ParseLocalHosts(cfg.LocalHosts)
	if err != nil {
		return nil, fmt.Errorf("ai: SFM_AI_LOCAL_HOSTS: %w", err)
	}
	if cfg.HealthInterval <= 0 {
		cfg.HealthInterval = defaultHealthEvery
	}
	if d.Store == nil || d.Keyring == nil || d.Protocols == nil {
		return nil, errors.New("ai: the service needs a store, a keyring and the protocols")
	}
	s := &Service{
		cfg: cfg, store: d.Store, keyring: d.Keyring, protocols: d.Protocols, catalog: d.Catalog,
		events: d.Events, log: d.Logger, now: d.Now,
		policy:      netguard.Policy{DenyExternal: cfg.External == "deny", LocalHosts: lh, Resolver: d.Resolver, Dial: d.Dial},
		reloadEvery: defaultReloadEvery, retryBase: defaultRetryBase,
		clients: map[clientKey]clientEntry{}, gates: map[uuid.UUID]*gate{}, roleGates: map[Role]*gate{},
		nextList: map[uuid.UUID]time.Time{},
	}
	if s.catalog == nil {
		s.catalog = catalog.Default()
	}
	if s.log == nil {
		s.log = slog.New(slog.DiscardHandler)
	}
	if s.now == nil {
		s.now = time.Now
	}
	s.warmth = newWarmth(coldIdle, s.now)
	s.meter = meter{q: s.store.Queries(), now: s.now}
	s.metrics = newMetrics(s)
	ctx, cancel := context.WithTimeout(context.Background(), loadTimeout)
	defer cancel()
	st, err := s.readState(ctx)
	if err != nil {
		return nil, err
	}
	sn := s.buildSnapshot(st)
	s.snap.Store(sn)
	s.announced = sn
	return s, nil
}

// readState reads every ai_* table and the AI settings in one read-only REPEATABLE READ transaction,
// so a snapshot never mixes the tables before and after another process's write.
func (s *Service) readState(ctx context.Context) (state, error) {
	tx, err := s.store.Pool().BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		return state{}, fmt.Errorf("ai: begin: %w", err)
	}
	defer func() {
		rctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), writeTimeout)
		defer cancel()
		_ = tx.Rollback(rctx) // read only: nothing to keep
	}()
	return loadState(ctx, db.New(tx))
}

// AttachQueue gives the service the job queue: from then on a status change caused by this process
// releases the parked jobs of the role, and the queue runs the health checker every HealthInterval.
func (s *Service) AttachQueue(q JobQueue) {
	s.mu.Lock()
	s.queue = q
	s.mu.Unlock()
	q.Every("ai.health", s.cfg.HealthInterval, s.CheckHealth)
}

// Run reloads the configuration every 2 s until ctx ends, and returns nil. A change seen by a
// reload reaches the local subscribers; only the process that caused it publishes ai.status.
func (s *Service) Run(ctx context.Context) error {
	s.mu.Lock()
	every := s.reloadEvery
	s.mu.Unlock()
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-t.C:
			if err := s.reload(ctx, false); err != nil && ctx.Err() == nil {
				s.log.Warn("ai: reload failed", "err", err)
			}
		}
	}
}

// StatusPayload is the body of GET /v1/ai/status and the data of the ai.status event.
type StatusPayload struct {
	Roles              []RoleStatus `json:"roles"`
	QueryUnderstanding bool         `json:"query_understanding"`
}

// StatusPayload is the status of every role and whether query understanding is on.
func (s *Service) StatusPayload() StatusPayload {
	sn := s.snap.Load()
	return StatusPayload{Roles: sn.statuses(), QueryUnderstanding: sn.quEffective}
}

// Status is the binding and availability of one role.
func (s *Service) Status(role Role) RoleStatus { return s.snap.Load().status[role] }

// Statuses is the status of every role, in the order of Roles.
func (s *Service) Statuses() []RoleStatus { return s.snap.Load().statuses() }

// QueryUnderstandingEnabled reports whether search may rewrite queries through chat.
func (s *Service) QueryUnderstandingEnabled() bool { return s.snap.Load().quEffective }

// Subscribe registers a callback for changes in a role's binding or availability. fn runs on the
// reloading goroutine, once per changed role, and must not block.
func (s *Service) Subscribe(fn func(RoleStatus)) {
	s.mu.Lock()
	s.subscribers = append(s.subscribers, fn)
	s.mu.Unlock()
}

// reload reads the database, swaps the snapshot and reports what changed: to the subscribers always,
// and, when own (this process caused the change), as one ai.status event plus the release of the
// jobs parked on a role that became available. An own reload compares with what this process last
// announced, not with the snapshot it replaces: Run's periodic reload may have taken the change in
// between, and the event must still go out (another process's change it carries goes out again,
// which only repeats a status).
func (s *Service) reload(ctx context.Context, own bool) error {
	s.reloadMu.Lock()
	defer s.reloadMu.Unlock()
	st, err := s.readState(ctx)
	if err != nil {
		return err
	}
	next := s.buildSnapshot(st)
	prev := s.snap.Swap(next)
	s.mu.Lock()
	subs := slices.Clone(s.subscribers)
	queue := s.queue
	s.mu.Unlock()
	for _, role := range Roles {
		if is := next.status[role]; prev.status[role] != is {
			for _, fn := range subs {
				fn(is)
			}
		}
	}
	if !own {
		return nil
	}
	was := s.announced
	if !statusChanged(was, next) {
		return nil
	}
	s.announced = next
	if s.events != nil {
		s.events.Publish(events.Event{Type: EventStatus, Data: s.StatusPayload()})
	}
	if queue != nil {
		for _, role := range Roles {
			if !next.status[role].Available || was.status[role].Available {
				continue
			}
			for _, reason := range []string{"nomodel:" + string(role), "model:" + string(role)} {
				if _, err := queue.Release(ctx, reason); err != nil {
					s.log.Warn("ai: releasing parked jobs failed", "reason", reason, "err", err)
				}
			}
		}
	}
	return nil
}

// statusChanged: a role's status or the effective query understanding differs between a and b.
func statusChanged(a, b *snapshot) bool {
	if a.quEffective != b.quEffective {
		return true
	}
	for _, role := range Roles {
		if a.status[role] != b.status[role] {
			return true
		}
	}
	return false
}
