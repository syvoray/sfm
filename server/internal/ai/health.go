// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package ai

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/syvoray/sfm/server/internal/ai/catalog"
	"github.com/syvoray/sfm/server/internal/ai/netguard"
	"github.com/syvoray/sfm/server/internal/store/db"
)

// The health checker (spec §9.6).
const (
	healthTimeout    = 10 * time.Second // each connection's check in a round
	healthBodyBytes  = 512              // read from a failed health answer, for its message
	listingRetry     = 5 * time.Minute  // a failed list_seconds listing is tried again this soon at most
	probeRetryAfter  = 5 * time.Minute  // a bound role's test that could not run is run again this late
	pingPrompt       = "Reply with the single word OK."
	pingOutputTokens = 8
	pingText         = "ping"
)

// CheckHealth is one round of the health checker (spec §9.6). AttachQueue schedules it with
// q.Every("ai.health", cfg.HealthInterval, s.CheckHealth). It returns only context errors, and a round
// that finds another one running returns at once.
//
// A round (1) checks every enabled connection, in parallel and within 10 s each (checkConnection);
// (2) reloads as a write of its own; (3) runs the capability test of each bound role whose test is
// pending, or could not run five minutes ago or more, one at a time; and (4) releases the parked jobs of every available role, and the jobs
// parked on the budget of every bound role whose background budget is not spent today. Step 4 runs
// every round, not only when a role changes, because a job can park after the change.
func (s *Service) CheckHealth(ctx context.Context) error {
	if !s.healthMu.TryLock() {
		return nil
	}
	defer s.healthMu.Unlock()
	sn := s.snap.Load()
	var wg sync.WaitGroup
	for _, cs := range sn.conns {
		// A disabled connection is left alone; one whose preset is unknown or whose key does not open
		// is down whatever it answers.
		if !cs.row.Enabled || !cs.known || cs.credErr != "" {
			continue
		}
		wg.Go(func() { s.checkConnection(ctx, sn, cs) })
	}
	wg.Wait()
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := s.reload(ctx, true); err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		s.log.Warn("ai: reload after the health check failed", "err", err)
	}
	for _, role := range Roles {
		cur := s.snap.Load()
		if !s.probeDue(cur, role) {
			continue
		}
		if _, err := s.Probe(ctx, *cur.roles[role].ModelID, role); err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			s.log.Warn("ai: the health check could not run a capability test", "role", role, "err", err)
		}
	}
	return s.releaseParked(ctx)
}

// probeDue: the bound role's capability test is pending, or its latest test could not run (an
// error, not a model that failed the test) at least probeRetryAfter ago.
func (s *Service) probeDue(sn *snapshot, role Role) bool {
	st := sn.status[role]
	if !st.Bound {
		return false
	}
	switch st.Reason {
	case ReasonProbePending:
		return true
	case ReasonProbeFailed:
		p := sn.modelByID[*sn.roles[role].ModelID].probes[role]
		return p.Outcome == ProbeError && s.now().Sub(p.CreatedAt) >= probeRetryAfter
	}
	return false
}

// checkConnection is step 1 of a round for one connection. The address is classified again: a host
// that does not resolve is down; a local connection that now resolves outside the local network
// becomes external and unconfirmed; an external connection is contacted only once an administrator
// confirmed it, and never under SFM_AI_EXTERNAL=deny. Any other is reached as settings.health says
// (reach), over a client of its own so that the answer is the provider's now, and its health
// recorded. On an up connection each failing model gets one minimal request (pingFailing).
func (s *Service) checkConnection(ctx context.Context, sn *snapshot, cs *connSnap) {
	cctx, cancel := context.WithTimeout(ctx, healthTimeout)
	defer cancel()
	loc, err := s.policy.Classify(cctx, cs.row.BaseURL)
	switch {
	case err != nil:
		if ctx.Err() == nil {
			s.recordHealth(ctx, cs, fmt.Errorf("the host of base_url does not resolve: %w", err))
		}
		return
	case loc == netguard.External && cs.row.Locality == netguard.Local:
		// Nothing may leave for the new address before an administrator confirms it.
		wctx, wcancel := context.WithTimeout(ctx, writeTimeout)
		defer wcancel()
		if _, err := s.store.Queries().SetAIConnectionLocality(wctx, db.SetAIConnectionLocalityParams{
			ID: cs.row.ID, Locality: string(netguard.External), ExternalConfirmed: false, UpdatedAt: cs.row.UpdatedAt}); err != nil {
			s.log.Warn("ai: recording a connection that turned external failed", "connection", cs.row.ID, "err", err)
		}
		return
	case cs.row.Locality == netguard.External && (s.policy.DenyExternal || !cs.row.ExternalConfirmed):
		return // nothing leaves for an external address an administrator has not confirmed
	}
	ep := s.adminEndpoint(cs)
	defer ep.Client.CloseIdleConnections()
	err = s.reach(cctx, sn, cs, ep)
	if ctx.Err() != nil {
		return // the round was cancelled: that says nothing about the connection
	}
	s.recordHealth(ctx, cs, err)
	if err == nil {
		s.pingFailing(ctx, sn, cs, ep)
	}
}

