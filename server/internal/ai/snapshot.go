// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package ai

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"time"

	"github.com/google/uuid"

	"github.com/syvoray/sfm/server/internal/ai/catalog"
	"github.com/syvoray/sfm/server/internal/ai/netguard"
)

// credentialUnreadable is the health error of a connection whose sealed secrets do not open (the
// server's SFM_SECRET_KEY changed).
const credentialUnreadable = "the stored key cannot be decrypted; enter it again"

// snapshot is one immutable view of the AI configuration; calls and status read it without locks.
type snapshot struct {
	state       state
	conns       []*connSnap // in the order of the database listing
	connByID    map[uuid.UUID]*connSnap
	models      []*modelSnap
	modelByID   map[uuid.UUID]*modelSnap
	roles       map[Role]roleRow
	status      map[Role]RoleStatus
	quMode      string // auto | on | off
	quEffective bool
}

type connSnap struct {
	row      connRow
	preset   catalog.Preset
	known    bool // the preset is in the catalog
	settings catalog.Settings
	endpoint Endpoint
	credErr  string // credentialUnreadable when the sealed secrets do not open
}

type modelSnap struct {
	row      modelRow
	conn     *connSnap
	family   string
	profile  catalog.Profile   // the four layers
	sources  map[string]string // dotted path -> layer
	adapters map[Role]string   // effective, for each role of the model
	probes   map[Role]Probe
}

// clientKey caches one HTTP client per connection version, so a reload keeps the connection pool.
type clientKey struct {
	conn     uuid.UUID
	updated  time.Time
	locality netguard.Locality
}

type clientEntry struct{ client *http.Client }

func (sn *snapshot) statuses() []RoleStatus {
	out := make([]RoleStatus, 0, len(Roles))
	for _, r := range Roles {
		out = append(out, sn.status[r])
	}
	return out
}

// buildSnapshot turns the database state into the view calls and status read.
func (s *Service) buildSnapshot(st state) *snapshot {
	sn := &snapshot{
		state: st, connByID: map[uuid.UUID]*connSnap{}, modelByID: map[uuid.UUID]*modelSnap{},
		roles: map[Role]roleRow{}, status: map[Role]RoleStatus{}, quMode: st.queryUnderstanding,
	}
	live := map[uuid.UUID]bool{}
	for _, c := range st.conns {
		cs := s.connSnapshot(c)
		sn.conns = append(sn.conns, cs)
		sn.connByID[c.ID] = cs
		live[c.ID] = true
	}
	s.dropClients(live)
	probes := map[uuid.UUID]map[Role]Probe{}
	for _, p := range st.probes {
		if probes[p.ModelID] == nil {
			probes[p.ModelID] = map[Role]Probe{}
		}
		probes[p.ModelID][p.Role] = p
	}
	for _, m := range st.models {
		cs := sn.connByID[m.ConnectionID]
		if cs == nil {
			continue // the foreign key makes this impossible
		}
		ms := &modelSnap{row: m, conn: cs, probes: probes[m.ID]}
		var familyProfile catalog.Profile
		if f, ok := s.catalog.Match(m.Name); ok {
			ms.family, familyProfile = f.Name, f.Profile
		}
		ms.profile, ms.sources = catalog.Overlay(
			catalog.Layer{Source: catalog.SourceCatalog, Profile: familyProfile},
			catalog.Layer{Source: catalog.SourceDiscovery, Profile: m.Discovered},
			catalog.Layer{Source: catalog.SourceProbe, Profile: m.Probed},
			catalog.Layer{Source: catalog.SourceManual, Profile: m.Manual},
		)
		ms.adapters = map[Role]string{}
		for _, r := range m.Roles {
			ms.adapters[r] = effectiveAdapter(cs.preset, m.Adapters, r)
		}
		sn.models = append(sn.models, ms)
		sn.modelByID[m.ID] = ms
	}
	for _, r := range st.roles {
		sn.roles[r.Role] = r
	}
	for _, role := range Roles {
		sn.status[role] = s.roleStatus(sn, role)
	}
	chat := sn.status[RoleChat]
	switch sn.quMode {
	case "on":
		sn.quEffective = chat.Available
	case "off":
		sn.quEffective = false
	default: // auto: only when the chat model stays on the local network
		sn.quEffective = chat.Available && chat.Locality == string(netguard.Local)
	}
	return sn
}

// effectiveAdapter is the model's override for role, else the preset's choice; "" when neither.
func effectiveAdapter(p catalog.Preset, overrides map[Role]string, role Role) string {
	if a := overrides[role]; a != "" {
		return a
	}
	return p.Roles[string(role)]
}

// connSnapshot opens the connection's secrets and builds its endpoint.
func (s *Service) connSnapshot(c connRow) *connSnap {
	cs := &connSnap{row: c}
	cs.preset, cs.known = s.catalog.Preset(c.Preset)
	settings, err := cs.preset.Settings.Merge(c.Options)
	if err != nil {
		s.log.Warn("ai: the options of a connection no longer apply; using the preset's", "connection", c.ID, "err", err)
		settings = cs.preset.Settings
	}
	cs.settings = settings
	h := http.Header{}
	for k, v := range cs.preset.Headers {
		h.Set(k, v)
	}
	if c.credential != nil {
		key, err := s.keyring.Open(credentialsPurpose, c.credential)
		switch {
		case err != nil:
			cs.credErr = credentialUnreadable
		case cs.preset.Auth == "header":
			h.Set(cs.preset.AuthHeader, string(key))
		default: // bearer, and none when a key was given anyway
			h.Set("Authorization", "Bearer "+string(key))
		}
	}
	if c.extraHeaders != nil {
		raw, err := s.keyring.Open(credentialsPurpose, c.extraHeaders)
		var extra map[string]string
		if err != nil || json.Unmarshal(raw, &extra) != nil {
			cs.credErr = credentialUnreadable
		}
		for k, v := range extra {
			h.Set(k, v)
		}
	}
	cs.endpoint = Endpoint{BaseURL: c.BaseURL, Header: h, Client: s.client(c), Settings: settings}
	return cs
}

