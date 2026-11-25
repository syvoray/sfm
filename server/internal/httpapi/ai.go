// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package httpapi

import (
	"context"
	"time"

	"github.com/syvoray/sfm/server/internal/ai"
	"github.com/syvoray/sfm/server/internal/apperr"
	"github.com/syvoray/sfm/server/internal/auth"
	"github.com/syvoray/sfm/server/internal/httpapi/gen"
)

// AI serves /v1/ai/status (any authenticated user) and /v1/admin/ai/* (admins). It is embedded in API.
// The service's errors (*apperr.Error) go back as they are.
type AI struct{ Svc *ai.Service }

// admin authorises an administrator and checks that the server has an AI layer.
func (a AI) admin(ctx context.Context) error {
	if _, err := auth.RequireAdmin(ctx); err != nil {
		return err
	}
	return a.available()
}

func (a AI) available() error {
	if a.Svc == nil {
		return apperr.New(apperr.Unavailable, "ai_unavailable", "the AI layer is not available")
	}
	return nil
}

// GetAiStatus is GET /v1/ai/status.
func (a AI) GetAiStatus(ctx context.Context, _ gen.GetAiStatusRequestObject) (gen.GetAiStatusResponseObject, error) {
	if _, err := auth.Require(ctx); err != nil {
		return nil, err
	}
	if err := a.available(); err != nil {
		return nil, err
	}
	return gen.GetAiStatus200JSONResponse(aiStatus(a.Svc.StatusPayload())), nil
}

// ListAiPresets is GET /v1/admin/ai/presets.
func (a AI) ListAiPresets(ctx context.Context, _ gen.ListAiPresetsRequestObject) (gen.ListAiPresetsResponseObject, error) {
	if err := a.admin(ctx); err != nil {
		return nil, err
	}
	presets := a.Svc.Presets()
	out := gen.ListAiPresets200JSONResponse{Items: make([]gen.AiPreset, 0, len(presets))}
	for _, p := range presets {
		out.Items = append(out.Items, aiPreset(p))
	}
	return out, nil
}

// ListAiConnections is GET /v1/admin/ai/connections.
func (a AI) ListAiConnections(ctx context.Context, _ gen.ListAiConnectionsRequestObject) (gen.ListAiConnectionsResponseObject, error) {
	if err := a.admin(ctx); err != nil {
		return nil, err
	}
	conns := a.Svc.Connections()
	out := gen.ListAiConnections200JSONResponse{Items: make([]gen.AiConnection, 0, len(conns))}
	for _, c := range conns {
		v, err := aiConnection(c)
		if err != nil {
			return nil, err
		}
		out.Items = append(out.Items, v)
	}
	return out, nil
}

// CreateAiConnection is POST /v1/admin/ai/connections.
func (a AI) CreateAiConnection(ctx context.Context, req gen.CreateAiConnectionRequestObject) (gen.CreateAiConnectionResponseObject, error) {
	if err := a.admin(ctx); err != nil {
		return nil, err
	}
	if req.Body == nil {
		return nil, missingBody()
	}
	b := req.Body
	in, err := connectionInput(b.Preset, &b.Name, b.BaseUrl, b.ApiKey, b.ExtraHeaders, b.Options, b.MaxConcurrency,
		b.RequestsPerMinute, b.Budgets, b.Enabled, b.ConfirmExternal)
	if err != nil {
		return nil, err
	}
	c, err := a.Svc.CreateConnection(ctx, in)
	if err != nil {
		return nil, err
	}
	v, err := aiConnection(c)
	if err != nil {
		return nil, err
	}
	return gen.CreateAiConnection201JSONResponse(v), nil
}

// GetAiConnection is GET /v1/admin/ai/connections/{connection_id}.
func (a AI) GetAiConnection(ctx context.Context, req gen.GetAiConnectionRequestObject) (gen.GetAiConnectionResponseObject, error) {
	if err := a.admin(ctx); err != nil {
		return nil, err
	}
	c, err := a.Svc.Connection(req.ConnectionId)
	if err != nil {
		return nil, err
	}
	v, err := aiConnection(c)
	if err != nil {
		return nil, err
	}
	return gen.GetAiConnection200JSONResponse(v), nil
}

// UpdateAiConnection is PATCH /v1/admin/ai/connections/{connection_id}.
func (a AI) UpdateAiConnection(ctx context.Context, req gen.UpdateAiConnectionRequestObject) (gen.UpdateAiConnectionResponseObject, error) {
	if err := a.admin(ctx); err != nil {
		return nil, err
	}
	if req.Body == nil {
		return nil, missingBody()
	}
	b := req.Body
	in, err := connectionInput("", b.Name, b.BaseUrl, b.ApiKey, b.ExtraHeaders, b.Options, b.MaxConcurrency,
		b.RequestsPerMinute, b.Budgets, b.Enabled, b.ConfirmExternal)
	if err != nil {
		return nil, err
	}
	c, err := a.Svc.UpdateConnection(ctx, req.ConnectionId, in)
	if err != nil {
		return nil, err
	}
	v, err := aiConnection(c)
	if err != nil {
		return nil, err
	}
	return gen.UpdateAiConnection200JSONResponse(v), nil
}