// reach checks that the connection answers. With health.lists and a discovery method, the model
// listing is the check and also marks the models that left it. With another path, a GET on it; no
// model is marked missing by it, except that a preset with list_seconds and discovery lists them that
// often. Without a path, a TCP connection.
func (s *Service) reach(ctx context.Context, sn *snapshot, cs *connSnap, ep Endpoint) error {
	h := cs.settings.Health
	discovers := cs.preset.Discovery != "" && cs.preset.Discovery != catalog.DiscoveryNone
	switch {
	case h.Lists && discovers:
		return s.listModels(ctx, sn, cs, ep)
	case h.Path != "":
		if err := getHealth(ctx, ep, h); err != nil {
			return err
		}
		if discovers && cs.preset.ListSeconds > 0 && s.listingDue(cs.row.ID) {
			err := s.listModels(ctx, sn, cs, ep)
			if ctx.Err() != nil {
				return nil
			}
			s.scheduleListing(cs.row.ID, time.Duration(cs.preset.ListSeconds)*time.Second, err)
			if err != nil {
				s.log.Info("ai: listing the models of a connection failed", "connection", cs.row.ID, "err", err)
			}
		}
		return nil
	}
	return dialHealth(ctx, s.policy, cs)
}

// listModels asks the connection for the names it serves and marks each of its models present or
// missing (a model that was never listed is never marked missing).
func (s *Service) listModels(ctx context.Context, sn *snapshot, cs *connSnap, ep Endpoint) error {
	d, err := s.protocols.Discoverer(cs.preset.Discovery, ep)
	if err != nil {
		return err
	}
	names, err := d.Names(ctx)
	if err != nil {
		return err
	}
	wctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), writeTimeout)
	defer cancel()
	for _, ms := range sn.models {
		if ms.row.ConnectionID != cs.row.ID {
			continue
		}
		present := slices.Contains(names, ms.row.Name)
		if _, err := s.store.Queries().SetAIModelListed(wctx, db.SetAIModelListedParams{ID: ms.row.ID, Present: present}); err != nil {
			s.log.Warn("ai: recording the model listing failed", "model", ms.row.ID, "err", err)
		}
	}
	return nil
}

// listingDue: this process never listed the connection's models, or their next listing is due.
func (s *Service) listingDue(conn uuid.UUID) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	next, ok := s.nextList[conn]
	return !ok || !s.now().Before(next)
}

// scheduleListing sets the next listing: every after one that worked, sooner after one that failed.
func (s *Service) scheduleListing(conn uuid.UUID, every time.Duration, err error) {
	wait := every
	if err != nil {
		wait = min(every, listingRetry)
	}
	s.mu.Lock()
	s.nextList[conn] = s.now().Add(wait)
	s.mu.Unlock()
}

// getHealth is a GET on the health path, joined to the base URL, or to its scheme and host alone with
// root. Any answer below 500 other than 401 and 403 means the server is up.
func getHealth(ctx context.Context, ep Endpoint, h catalog.HealthSettings) error {
	target := ep.BaseURL + h.Path
	if h.Root {
		u, err := url.Parse(ep.BaseURL)
		if err != nil {
			return fmt.Errorf("ai: base_url: %w", err)
		}
		target = u.Scheme + "://" + u.Host + h.Path
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return fmt.Errorf("ai: health request: %w", err)
	}
	req.Header = ep.Header.Clone()
	resp, err := ep.Client.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, healthBodyBytes))
	if resp.StatusCode >= 500 || resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		return &ProviderError{Status: resp.StatusCode, Message: cutUTF8(strings.TrimSpace(string(body)), maxProviderMessage)}
	}
	return nil
}

