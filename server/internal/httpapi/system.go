// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package httpapi

import (
	"context"
	"log/slog"
	"net/http"

	"github.com/google/uuid"

	"github.com/syvoray/sfm/server/internal/buildinfo"
	"github.com/syvoray/sfm/server/internal/httpapi/gen"
)

// System serves /healthz, /readyz and /v1/server-info.
type System struct {
	log        *slog.Logger
	ready      ReadyChecker
	instanceID uuid.UUID
	features   []string
	limits     map[string]int64
}

func (s System) GetHealthz(context.Context, gen.GetHealthzRequestObject) (gen.GetHealthzResponseObject, error) {
	// Enum values are converted, never cited: oapi-codegen renames a constant once another enum
	// shares its value (the index status brought "ready").
	return gen.GetHealthz200JSONResponse{Status: gen.HealthStatus("ok")}, nil
}

func (s System) GetReadyz(ctx context.Context, _ gen.GetReadyzRequestObject) (gen.GetReadyzResponseObject, error) {
	if err := s.ready.Ready(ctx); err != nil {
		// The driver error stays in the log; the response never carries it.
		s.log.WarnContext(ctx, "not ready", slog.String("error", err.Error()))
		problem := NewProblem(ctx, http.StatusServiceUnavailable, CodeNotReady, "database unavailable")
		return gen.GetReadyz503ApplicationProblemPlusJSONResponse{
			ProblemApplicationProblemPlusJSONResponse: gen.ProblemApplicationProblemPlusJSONResponse(problem),
		}, nil
	}
	return gen.GetReadyz200JSONResponse{Status: gen.HealthStatus("ready")}, nil
}

func (s System) GetServerInfo(context.Context, gen.GetServerInfoRequestObject) (gen.GetServerInfoResponseObject, error) {
	return gen.GetServerInfo200JSONResponse{
		Name:             buildinfo.Name,
		Version:          buildinfo.Version,
		Commit:           buildinfo.Commit,
		ApiVersion:       gen.V1,
		InstanceId:       s.instanceID,
		MinClientVersion: buildinfo.MinClientVersion,
		Features:         append([]string{}, s.features...),
		Limits:           copyLimits(s.limits),
	}, nil
}

// copyLimits returns a copy of limits; nil gives an empty map, which encodes as {}.
func copyLimits(limits map[string]int64) map[string]int64 {
	out := make(map[string]int64, len(limits))
	for k, v := range limits {
		out[k] = v
	}
	return out
}
