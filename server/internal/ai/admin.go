// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package ai

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/textproto"
	"net/url"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/syvoray/sfm/server/internal/ai/catalog"
	"github.com/syvoray/sfm/server/internal/ai/netguard"
	"github.com/syvoray/sfm/server/internal/apperr"
	"github.com/syvoray/sfm/server/internal/store/db"
)

// ConnectionInput creates (Preset required) or changes (Preset ignored) a connection.
type ConnectionInput struct {
	Name              *string
	Preset            string
	BaseURL           *string            // nil: the preset's URL on create, unchanged on update
	APIKey            *string            // nil: unchanged; "": remove
	ExtraHeaders      *map[string]string // nil: unchanged; empty: remove all
	Options           json.RawMessage    // nil: unchanged
	MaxConcurrency    *int               // default 4
	RequestsPerMinute *int               // default 0
	Budgets           Budgets            // nil: unchanged
	Enabled           *bool              // default true
	ConfirmExternal   bool
}

// Model is a registered model as the API shows it.
type Model struct {
	ID, ConnectionID     uuid.UUID
	Name                 string
	Roles                []Role
	Adapters             map[Role]string   // effective: the override, else the preset's
	Family               string            // "" when the catalog does not know the name
	Profile              catalog.Profile   // catalog, discovery, probe and manual layers
	Sources              map[string]string // dotted path -> layer
	Manual               catalog.Profile
	Missing, Failing     bool
	FailingError         string
	Probes               []Probe // the latest per role
	CreatedAt, UpdatedAt time.Time
}

// ModelInput creates (ConnectionID, Name and Roles required) or changes a model (nil = unchanged).
type ModelInput struct {
	ConnectionID uuid.UUID
	Name         string
	Roles        []Role
	Adapters     map[Role]string // overrides of the preset's choice
	Manual       *catalog.Profile
}

// Discovered is one model a connection lists.
type Discovered struct {
	Name       string
	Roles      []Role // the listing's suggestion, else the catalog family's
	Family     string
	Registered bool
	Profile    catalog.Profile // catalog layer under the discovery layer
}

// Settings are the AI settings of the server.
type Settings struct {
	QueryUnderstanding string // auto | on | off
	Effective          bool
}

// Limits of names.
const (
	maxConnectionName = 80
	maxModelName      = 200
	maxConcurrencyCap = 256
)

func invalid(code, detail string) error  { return apperr.New(apperr.Invalid, code, detail) }
func conflict(code, detail string) error { return apperr.New(apperr.Conflict, code, detail) }
func notFound(what string) error         { return apperr.New(apperr.NotFound, "not_found", what+" not found") }
func isCode(err error, code string) bool {
	var pe *pgconn.PgError
	return errors.As(err, &pe) && pe.Code == code
}
func uniqueViolation(err error) bool     { return isCode(err, "23505") }
func foreignKeyViolation(err error) bool { return isCode(err, "23503") }
func validName(name string, max int) bool {
	return strings.TrimSpace(name) != "" && utf8.RuneCountInString(name) <= max
}

// Presets is the catalog's list of presets.
func (s *Service) Presets() []catalog.Preset { return s.catalog.Presets() }

// Connections lists every connection, in the order they were created.
func (s *Service) Connections() []Connection {
	sn := s.snap.Load()
	out := make([]Connection, 0, len(sn.conns))
	for _, c := range sn.conns {
		out = append(out, c.view())
	}
	return out
}

// Connection returns one connection.
func (s *Service) Connection(id uuid.UUID) (Connection, error) {
	c := s.snap.Load().connByID[id]
	if c == nil {
		return Connection{}, notFound("connection")
	}
	return c.view(), nil
}

// CreateConnection validates and stores a connection.
func (s *Service) CreateConnection(ctx context.Context, in ConnectionInput) (Connection, error) {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	p, ok := s.catalog.Preset(in.Preset)
	if !ok {
		return Connection{}, invalid("unknown_preset", fmt.Sprintf("preset %q is not in the catalog", in.Preset))
	}
	row := connRow{Connection: Connection{
		ID: uuid.Must(uuid.NewV7()), Preset: p.ID, MaxConcurrency: defaultMaxConcurrent, Enabled: true,
		Budgets: Budgets{}, Options: json.RawMessage("{}"), ExtraHeaderNames: []string{},
	}}
	if in.BaseURL == nil {
		in.BaseURL = &p.BaseURL
	}
	if err := s.applyConnection(ctx, &row, p, in, true); err != nil {
		return Connection{}, err
	}
	if _, err := insertConnection(ctx, s.store.Queries(), row); err != nil {
		if uniqueViolation(err) {
			return Connection{}, conflict("name_conflict", "a connection with that name already exists")
		}
		return Connection{}, err
	}
	if err := s.reload(ctx, true); err != nil {
		return Connection{}, err
	}
	return s.Connection(row.ID)
}