// DeleteAiConnection is DELETE /v1/admin/ai/connections/{connection_id}.
func (a AI) DeleteAiConnection(ctx context.Context, req gen.DeleteAiConnectionRequestObject) (gen.DeleteAiConnectionResponseObject, error) {
	if err := a.admin(ctx); err != nil {
		return nil, err
	}
	if err := a.Svc.DeleteConnection(ctx, req.ConnectionId); err != nil {
		return nil, err
	}
	return gen.DeleteAiConnection204Response{}, nil
}

// DiscoverAiModels is POST /v1/admin/ai/connections/{connection_id}/discover.
func (a AI) DiscoverAiModels(ctx context.Context, req gen.DiscoverAiModelsRequestObject) (gen.DiscoverAiModelsResponseObject, error) {
	if err := a.admin(ctx); err != nil {
		return nil, err
	}
	found, err := a.Svc.DiscoverModels(ctx, req.ConnectionId)
	if err != nil {
		return nil, err
	}
	out := gen.DiscoverAiModels200JSONResponse{Items: make([]gen.AiDiscoveredModel, 0, len(found))}
	for _, d := range found {
		v, err := aiDiscovered(d)
		if err != nil {
			return nil, err
		}
		out.Items = append(out.Items, v)
	}
	return out, nil
}

// ListAiModels is GET /v1/admin/ai/models.
func (a AI) ListAiModels(ctx context.Context, req gen.ListAiModelsRequestObject) (gen.ListAiModelsResponseObject, error) {
	if err := a.admin(ctx); err != nil {
		return nil, err
	}
	models := a.Svc.Models(req.Params.ConnectionId)
	out := gen.ListAiModels200JSONResponse{Items: make([]gen.AiModel, 0, len(models))}
	for _, m := range models {
		v, err := aiModel(m)
		if err != nil {
			return nil, err
		}
		out.Items = append(out.Items, v)
	}
	return out, nil
}

// CreateAiModel is POST /v1/admin/ai/models.
func (a AI) CreateAiModel(ctx context.Context, req gen.CreateAiModelRequestObject) (gen.CreateAiModelResponseObject, error) {
	if err := a.admin(ctx); err != nil {
		return nil, err
	}
	if req.Body == nil {
		return nil, missingBody()
	}
	in, err := modelCreateInput(*req.Body)
	if err != nil {
		return nil, err
	}
	m, err := a.Svc.CreateModel(ctx, in)
	if err != nil {
		return nil, err
	}
	v, err := aiModel(m)
	if err != nil {
		return nil, err
	}
	return gen.CreateAiModel201JSONResponse(v), nil
}

// UpdateAiModel is PATCH /v1/admin/ai/models/{model_id}.
func (a AI) UpdateAiModel(ctx context.Context, req gen.UpdateAiModelRequestObject) (gen.UpdateAiModelResponseObject, error) {
	if err := a.admin(ctx); err != nil {
		return nil, err
	}
	if req.Body == nil {
		return nil, missingBody()
	}
	in, err := modelUpdateInput(*req.Body)
	if err != nil {
		return nil, err
	}
	m, err := a.Svc.UpdateModel(ctx, req.ModelId, in)
	if err != nil {
		return nil, err
	}
	v, err := aiModel(m)
	if err != nil {
		return nil, err
	}
	return gen.UpdateAiModel200JSONResponse(v), nil
}

// DeleteAiModel is DELETE /v1/admin/ai/models/{model_id}.
func (a AI) DeleteAiModel(ctx context.Context, req gen.DeleteAiModelRequestObject) (gen.DeleteAiModelResponseObject, error) {
	if err := a.admin(ctx); err != nil {
		return nil, err
	}
	if err := a.Svc.DeleteModel(ctx, req.ModelId); err != nil {
		return nil, err
	}
	return gen.DeleteAiModel204Response{}, nil
}

// ProbeAiModel is POST /v1/admin/ai/models/{model_id}/probe.
func (a AI) ProbeAiModel(ctx context.Context, req gen.ProbeAiModelRequestObject) (gen.ProbeAiModelResponseObject, error) {
	if err := a.admin(ctx); err != nil {
		return nil, err
	}
	if req.Body == nil {
		return nil, missingBody()
	}
	// The test runs to its end and is stored even if the request ends meanwhile (a proxy's timeout):
	// its own timeouts bound it, and the next Bind takes the result.
	p, err := a.Svc.Probe(context.WithoutCancel(ctx), req.ModelId, ai.Role(req.Body.Role))
	if err != nil {
		return nil, err
	}
	return gen.ProbeAiModel200JSONResponse(aiProbe(p)), nil
}

