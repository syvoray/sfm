// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package ai

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"go.yaml.in/yaml/v4"

	"github.com/syvoray/sfm/server/internal/ai/catalog"
	"github.com/syvoray/sfm/server/internal/ai/netguard"
	"github.com/syvoray/sfm/server/internal/apperr"
	"github.com/syvoray/sfm/server/internal/store/db"
)

// BootstrapFile is the format of SFM_AI_BOOTSTRAP_FILE, documented in docs/ai/bootstrap.md.
type BootstrapFile struct {
	Version     int                         `yaml:"version"` // 1
	Connections []BootstrapConnection       `yaml:"connections"`
	Roles       map[string]BootstrapBinding `yaml:"roles"`
	Settings    *BootstrapSettings          `yaml:"settings"`
}

// BootstrapConnection is one connection of the file and its models.
type BootstrapConnection struct {
	Name              string            `yaml:"name"`
	Preset            string            `yaml:"preset"`
	BaseURL           string            `yaml:"base_url"` // "" = the preset's
	APIKey            string            `yaml:"api_key"`
	ExtraHeaders      map[string]string `yaml:"extra_headers"`
	Options           map[string]any    `yaml:"options"`
	MaxConcurrency    *int              `yaml:"max_concurrency"`
	RequestsPerMinute *int              `yaml:"requests_per_minute"`
	Budgets           map[string]any    `yaml:"budgets"` // role -> {mode, limit}, as in the API
	Enabled           *bool             `yaml:"enabled"`
	ConfirmExternal   bool              `yaml:"confirm_external"`
	Models            []BootstrapModel  `yaml:"models"`
}

// BootstrapModel is one model of a connection of the file.
type BootstrapModel struct {
	Name          string            `yaml:"name"`
	Roles         []string          `yaml:"roles"`
	Adapters      map[string]string `yaml:"adapters"`
	ManualProfile map[string]any    `yaml:"manual_profile"` // as manual_profile in the API
}

// BootstrapBinding binds a role to a model declared in the file.
type BootstrapBinding struct {
	Connection  string         `yaml:"connection"`
	Model       string         `yaml:"model"`
	Concurrency *int           `yaml:"concurrency"`
	Uses        map[string]any `yaml:"uses"` // use -> {reasoning, temperature, max_output_tokens, timeout_ms}
}

// BootstrapSettings are the AI settings of the file.
type BootstrapSettings struct {
	QueryUnderstanding string `yaml:"query_understanding"` // auto | on | off
}

// bootstrapVersion is the only version of the format.
const bootstrapVersion = 1

var (
	envRef = regexp.MustCompile(`\$\{([A-Z_][A-Z0-9_]*)\}`)
	// yamlQuote is the start of a value a YAML type error quotes; it can be the start of a key.
	yamlQuote = regexp.MustCompile(" ?`[^`]*`")
)

// The field of a connection or a model each administration error is about.
var (
	connectionFields = map[string]string{
		"invalid_name": "name", "name_conflict": "name", "invalid_base_url": "base_url", "unresolvable_host": "base_url",
		"external_denied": "base_url", "invalid_header": "extra_headers", "invalid_options": "options",
		"invalid_budget": "budgets", "budget_required": "budgets",
	}
	modelFields = map[string]string{
		"invalid_roles": "roles", "role_not_served": "roles", "invalid_adapter": "adapters", "invalid_profile": "manual_profile",
	}
)

// bootstrapError is a problem of the file at field; it never quotes a value of the file.
func bootstrapError(field, format string, args ...any) error {
	return fmt.Errorf("ai: bootstrap file: %s: %s", field, fmt.Sprintf(format, args...))
}

// fieldError rewrites an administration error as a problem of the file at at.field.
func fieldError(at string, fields map[string]string, err error) error {
	var ae *apperr.Error
	if !errors.As(err, &ae) {
		return fmt.Errorf("ai: bootstrap file: %s: %w", at, err)
	}
	if f := fields[ae.Code]; f != "" {
		at += "." + f
	}
	return bootstrapError(at, "%s", ae.Detail)
}