// UpdateConnection changes what the input sets.
func (s *Service) UpdateConnection(ctx context.Context, id uuid.UUID, in ConnectionInput) (Connection, error) {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	r, err := s.store.Queries().GetAIConnection(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return Connection{}, notFound("connection")
	}
	if err != nil {
		return Connection{}, err
	}
	row, err := connFromDB(r)
	if err != nil {
		return Connection{}, err
	}
	p, ok := s.catalog.Preset(row.Preset)
	if !ok {
		return Connection{}, invalid("unknown_preset", fmt.Sprintf("preset %q is no longer in the catalog", row.Preset))
	}
	if err := s.applyConnection(ctx, &row, p, in, false); err != nil {
		return Connection{}, err
	}
	if _, err := updateConnection(ctx, s.store.Queries(), row); err != nil {
		if uniqueViolation(err) {
			return Connection{}, conflict("name_conflict", "a connection with that name already exists")
		}
		return Connection{}, err
	}
	if err := s.reload(ctx, true); err != nil {
		return Connection{}, err
	}
	return s.Connection(row.ID)
}

// checkConnectionInput is every check of a connection input that needs neither the database nor
// the network: the name, base_url, extra headers, options, budgets and limits. The administration
// and ParseBootstrap share it; create says whether the input makes a new connection.
func checkConnectionInput(p catalog.Preset, in ConnectionInput, create bool) error {
	if (in.Name != nil || create) && (in.Name == nil || !validName(*in.Name, maxConnectionName)) {
		return invalid("invalid_name", fmt.Sprintf("name must hold 1 to %d characters", maxConnectionName))
	}
	if in.BaseURL != nil {
		if _, err := cleanBaseURL(*in.BaseURL); err != nil {
			return err
		}
	}
	if in.ExtraHeaders != nil {
		if _, err := canonicalHeaders(*in.ExtraHeaders); err != nil {
			return err
		}
	}
	if in.Options != nil {
		if _, err := p.Settings.Merge(in.Options); err != nil {
			return invalid("invalid_options", err.Error())
		}
	}
	if in.Budgets != nil {
		if err := validateBudgets(in.Budgets); err != nil {
			return invalid("invalid_budget", err.Error())
		}
	}
	if c := in.MaxConcurrency; c != nil && (*c < 1 || *c > maxConcurrencyCap) || in.RequestsPerMinute != nil && *in.RequestsPerMinute < 0 {
		return invalid("invalid_limits", fmt.Sprintf("max_concurrency must be 1 to %d and requests_per_minute at least 0", maxConcurrencyCap))
	}
	return nil
}