// ListAiRoles is GET /v1/admin/ai/roles.
func (a AI) ListAiRoles(ctx context.Context, _ gen.ListAiRolesRequestObject) (gen.ListAiRolesResponseObject, error) {
	if err := a.admin(ctx); err != nil {
		return nil, err
	}
	bindings := a.Svc.Bindings()
	out := gen.ListAiRoles200JSONResponse{Items: make([]gen.AiRoleBinding, 0, len(bindings))}
	for _, b := range bindings {
		v, err := aiBinding(b)
		if err != nil {
			return nil, err
		}
		out.Items = append(out.Items, v)
	}
	return out, nil
}

// BindAiRole is PUT /v1/admin/ai/roles/{role}.
func (a AI) BindAiRole(ctx context.Context, req gen.BindAiRoleRequestObject) (gen.BindAiRoleResponseObject, error) {
	if err := a.admin(ctx); err != nil {
		return nil, err
	}
	if req.Body == nil {
		return nil, missingBody()
	}
	in, err := bindInput(*req.Body)
	if err != nil {
		return nil, err
	}
	b, err := a.Svc.Bind(ctx, ai.Role(req.Role), in)
	if err != nil {
		return nil, err
	}
	v, err := aiBinding(b)
	if err != nil {
		return nil, err
	}
	return gen.BindAiRole200JSONResponse(v), nil
}

// UnbindAiRole is DELETE /v1/admin/ai/roles/{role}.
func (a AI) UnbindAiRole(ctx context.Context, req gen.UnbindAiRoleRequestObject) (gen.UnbindAiRoleResponseObject, error) {
	if err := a.admin(ctx); err != nil {
		return nil, err
	}
	if err := a.Svc.Unbind(ctx, ai.Role(req.Role)); err != nil {
		return nil, err
	}
	return gen.UnbindAiRole204Response{}, nil
}

// PreviewAiRole is POST /v1/admin/ai/roles/{role}/preview.
func (a AI) PreviewAiRole(ctx context.Context, req gen.PreviewAiRoleRequestObject) (gen.PreviewAiRoleResponseObject, error) {
	if err := a.admin(ctx); err != nil {
		return nil, err
	}
	if req.Body == nil {
		return nil, missingBody()
	}
	p, err := a.Svc.Preview(ctx, ai.Role(req.Role), req.Body.ModelId)
	if err != nil {
		return nil, err
	}
	return gen.PreviewAiRole200JSONResponse(aiPreview(p)), nil
}

// GetAiUsage is GET /v1/admin/ai/usage: without to, today (UTC); without from, 29 days before to.
func (a AI) GetAiUsage(ctx context.Context, req gen.GetAiUsageRequestObject) (gen.GetAiUsageResponseObject, error) {
	if err := a.admin(ctx); err != nil {
		return nil, err
	}
	from, to := usageRange(req.Params, time.Now())
	rows, budgets, err := a.Svc.Usage(ctx, from, to)
	if err != nil {
		return nil, err
	}
	out := gen.GetAiUsage200JSONResponse{Items: make([]gen.AiUsage, 0, len(rows)), Budgets: make([]gen.AiBudgetState, 0, len(budgets))}
	for _, r := range rows {
		out.Items = append(out.Items, aiUsage(r))
	}
	for _, b := range budgets {
		out.Budgets = append(out.Budgets, aiBudgetState(b))
	}
	return out, nil
}

// GetAiSettings is GET /v1/admin/ai/settings.
func (a AI) GetAiSettings(ctx context.Context, _ gen.GetAiSettingsRequestObject) (gen.GetAiSettingsResponseObject, error) {
	if err := a.admin(ctx); err != nil {
		return nil, err
	}
	return gen.GetAiSettings200JSONResponse(aiSettings(a.Svc.Settings())), nil
}

// UpdateAiSettings is PUT /v1/admin/ai/settings.
func (a AI) UpdateAiSettings(ctx context.Context, req gen.UpdateAiSettingsRequestObject) (gen.UpdateAiSettingsResponseObject, error) {
	if err := a.admin(ctx); err != nil {
		return nil, err
	}
	if req.Body == nil {
		return nil, missingBody()
	}
	s, err := a.Svc.SetQueryUnderstanding(ctx, string(req.Body.QueryUnderstanding))
	if err != nil {
		return nil, err
	}
	return gen.UpdateAiSettings200JSONResponse(aiSettings(s)), nil
}