// ParseBootstrap reads and checks a bootstrap file without the database or the network. The error
// names the field (connections[1].models[0].roles, roles.chat.model) and never repeats a value.
// ${NAME} is replaced with getenv(NAME) in base_url, api_key and the values of extra_headers, and
// nowhere else; an unset or empty variable is an error that names it. Everything else is checked by
// the rules of the administration (Tasks 15 and 18). cat nil is catalog.Default().
func ParseBootstrap(data []byte, getenv func(string) string, cat *catalog.Catalog) (*BootstrapFile, error) {
	if getenv == nil {
		getenv = os.Getenv
	}
	if cat == nil {
		cat = catalog.Default()
	}
	var f BootstrapFile
	if err := yaml.Load(data, &f, yaml.WithKnownFields()); err != nil {
		return nil, fmt.Errorf("ai: bootstrap file: %s", yamlQuote.ReplaceAllString(err.Error(), ""))
	}
	if f.Version != bootstrapVersion {
		return nil, bootstrapError("version", "must be %d", bootstrapVersion)
	}
	conns := map[string]int{} // folded name -> index
	for i := range f.Connections {
		if err := f.Connections[i].check(i, getenv, cat, conns); err != nil {
			return nil, err
		}
	}
	for _, key := range slices.Sorted(maps.Keys(f.Roles)) {
		if err := f.checkBinding(key, conns); err != nil {
			return nil, err
		}
	}
	if f.Settings != nil {
		switch f.Settings.QueryUnderstanding {
		case "", "auto", "on", "off":
		default:
			return nil, bootstrapError("settings.query_understanding", "must be auto, on or off")
		}
	}
	return &f, nil
}

// expandEnv replaces each ${NAME} of value with getenv(NAME).
func expandEnv(field, value string, getenv func(string) string) (string, error) {
	var missing string
	out := envRef.ReplaceAllStringFunc(value, func(ref string) string {
		name := envRef.FindStringSubmatch(ref)[1]
		v := getenv(name)
		if v == "" && missing == "" {
			missing = name
		}
		return v
	})
	if missing != "" {
		return "", bootstrapError(field, "the environment variable %s is unset or empty", missing)
	}
	return out, nil
}