// applyConnection validates in and applies it to row; create says whether the row is new.
func (s *Service) applyConnection(ctx context.Context, row *connRow, p catalog.Preset, in ConnectionInput, create bool) error {
	if err := checkConnectionInput(p, in, create); err != nil {
		return err
	}
	if in.Name != nil || create {
		name := strings.TrimSpace(*in.Name)
		for _, c := range s.snap.Load().conns {
			if c.row.ID != row.ID && strings.EqualFold(c.row.Name, name) {
				return conflict("name_conflict", "a connection with that name already exists")
			}
		}
		row.Name = name
	}
	urlChanged := false
	if in.BaseURL != nil {
		base, _ := cleanBaseURL(*in.BaseURL) // checked above
		urlChanged = base != row.BaseURL
		row.BaseURL = base
	}
	if in.ExtraHeaders != nil {
		names, sealed, err := s.sealHeaders(*in.ExtraHeaders)
		if err != nil {
			return err
		}
		row.ExtraHeaderNames, row.extraHeaders = names, sealed
	}
	if in.Options != nil {
		row.Options = append(json.RawMessage(nil), in.Options...)
		if len(row.Options) == 0 || string(row.Options) == "null" {
			row.Options = json.RawMessage("{}")
		}
	}
	if in.Budgets != nil {
		sn := s.snap.Load()
		if cs := sn.connByID[row.ID]; cs != nil {
			for _, role := range Roles {
				if b, ok := in.Budgets[role]; ok {
					if ms := boundOn(sn, role, cs); ms != nil && unmeasurable(b, ms, role) {
						return priceUnknown(role, cs.row.Name, ms.row.Name)
					}
				}
			}
		}
		row.Budgets = in.Budgets
	}
	if in.MaxConcurrency != nil {
		row.MaxConcurrency = *in.MaxConcurrency
	}
	if in.RequestsPerMinute != nil {
		row.RequestsPerMinute = *in.RequestsPerMinute
	}
	if in.Enabled != nil {
		row.Enabled = *in.Enabled
	}
	if in.APIKey != nil {
		if *in.APIKey == "" {
			row.credential = nil
		} else {
			sealed, err := s.keyring.Seal(credentialsPurpose, []byte(*in.APIKey))
			if err != nil {
				return err
			}
			row.credential = sealed
		}
		row.HasCredential = row.credential != nil
	}
	wasExternal := row.Locality == netguard.External
	if create || urlChanged {
		loc, err := s.policy.Classify(ctx, row.BaseURL)
		if err != nil {
			return invalid("unresolvable_host", "the host of base_url does not resolve")
		}
		row.Locality = loc
	}
	if row.Locality != netguard.External {
		row.ExternalConfirmed = false
		return nil
	}
	if s.policy.DenyExternal {
		return invalid("external_denied", "base_url is outside the local network and SFM_AI_EXTERNAL is deny")
	}
	if create || urlChanged || !wasExternal {
		row.ExternalConfirmed = false // a new external address is confirmed again
	}
	if in.ConfirmExternal {
		row.ExternalConfirmed = true
	}
	if row.ExternalConfirmed { // newly confirmed, or kept confirmed: the budgets stay complete
		for _, role := range slices.Sorted(maps.Keys(p.Roles)) {
			if _, ok := row.Budgets[Role(role)]; !ok {
				return invalid("budget_required", fmt.Sprintf("a confirmed external connection needs a budget for every role of the preset (%s has none)", role))
			}
		}
	}
	return nil
}

// cleanBaseURL: an http or https URL with a host and no user, query or fragment, without the final slash.
func cleanBaseURL(raw string) (string, error) {
	bad := invalid("invalid_base_url", "base_url must be an http or https URL with a host, without a user, a query or a fragment")
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" || u.User != nil ||
		u.RawQuery != "" || u.ForceQuery || u.Fragment != "" {
		return "", bad
	}
	return strings.TrimRight(u.String(), "/"), nil
}

// reservedHeaders are the request headers the HTTP client owns.
var reservedHeaders = []string{"Host", "Content-Length", "Content-Type", "Connection", "Transfer-Encoding", "Upgrade", "Te", "Trailer"}

// canonicalHeaders validates extra headers and returns them under their canonical names.
func canonicalHeaders(h map[string]string) (map[string]string, error) {
	canon := map[string]string{}
	for _, name := range slices.Sorted(maps.Keys(h)) {
		value := h[name]
		if !isToken(name) {
			return nil, invalid("invalid_header", fmt.Sprintf("extra header name %q is not an HTTP token", name))
		}
		c := textproto.CanonicalMIMEHeaderKey(name)
		if slices.Contains(reservedHeaders, c) || strings.HasPrefix(c, "Proxy-") {
			return nil, invalid("invalid_header", fmt.Sprintf("extra header %s is set by the server itself", c))
		}
		if strings.ContainsAny(value, "\r\n\x00") {
			return nil, invalid("invalid_header", fmt.Sprintf("the value of extra header %s holds a line break", c))
		}
		if _, dup := canon[c]; dup {
			return nil, invalid("invalid_header", fmt.Sprintf("extra header %s is given twice", c))
		}
		canon[c] = value
	}
	return canon, nil
}

// sealHeaders validates extra headers and seals them as one JSON object; names come back canonical
// and sorted. An empty map removes them all.
func (s *Service) sealHeaders(h map[string]string) ([]string, []byte, error) {
	if len(h) == 0 {
		return []string{}, nil, nil
	}
	canon, err := canonicalHeaders(h)
	if err != nil {
		return nil, nil, err
	}
	raw, err := json.Marshal(canon)
	if err != nil {
		return nil, nil, err
	}
	sealed, err := s.keyring.Seal(credentialsPurpose, raw)
	if err != nil {
		return nil, nil, err
	}
	names := make([]string, 0, len(canon))
	for c := range canon {
		names = append(names, c)
	}
	slices.Sort(names)
	return names, sealed, nil
}