// dialHealth opens and closes a TCP connection to the host and port of the base URL, through the
// same guard as the HTTP clients.
func dialHealth(ctx context.Context, p netguard.Policy, cs *connSnap) error {
	u, err := url.Parse(cs.row.BaseURL)
	if err != nil {
		return fmt.Errorf("ai: base_url: %w", err)
	}
	port := u.Port()
	if port == "" {
		port = "80"
		if u.Scheme == "https" {
			port = "443"
		}
	}
	dial := p.Dialer(netguard.ClientOptions{AllowExternal: cs.row.Locality == netguard.External})
	conn, err := dial(ctx, "tcp", net.JoinHostPort(u.Hostname(), port))
	if err != nil {
		return err
	}
	_ = conn.Close()
	return nil
}

// recordHealth stores the result of a connection's check; the message is cut to 500 bytes.
func (s *Service) recordHealth(ctx context.Context, cs *connSnap, err error) {
	health, msg := HealthUp, ""
	if err != nil {
		health, msg = HealthDown, cutUTF8(err.Error(), maxFailureMessage)
	}
	wctx, cancel := context.WithTimeout(ctx, writeTimeout)
	defer cancel()
	if _, werr := s.store.Queries().SetAIConnectionHealth(wctx, db.SetAIConnectionHealthParams{
		ID: cs.row.ID, Health: health, HealthError: msg, UpdatedAt: cs.row.UpdatedAt}); werr != nil {
		s.log.Warn("ai: recording the health of a connection failed", "connection", cs.row.ID, "err", werr)
	}
}

// pingFailing sends each failing model of an up connection one minimal request of its first bound
// role (else of its first role); only a clean answer clears the mark.
func (s *Service) pingFailing(ctx context.Context, sn *snapshot, cs *connSnap, ep Endpoint) {
	for _, ms := range sn.models {
		if ms.row.ConnectionID != cs.row.ID || ms.row.DownSince == nil || len(ms.row.Roles) == 0 {
			continue
		}
		role := pingRole(sn, ms)
		if err := s.ping(ctx, ms, role, ep); err != nil {
			if ctx.Err() != nil {
				return
			}
			s.log.Info("ai: a failing model still fails", "model", ms.row.ID, "role", role, "err", err)
			continue
		}
		wctx, cancel := context.WithTimeout(ctx, writeTimeout)
		if _, err := s.store.Queries().ClearAIModelDown(wctx, ms.row.ID); err != nil {
			s.log.Warn("ai: clearing a failing model failed", "model", ms.row.ID, "err", err)
		}
		cancel()
	}
}

// pingRole is the first role, in the order of Roles, the model is bound to, else its first role.
func pingRole(sn *snapshot, ms *modelSnap) Role {
	for _, role := range Roles {
		if rr := sn.roles[role]; rr.ModelID != nil && *rr.ModelID == ms.row.ID && slices.Contains(ms.row.Roles, role) {
			return role
		}
	}
	return ms.row.Roles[0]
}