// strictJSON decodes v, a value read from YAML, into dst through JSON, refusing unknown fields.
func strictJSON(v, dst any) error {
	raw, err := json.Marshal(v)
	if err != nil {
		return errors.New("cannot be written as JSON")
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	return dec.Decode(dst)
}

func foldName(name string) string { return strings.ToLower(strings.TrimSpace(name)) }

// check substitutes the environment in c and checks it as the administration would, without the
// network; conns collects the names of the connections.
func (c *BootstrapConnection) check(i int, getenv func(string) string, cat *catalog.Catalog, conns map[string]int) error {
	at := fmt.Sprintf("connections[%d]", i)
	p, ok := cat.Preset(c.Preset)
	if !ok {
		return bootstrapError(at+".preset", "%q is not in the catalog", c.Preset)
	}
	var err error
	if c.BaseURL, err = expandEnv(at+".base_url", c.BaseURL, getenv); err != nil {
		return err
	}
	if c.APIKey, err = expandEnv(at+".api_key", c.APIKey, getenv); err != nil {
		return err
	}
	for _, name := range slices.Sorted(maps.Keys(c.ExtraHeaders)) {
		if c.ExtraHeaders[name], err = expandEnv(at+".extra_headers", c.ExtraHeaders[name], getenv); err != nil {
			return err
		}
	}
	in, err := c.input(at, p)
	if err != nil {
		return err
	}
	if err := checkConnectionInput(p, in, true); err != nil {
		return c.limitsOr(at, err)
	}
	if _, dup := conns[foldName(c.Name)]; dup {
		return bootstrapError(at+".name", "another connection of the file has the same name")
	}
	conns[foldName(c.Name)] = i
	models := map[string]bool{}
	for j := range c.Models {
		if err := c.Models[j].check(fmt.Sprintf("%s.models[%d]", at, j), p, cat, models); err != nil {
			return err
		}
	}
	return nil
}

// limitsOr is fieldError, with invalid_limits put on the field that is out of range.
func (c *BootstrapConnection) limitsOr(at string, err error) error {
	var ae *apperr.Error
	if errors.As(err, &ae) && ae.Code == "invalid_limits" {
		if c.RequestsPerMinute != nil && *c.RequestsPerMinute < 0 {
			return bootstrapError(at+".requests_per_minute", "must be at least 0")
		}
		return bootstrapError(at+".max_concurrency", "must be 1 to %d", maxConcurrencyCap)
	}
	return fieldError(at, connectionFields, err)
}

// input is c as an input of the administration; an empty base_url is the preset's.
func (c *BootstrapConnection) input(at string, p catalog.Preset) (ConnectionInput, error) {
	in := ConnectionInput{Name: &c.Name, Preset: p.ID, MaxConcurrency: c.MaxConcurrency,
		RequestsPerMinute: c.RequestsPerMinute, Enabled: c.Enabled, ConfirmExternal: c.ConfirmExternal}
	base := c.BaseURL
	if base == "" {
		base = p.BaseURL
	}
	in.BaseURL = &base
	if c.APIKey != "" {
		key := c.APIKey
		in.APIKey = &key
	}
	if c.ExtraHeaders != nil {
		h := maps.Clone(c.ExtraHeaders)
		in.ExtraHeaders = &h
	}
	if c.Options != nil {
		raw, err := json.Marshal(c.Options)
		if err != nil {
			return ConnectionInput{}, bootstrapError(at+".options", "cannot be written as JSON")
		}
		in.Options = raw
	}
	if c.Budgets != nil {
		if err := strictJSON(c.Budgets, &in.Budgets); err != nil {
			return ConnectionInput{}, bootstrapError(at+".budgets", "%v", err)
		}
		if in.Budgets == nil {
			in.Budgets = Budgets{}
		}
	}
	return in, nil
}

// check checks m by the rules of the administration; names collects the model names of its connection.
func (m *BootstrapModel) check(at string, p catalog.Preset, cat *catalog.Catalog, names map[string]bool) error {
	if !validName(m.Name, maxModelName) {
		return bootstrapError(at+".name", "must hold 1 to %d characters", maxModelName)
	}
	row, err := m.row(at, uuid.Nil)
	if err != nil {
		return err
	}
	if names[row.Name] {
		return bootstrapError(at+".name", "the connection declares that model twice")
	}
	names[row.Name] = true
	if err := validateModel(cat, p, row); err != nil {
		return fieldError(at, modelFields, err)
	}
	return nil
}

// row is m as a row of ai_models of the connection conn.
func (m *BootstrapModel) row(at string, conn uuid.UUID) (modelRow, error) {
	row := modelRow{ID: uuid.Must(uuid.NewV7()), ConnectionID: conn, Name: strings.TrimSpace(m.Name)}
	for _, r := range m.Roles {
		row.Roles = append(row.Roles, Role(r))
	}
	if m.Adapters != nil {
		row.Adapters = map[Role]string{}
		for r, a := range m.Adapters {
			row.Adapters[Role(r)] = a
		}
	}
	if m.ManualProfile != nil {
		if err := strictJSON(m.ManualProfile, &row.Manual); err != nil {
			return modelRow{}, bootstrapError(at+".manual_profile", "%v", err)
		}
	}
	return row, nil
}

// checkBinding: key is a role, connection and model name a model of the file with that role, and the
// concurrency and uses follow the rules of Bind.
func (f *BootstrapFile) checkBinding(key string, conns map[string]int) error {
	at := "roles." + key
	role, err := ParseRole(key)
	if err != nil {
		return bootstrapError(at, "not a role (chat, vision, asr, embed or rerank)")
	}
	b := f.Roles[key]
	i, ok := conns[foldName(b.Connection)]
	if !ok {
		return bootstrapError(at+".connection", "no connection of the file has that name")
	}
	models := f.Connections[i].Models
	j := slices.IndexFunc(models, func(m BootstrapModel) bool { return strings.TrimSpace(m.Name) == strings.TrimSpace(b.Model) })
	if j < 0 {
		return bootstrapError(at+".model", "the connection declares no model of that name")
	}
	if !slices.Contains(models[j].Roles, key) {
		return bootstrapError(at+".model", "the model does not have the %s role", role)
	}
	if c := b.Concurrency; c != nil && (*c < minRoleConcurrency || *c > maxRoleConcurrency) {
		return bootstrapError(at+".concurrency", "must be %d to %d", minRoleConcurrency, maxRoleConcurrency)
	}
	if _, err := b.uses(at, role); err != nil {
		return err
	}
	return nil
}

// uses are the binding's overrides, checked; nil when the file sets none.
func (b BootstrapBinding) uses(at string, role Role) (map[Use]UseSettings, error) {
	if b.Uses == nil {
		return nil, nil
	}
	var uses map[Use]UseSettings
	if err := strictJSON(b.Uses, &uses); err != nil {
		return nil, bootstrapError(at+".uses", "%v", err)
	}
	if err := checkUses(role, uses); err != nil {
		return nil, fieldError(at+".uses", nil, err)
	}
	if uses == nil {
		uses = map[Use]UseSettings{}
	}
	return uses, nil
}

// bootstrapPlan is what a file writes.
type bootstrapPlan struct {
	conns  []connRow
	models []modelRow
	roles  []roleRow
	qu     string // query understanding; "" leaves the setting as it is
}

// Bootstrap applies the file at path once, to an empty AI configuration (spec §15 and §22). It
// returns (false, nil) when path is empty, when a connection already exists or when a file was
// applied before, without reading the file.
//
// After ParseBootstrap it classifies each base_url (a host that does not resolve is an error); an
// external connection needs confirm_external and a budget for every role of its preset, and is
// refused under SFM_AI_EXTERNAL=deny. In one transaction it checks again that no connection exists,
// claims the setting ai.bootstrap ({"applied_at": now}; another process that claimed it first makes
// this one return (false, nil)) and writes the connections, models, bindings and the query
// understanding setting. Bindings run no capability test: the role stays probe_pending until the
// health checker tests it. After the commit each model gets its discovered profile, as in
// CreateModel (a failure is ignored), and the service reloads as a write of its own. An error before
// the commit writes nothing and claims nothing, so the next start tries again.
func (s *Service) Bootstrap(ctx context.Context, path string, getenv func(string) string) (applied bool, err error) {
	if path == "" {
		return false, nil
	}
	if getenv == nil {
		getenv = os.Getenv
	}
	if done, err := bootstrapDone(ctx, s.store.Queries()); err != nil || done {
		return false, err
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return false, fmt.Errorf("ai: bootstrap file: %w", err)
	}
	f, err := ParseBootstrap(data, getenv, s.catalog)
	if err != nil {
		return false, err
	}
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	plan, err := s.planBootstrap(ctx, f)
	if err != nil {
		return false, err
	}
	err = s.store.InTx(ctx, func(_ pgx.Tx, q *db.Queries) error {
		if done, err := bootstrapDone(ctx, q); err != nil || done {
			return err
		}
		claim, err := json.Marshal(map[string]time.Time{"applied_at": s.now().UTC()})
		if err != nil {
			return err
		}
		n, err := q.ClaimAISetting(ctx, db.ClaimAISettingParams{Key: settingBootstrap, Value: claim})
		if err != nil || n == 0 {
			return err // n == 0: another process applied a file first
		}
		for i, c := range plan.conns {
			if plan.conns[i], err = insertConnection(ctx, q, c); err != nil {
				return err
			}
		}
		for _, m := range plan.models {
			if _, err := insertModel(ctx, q, m); err != nil {
				return err
			}
		}
		for _, rr := range plan.roles {
			if err := setRole(ctx, q, rr); err != nil {
				return err
			}
		}
		if plan.qu != "" {
			raw, _ := json.Marshal(plan.qu)
			if err := q.UpsertAISetting(ctx, db.UpsertAISettingParams{Key: settingQueryUnderstanding, Value: raw}); err != nil {
				return err
			}
		}
		applied = true
		return nil
	})
	if err != nil || !applied {
		return false, err
	}
	var wg sync.WaitGroup // every connection at once: a start waits for the slowest, not their sum
	for _, c := range plan.conns {
		cs := s.connSnapshot(c)
		if cs.preset.Discovery == catalog.DiscoveryNone {
			continue
		}
		var models []modelRow
		for _, m := range plan.models {
			if m.ConnectionID == c.ID {
				models = append(models, m)
			}
		}
		wg.Go(func() { s.readDiscovered(ctx, cs, models...) })
	}
	wg.Wait()
	if err := s.reload(ctx, true); err != nil {
		return true, err
	}
	return true, nil
}

// bootstrapDone: a connection exists, or a bootstrap file was applied before.
func bootstrapDone(ctx context.Context, q *db.Queries) (bool, error) {
	n, err := q.CountAIConnections(ctx)
	if err != nil {
		return false, fmt.Errorf("ai: count connections: %w", err)
	}
	if n > 0 {
		return true, nil
	}
	_, err = q.GetSetting(ctx, settingBootstrap)
	switch {
	case err == nil:
		return true, nil
	case errors.Is(err, pgx.ErrNoRows):
		return false, nil
	}
	return false, fmt.Errorf("ai: read setting %s: %w", settingBootstrap, err)
}

// planBootstrap builds the rows of a parsed file: the connections through the administration's
// applyConnection (classification, refusals, sealing), plus the rule that an external connection
// of the file is confirmed in it.
func (s *Service) planBootstrap(ctx context.Context, f *BootstrapFile) (bootstrapPlan, error) {
	var plan bootstrapPlan
	type modelKey struct{ conn, model string }
	ids := map[modelKey]uuid.UUID{}
	for i, c := range f.Connections {
		at := fmt.Sprintf("connections[%d]", i)
		p, _ := s.catalog.Preset(c.Preset) // ParseBootstrap checked it
		in, err := c.input(at, p)
		if err != nil {
			return plan, err
		}
		row := connRow{Connection: Connection{
			ID: uuid.Must(uuid.NewV7()), Preset: p.ID, MaxConcurrency: defaultMaxConcurrent, Enabled: true,
			Budgets: Budgets{}, Options: json.RawMessage("{}"), ExtraHeaderNames: []string{},
		}}
		if err := s.applyConnection(ctx, &row, p, in, true); err != nil {
			return plan, fieldError(at, connectionFields, err)
		}
		if row.Locality == netguard.External && !row.ExternalConfirmed {
			return plan, bootstrapError(at+".confirm_external",
				"the address is outside the local network; set confirm_external: true and a budget for every role of the preset")
		}
		plan.conns = append(plan.conns, row)
		for j, m := range c.Models {
			mr, err := m.row(fmt.Sprintf("%s.models[%d]", at, j), row.ID)
			if err != nil {
				return plan, err
			}
			plan.models = append(plan.models, mr)
			ids[modelKey{foldName(c.Name), mr.Name}] = mr.ID
		}
	}
	current := s.snap.Load().roles
	for _, key := range slices.Sorted(maps.Keys(f.Roles)) {
		b, role := f.Roles[key], Role(key)
		rr := current[role]
		rr.Role = role
		id := ids[modelKey{foldName(b.Connection), strings.TrimSpace(b.Model)}]
		rr.ModelID = &id
		if b.Concurrency != nil {
			rr.Concurrency = *b.Concurrency
		}
		if rr.Concurrency == 0 {
			rr.Concurrency = defaultRoleSlots
		}
		uses, err := b.uses("roles."+key, role)
		if err != nil {
			return plan, err
		}
		if uses != nil {
			rr.Uses = uses
		}
		plan.roles = append(plan.roles, rr)
	}
	if f.Settings != nil {
		plan.qu = f.Settings.QueryUnderstanding
	}
	return plan, nil
}