// isToken: RFC 9110 token characters.
func isToken(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', strings.ContainsRune("!#$%&'*+-.^_`|~", r):
		default:
			return false
		}
	}
	return true
}

// DeleteConnection deletes a connection and its models; a bound model protects it.
func (s *Service) DeleteConnection(ctx context.Context, id uuid.UUID) error {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	q := s.store.Queries()
	if n, err := q.CountAIRolesForConnection(ctx, id); err != nil {
		return err
	} else if n > 0 {
		return conflict("connection_in_use", "a model of this connection is bound to a role")
	}
	n, err := q.DeleteAIConnection(ctx, id)
	if foreignKeyViolation(err) {
		return conflict("connection_in_use", "a model of this connection is bound to a role")
	}
	if err != nil {
		return err
	}
	if n == 0 {
		return notFound("connection")
	}
	return s.reload(ctx, true)
}

// Models lists the models of one connection, or of every connection with nil.
func (s *Service) Models(connection *uuid.UUID) []Model {
	sn := s.snap.Load()
	out := []Model{}
	for _, m := range sn.models {
		if connection == nil || m.row.ConnectionID == *connection {
			out = append(out, m.view())
		}
	}
	return out
}

// Model returns one model.
func (s *Service) Model(id uuid.UUID) (Model, error) {
	m := s.snap.Load().modelByID[id]
	if m == nil {
		return Model{}, notFound("model")
	}
	return m.view(), nil
}

// CreateModel registers a model and, when its connection lists models, reads its discovered profile.
func (s *Service) CreateModel(ctx context.Context, in ModelInput) (Model, error) {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	cs := s.snap.Load().connByID[in.ConnectionID]
	if cs == nil {
		return Model{}, invalid("unknown_connection", "connection_id names no connection")
	}
	if !validName(in.Name, maxModelName) {
		return Model{}, invalid("invalid_name", fmt.Sprintf("name must hold 1 to %d characters", maxModelName))
	}
	m := modelRow{ID: uuid.Must(uuid.NewV7()), ConnectionID: cs.row.ID, Name: strings.TrimSpace(in.Name), Roles: in.Roles, Adapters: in.Adapters}
	if in.Manual != nil {
		m.Manual = *in.Manual
	}
	if err := s.checkModel(cs, m); err != nil {
		return Model{}, err
	}
	q := s.store.Queries()
	if _, err := insertModel(ctx, q, m); err != nil {
		if uniqueViolation(err) {
			return Model{}, conflict("model_conflict", "the connection already has a model with that name")
		}
		return Model{}, err
	}
	if cs.preset.Discovery != catalog.DiscoveryNone {
		s.readDiscovered(ctx, cs, m)
	}
	if err := s.reload(ctx, true); err != nil {
		return Model{}, err
	}
	return s.Model(m.ID)
}

// readDiscovered asks the connection's listing, once, about new models; any failure leaves them as
// they are.
func (s *Service) readDiscovered(ctx context.Context, cs *connSnap, models ...modelRow) {
	ep := s.adminEndpoint(cs)
	defer ep.Client.CloseIdleConnections()
	d, err := s.protocols.Discoverer(cs.preset.Discovery, ep)
	if err != nil {
		return
	}
	dctx, cancel := context.WithTimeout(ctx, discoverTimeout)
	defer cancel()
	listed, err := d.Models(dctx)
	if err != nil {
		s.log.Info("ai: model discovery failed; the model is registered without it", "connection", cs.row.ID, "err", err)
		return
	}
	q := s.store.Queries()
	for _, m := range models {
		i := slices.IndexFunc(listed, func(dm DiscoveredModel) bool { return dm.Name == m.Name })
		if i < 0 {
			continue
		}
		raw, err := document(listed[i].Profile)
		if err == nil {
			err = q.SetAIModelDiscovered(ctx, db.SetAIModelDiscoveredParams{ID: m.ID, ProfileDiscovered: raw})
		}
		if err == nil {
			_, err = q.SetAIModelListed(ctx, db.SetAIModelListedParams{ID: m.ID, Present: true})
		}
		if err != nil {
			s.log.Warn("ai: storing the discovered profile failed", "model", m.ID, "err", err)
		}
	}
}

// adminEndpoint is cs's endpoint with a client of its own: what an administrator asks travels over a
// fresh connection, reflects the provider as it is now, and leaves nothing in the pool the calls
// use. The caller closes the client's idle connections when done.
func (s *Service) adminEndpoint(cs *connSnap) Endpoint {
	ep := cs.endpoint
	ep.Client = s.policy.NewClient(netguard.ClientOptions{AllowExternal: cs.row.Locality == netguard.External})
	return ep
}

// UpdateModel changes the roles, adapters or manual profile of a model.
func (s *Service) UpdateModel(ctx context.Context, id uuid.UUID, in ModelInput) (Model, error) {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	sn := s.snap.Load()
	ms := sn.modelByID[id]
	if ms == nil {
		return Model{}, notFound("model")
	}
	m := ms.row
	if in.Roles != nil {
		for role, rr := range sn.roles {
			if rr.ModelID != nil && *rr.ModelID == id && !slices.Contains(in.Roles, role) {
				return Model{}, conflict("role_bound", fmt.Sprintf("the model is bound to %s; bind another model first", role))
			}
		}
		m.Roles = in.Roles
	}
	if in.Adapters != nil {
		m.Adapters = in.Adapters
	}
	if in.Manual != nil {
		m.Manual = *in.Manual
	}
	if err := s.checkModel(ms.conn, m); err != nil {
		return Model{}, err
	}
	if _, err := updateModel(ctx, s.store.Queries(), m); err != nil {
		return Model{}, err
	}
	if err := s.reload(ctx, true); err != nil {
		return Model{}, err
	}
	return s.Model(id)
}

// checkModel validates the roles, adapters and manual profile of m against its connection's preset.
func (s *Service) checkModel(cs *connSnap, m modelRow) error {
	return validateModel(s.catalog, cs.preset, m)
}

// validateModel is checkModel without a service: the administration and ParseBootstrap share it.
func validateModel(cat *catalog.Catalog, preset catalog.Preset, m modelRow) error {
	if len(m.Roles) == 0 {
		return invalid("invalid_roles", "a model needs at least one role")
	}
	seen := map[Role]bool{}
	for _, r := range m.Roles {
		if _, err := ParseRole(string(r)); err != nil || seen[r] {
			return invalid("invalid_roles", fmt.Sprintf("role %q is unknown or given twice", r))
		}
		seen[r] = true
	}
	for r, a := range m.Adapters {
		if _, err := ParseRole(string(r)); err != nil || !catalog.AdapterServes(a, string(r)) {
			return invalid("invalid_adapter", fmt.Sprintf("adapter %q cannot serve %s", a, r))
		}
	}
	chatAdapter := effectiveAdapter(preset, m.Adapters, RoleChat)
	for _, r := range m.Roles {
		a := effectiveAdapter(preset, m.Adapters, r)
		switch {
		case a == "":
			return invalid("role_not_served", fmt.Sprintf("preset %s does not serve %s; choose an adapter for it", preset.ID, r))
		case !catalog.AdapterServes(a, string(r)):
			return invalid("invalid_adapter", fmt.Sprintf("adapter %q cannot serve %s", a, r))
		case (a == catalog.AdapterRerankLLM || a == catalog.AdapterASRChat) && !catalog.AdapterServes(chatAdapter, "chat"):
			return invalid("invalid_adapter", fmt.Sprintf("adapter %s works through chat, and the model has no chat adapter", a))
		}
	}
	return validateManual(cat, m)
}

// validateManual: the manual profile follows the catalog's rules, and an output dimension lies
// between the minimum and the native dimension when they are known.
func validateManual(cat *catalog.Catalog, m modelRow) error {
	if err := m.Manual.Validate(); err != nil {
		return invalid("invalid_profile", err.Error())
	}
	e := m.Manual.Embed
	if e == nil || e.OutputDimension == nil {
		return nil
	}
	var family catalog.Profile
	if f, ok := cat.Match(m.Name); ok {
		family = f.Profile
	}
	p, _ := catalog.Overlay(
		catalog.Layer{Source: catalog.SourceCatalog, Profile: family},
		catalog.Layer{Source: catalog.SourceDiscovery, Profile: m.Discovered},
		catalog.Layer{Source: catalog.SourceProbe, Profile: m.Probed},
		catalog.Layer{Source: catalog.SourceManual, Profile: m.Manual},
	)
	out := *e.OutputDimension
	if pe := p.Embed; pe != nil {
		if pe.Dimension != nil && out > *pe.Dimension {
			return invalid("invalid_profile", fmt.Sprintf("embed.output_dimension %d is larger than the native dimension %d", out, *pe.Dimension))
		}
		if pe.MinDimension != nil && out < *pe.MinDimension {
			return invalid("invalid_profile", fmt.Sprintf("embed.output_dimension %d is below the model's minimum %d", out, *pe.MinDimension))
		}
	}
	return nil
}

// DeleteModel deletes a model that no role is bound to.
func (s *Service) DeleteModel(ctx context.Context, id uuid.UUID) error {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	q := s.store.Queries()
	if n, err := q.CountAIRolesForModel(ctx, id); err != nil {
		return err
	} else if n > 0 {
		return conflict("model_in_use", "the model is bound to a role; bind another model first")
	}
	n, err := q.DeleteAIModel(ctx, id)
	if foreignKeyViolation(err) {
		return conflict("model_in_use", "the model is bound to a role; bind another model first")
	}
	if err != nil {
		return err
	}
	if n == 0 {
		return notFound("model")
	}
	return s.reload(ctx, true)
}

// DiscoverModels lists what the connection offers, with the catalog family of each name.
func (s *Service) DiscoverModels(ctx context.Context, connection uuid.UUID) ([]Discovered, error) {
	sn := s.snap.Load()
	cs := sn.connByID[connection]
	if cs == nil {
		return nil, notFound("connection")
	}
	if cs.preset.Discovery == catalog.DiscoveryNone {
		return nil, invalid("discovery_unsupported", fmt.Sprintf("preset %s has no model listing; add the model by name", cs.preset.ID))
	}
	ep := s.adminEndpoint(cs)
	defer ep.Client.CloseIdleConnections()
	d, err := s.protocols.Discoverer(cs.preset.Discovery, ep)
	if err != nil {
		return nil, apperr.Wrap(apperr.Unavailable, "discovery_failed", "the connection cannot list its models", err)
	}
	dctx, cancel := context.WithTimeout(ctx, discoverTimeout)
	defer cancel()
	listed, err := d.Models(dctx)
	if err != nil {
		return nil, apperr.Wrap(apperr.Unavailable, "discovery_failed", "the provider did not list its models", err)
	}
	registered := map[string]bool{}
	for _, m := range sn.models {
		if m.row.ConnectionID == connection {
			registered[m.row.Name] = true
		}
	}
	out := make([]Discovered, 0, len(listed))
	for _, dm := range listed {
		d := Discovered{Name: dm.Name, Roles: dm.Roles, Registered: registered[dm.Name]}
		var family catalog.Profile
		if f, ok := s.catalog.Match(dm.Name); ok {
			d.Family, family = f.Name, f.Profile
			if len(d.Roles) == 0 {
				for _, r := range f.Roles {
					d.Roles = append(d.Roles, Role(r))
				}
			}
		}
		d.Profile, _ = catalog.Overlay(catalog.Layer{Source: catalog.SourceCatalog, Profile: family},
			catalog.Layer{Source: catalog.SourceDiscovery, Profile: dm.Profile})
		out = append(out, d)
	}
	return out, nil
}

// Settings returns the AI settings and what they make of query understanding now.
func (s *Service) Settings() Settings {
	sn := s.snap.Load()
	return Settings{QueryUnderstanding: sn.quMode, Effective: sn.quEffective}
}

// SetQueryUnderstanding stores auto, on or off.
func (s *Service) SetQueryUnderstanding(ctx context.Context, mode string) (Settings, error) {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	if mode != "auto" && mode != "on" && mode != "off" {
		return Settings{}, invalid("invalid_setting", "query_understanding must be auto, on or off")
	}
	raw, _ := json.Marshal(mode)
	if err := s.store.Queries().UpsertAISetting(ctx, db.UpsertAISettingParams{Key: settingQueryUnderstanding, Value: raw}); err != nil {
		return Settings{}, err
	}
	if err := s.reload(ctx, true); err != nil {
		return Settings{}, err
	}
	return s.Settings(), nil
}