// client returns the cached client of this version of the connection, or a new one.
func (s *Service) client(c connRow) *http.Client {
	key := clientKey{conn: c.ID, updated: c.UpdatedAt, locality: c.Locality}
	s.mu.Lock()
	defer s.mu.Unlock()
	if e, ok := s.clients[key]; ok {
		return e.client
	}
	for k, e := range s.clients {
		if k.conn == c.ID { // an older version of the same connection
			e.client.CloseIdleConnections()
			delete(s.clients, k)
		}
	}
	cl := s.policy.NewClient(netguard.ClientOptions{AllowExternal: c.Locality == netguard.External})
	s.clients[key] = clientEntry{client: cl}
	return cl
}

// dropClients forgets the clients of deleted connections.
func (s *Service) dropClients(live map[uuid.UUID]bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for k, e := range s.clients {
		if !live[k.conn] {
			e.client.CloseIdleConnections()
			delete(s.clients, k)
		}
	}
}

// roleStatus applies the reasons in order; the first that holds is the role's.
func (s *Service) roleStatus(sn *snapshot, role Role) RoleStatus {
	st := RoleStatus{Role: role, Reason: ReasonNotConfigured}
	rr := sn.roles[role]
	if rr.ModelID == nil {
		return st
	}
	m := sn.modelByID[*rr.ModelID]
	if m == nil {
		return st
	}
	c := m.conn
	st.Bound, st.Locality, st.Provider, st.Model = true, string(c.row.Locality), c.row.Name, m.row.Name
	st.Reason = s.modelReason(m, role)
	st.Available = st.Reason == ""
	return st
}

// modelReason is why m cannot serve role, by the order of the reasons, or "" when it can. Calls to a
// model that is not the bound one (Embed of an index's older model) apply it too.
func (s *Service) modelReason(m *modelSnap, role Role) string {
	c := m.conn
	external := c.row.Locality == netguard.External
	switch {
	case !c.row.Enabled:
		return ReasonConnectionDisabled
	case external && s.policy.DenyExternal:
		return ReasonExternalDenied
	case external && !c.row.ExternalConfirmed:
		return ReasonNeedsConfirmation
	case c.row.Health == HealthDown || c.credErr != "" || !c.known:
		return ReasonConnectionDown
	case m.row.MissingSince != nil:
		return ReasonModelMissing
	case m.row.DownSince != nil:
		return ReasonModelFailing
	}
	p, ok := m.probes[role]
	switch {
	case !ok || p.Fingerprint != probeFingerprint(c.row, m.row, role, m.adapters[role]):
		return ReasonProbePending
	case p.Outcome != ProbePassed:
		return ReasonProbeFailed
	}
	return ""
}

// probeFingerprint is the first 16 hex digits of the SHA-256 of the canonical JSON of what a capability
// test depends on: preset, base URL, options, model name, the role's adapter and the manual profile.
func probeFingerprint(c connRow, m modelRow, _ Role, adapter string) string {
	var options any = map[string]any{}
	if len(c.Options) > 0 {
		var v any
		if json.Unmarshal(c.Options, &v) == nil && v != nil {
			options = v
		}
	}
	doc := struct {
		Preset  string          `json:"preset"`
		BaseURL string          `json:"base_url"`
		Options any             `json:"options"`
		Model   string          `json:"model"`
		Adapter string          `json:"adapter"`
		Manual  catalog.Profile `json:"manual"`
	}{c.Preset, c.BaseURL, options, m.Name, adapter, m.Manual}
	b, _ := json.Marshal(doc) // encoding/json writes map keys in order: canonical
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:8])
}

// connectionView is a connection as the API shows it: a key that does not open shows as down.
func (cs *connSnap) view() Connection {
	c := cs.row.Connection
	c.ExtraHeaderNames = append([]string{}, c.ExtraHeaderNames...)
	if cs.credErr != "" {
		c.Health, c.HealthError = HealthDown, cs.credErr
	}
	return c
}

// view is a model as the API shows it.
func (ms *modelSnap) view() Model {
	m := Model{
		ID: ms.row.ID, ConnectionID: ms.row.ConnectionID, Name: ms.row.Name,
		Roles: append([]Role{}, ms.row.Roles...), Adapters: map[Role]string{}, Family: ms.family,
		Profile: ms.profile, Sources: map[string]string{}, Manual: ms.row.Manual,
		Missing: ms.row.MissingSince != nil, Failing: ms.row.DownSince != nil, FailingError: ms.row.DownError,
		CreatedAt: ms.row.CreatedAt, UpdatedAt: ms.row.UpdatedAt,
	}
	for r, a := range ms.adapters {
		m.Adapters[r] = a
	}
	for k, v := range ms.sources {
		m.Sources[k] = v
	}
	for _, r := range Roles {
		if p, ok := ms.probes[r]; ok {
			m.Probes = append(m.Probes, p)
		}
	}
	return m
}