// ping is one minimal request of role to ms over ep, through the connection's gate and without
// retries: chat and vision "Reply with the single word OK." with 8 output tokens, embed ["ping"],
// rerank ("ping", ["ping"]), asr the test audio. An error, or an answer of the wrong shape, is a
// failure; an answer is metered as interactive work. A cold model of a load-on-demand preset gets
// the preset's cold start instead of the 10 s.
func (s *Service) ping(ctx context.Context, ms *modelSnap, role Role, ep Endpoint) error {
	var cold time.Duration
	if p := ms.conn.preset; p.LoadOnDemand {
		cold = time.Duration(p.ColdStartSeconds) * time.Second
	}
	pctx, cancel := context.WithTimeout(ctx, s.warmth.timeout(ms.row.ID, healthTimeout, cold))
	defer cancel()
	release, err := s.connGate(ms.conn).acquire(pctx, true)
	if err != nil {
		return err
	}
	defer release()
	once := func(ctx context.Context, fn func(context.Context) error) error { return fn(ctx) }
	adapter := ms.adapters[role]
	var (
		u    Usage
		cost *float64
	)
	switch role {
	case RoleChat, RoleVision:
		proto, err := s.protocols.Chat(adapter, ep)
		if err != nil {
			return err
		}
		res, err := proto.Chat(pctx, ChatCall{Model: ms.row.Name, MaxTokens: pingOutputTokens, Extra: reasoningFragment(ms, "off"),
			Messages: []Message{{Role: "user", Parts: []Part{{Text: pingPrompt}}}}})
		if err != nil {
			return err
		}
		u, cost = res.Usage, res.Cost
	case RoleEmbed:
		proto, err := s.protocols.Embed(adapter, ep)
		if err != nil {
			return err
		}
		res, err := proto.Embed(pctx, EmbedCall{Model: ms.row.Name, Inputs: []string{pingText}})
		if err != nil {
			return err
		}
		if len(res.Vectors) != 1 || len(res.Vectors[0]) == 0 {
			return fmt.Errorf("ai: the model returned %d vectors for one input", len(res.Vectors))
		}
		u, cost = res.Usage, res.Cost
	case RoleRerank:
		var ref ChatRef
		if adapter == catalog.AdapterRerankLLM {
			if ref, _, err = s.chatRefOn(ms, ep, once); err != nil {
				return err
			}
		}
		proto, err := s.protocols.Rerank(adapter, ep, ref)
		if err != nil {
			return err
		}
		res, err := proto.Rerank(pctx, RerankCall{Model: ms.row.Name, Query: pingText, Documents: []string{pingText}})
		if err != nil {
			return err
		}
		if len(res.Scores) != 1 {
			return fmt.Errorf("ai: the reranker returned %d scores for one document", len(res.Scores))
		}
		u, cost = res.Usage, res.Cost
	case RoleASR:
		var ref ChatRef
		if adapter == catalog.AdapterASRChat {
			if ref, _, err = s.chatRefOn(ms, ep, once); err != nil {
				return err
			}
		}
		proto, err := s.protocols.ASR(adapter, ep, ref)
		if err != nil {
			return err
		}
		wav := ProbeSpeechWAV()
		res, err := proto.Transcribe(pctx, ASRCall{Model: ms.row.Name, WAV: wav, Language: "en"})
		if err != nil {
			return err
		}
		if res.Usage.AudioSeconds == 0 {
			if info, err := parseWAV(wav); err == nil {
				res.Usage.AudioSeconds = info.Duration.Seconds()
			}
		}
		u, cost = res.Usage, res.Cost
	default:
		return fmt.Errorf("ai: no health request for role %q", role)
	}
	s.warmth.touch(ms.row.ID)
	wctx, wcancel := context.WithTimeout(context.WithoutCancel(ctx), writeTimeout)
	defer wcancel()
	if err := s.meter.record(wctx, ms.conn.row.ID, ms.row.ID, role, false, u, costOf(role, u, cost, ms.profile.Price)); err != nil {
		s.log.Warn("ai: metering a health request failed", "model", ms.row.ID, "err", err)
	}
	return nil
}

// releaseParked is step 4 of a round: the jobs parked on every available role, and the jobs parked
// on the budget of every bound role whose background budget is not spent today (UTC).
func (s *Service) releaseParked(ctx context.Context) error {
	s.mu.Lock()
	queue := s.queue
	s.mu.Unlock()
	if queue == nil {
		return nil
	}
	sn := s.snap.Load()
	today, spentErr := s.meter.spentToday(ctx)
	if spentErr != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		s.log.Warn("ai: reading today's usage failed; jobs parked on a budget stay parked", "err", spentErr)
	}
	var reasons []string
	for _, role := range Roles {
		st := sn.status[role]
		if st.Available {
			reasons = append(reasons, "model:"+string(role), "nomodel:"+string(role))
		}
		if !st.Bound {
			continue
		}
		ms := sn.modelByID[*sn.roles[role].ModelID]
		cs := ms.conn
		if b, ok := cs.row.Budgets[role]; ok && b.Mode != BudgetUnlimited {
			if spentErr != nil || unmeasurable(b, ms, role) || b.exhausted(today[budgetKey{Conn: cs.row.ID, Role: role}]) {
				continue
			}
		}
		reasons = append(reasons, "budget:"+string(role))
	}
	for _, reason := range reasons {
		if _, err := queue.Release(ctx, reason); err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			s.log.Warn("ai: releasing parked jobs failed", "reason", reason, "err", err)
		}
	}
	return nil
}
