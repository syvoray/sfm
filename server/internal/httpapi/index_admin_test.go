// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package httpapi_test

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/syvoray/sfm/server/internal/apperr"
	"github.com/syvoray/sfm/server/internal/httpapi"
	"github.com/syvoray/sfm/server/internal/httpapi/gen"
	"github.com/syvoray/sfm/server/internal/index"
)

type fakeIndexAdmin struct {
	status    index.Status
	requested []index.ReindexOptions
	err       error
}

func (f *fakeIndexAdmin) Status(context.Context) (index.Status, error) { return f.status, nil }
func (f *fakeIndexAdmin) RequestReindex(_ context.Context, o index.ReindexOptions) error {
	if f.err != nil {
		return f.err
	}
	f.requested = append(f.requested, o)
	return nil
}

func TestIndexAdminRoutes(t *testing.T) {
	created := time.Date(2026, 11, 22, 10, 0, 0, 0, time.UTC)
	fake := &fakeIndexAdmin{status: index.Status{State: "backfilling", Coverage: 0.5,
		Targets: []index.TargetStatus{
			{Target: index.Target{ID: uuid.New(), State: index.StateActive, Fingerprint: "ab12", Quantization: "scalar",
				Model: index.Model{ID: uuid.New(), Family: "fake-embed", Dimension: 64}, PointsTotal: 4, PointsDense: 2,
				Filled: true, CreatedAt: created, ActivatedAt: created}, Coverage: 0.5, CursorLag: 3},
			{Target: index.Target{ID: uuid.New(), State: index.StateBuilding, Fingerprint: "cd34", Quantization: "binary",
				CreatedAt: created, ActivatedAt: created}},
		},
		Estimate: index.Estimate{Points: 4, Tokens: 40, Calls: 1}}}
	e := newTestEnv(t, func(d *httpapi.Deps) { d.Index = fake })
	admin := e.setup()

	st := decode[gen.IndexStatus](t, e.checked("GET", "/v1/admin/index", admin.AccessToken, nil), http.StatusOK)
	if st.State != "backfilling" || st.Coverage != 0.5 || st.ReindexRequired != nil || st.Estimate.Calls != 1 || len(st.Targets) != 2 {
		t.Fatalf("status = %+v", st)
	}
	active, building := st.Targets[0], st.Targets[1]
	if active.EmbedModel == nil || *active.EmbedModel != "fake-embed" || active.Dimension != 64 || active.DensePoints != 2 ||
		active.CursorLag != 3 || active.ActivatedAt == nil || !active.Filled {
		t.Errorf("active target = %+v", active)
	}
	if building.EmbedModel != nil || building.ActivatedAt != nil || building.Quantization != "binary" {
		t.Errorf("sparse-only building target = %+v", building)
	}

	decode[gen.IndexStatus](t, e.checked("POST", "/v1/admin/index/reindex", admin.AccessToken, map[string]any{"quantization": "binary"}), http.StatusAccepted)
	decode[gen.IndexStatus](t, e.checked("POST", "/v1/admin/index/reindex", admin.AccessToken, nil), http.StatusAccepted)
	if len(fake.requested) != 2 || fake.requested[0].Quantization != "binary" || fake.requested[1].Quantization != "" {
		t.Errorf("requests = %+v", fake.requested)
	}
	if rec := e.checked("POST", "/v1/admin/index/reindex", admin.AccessToken, map[string]any{"quantization": "fp4"}); rec.Code != http.StatusUnprocessableEntity {
		t.Errorf("unknown quantization: %d %s", rec.Code, rec.Body)
	}
	fake.err = apperr.New(apperr.Conflict, "reindex_running", "a reindex is already running")
	if rec := e.checked("POST", "/v1/admin/index/reindex", admin.AccessToken, nil); rec.Code != http.StatusConflict {
		t.Errorf("while building: %d %s", rec.Code, rec.Body)
	}
	user := e.addUser(admin.AccessToken, "ana@example.com")
	if rec := e.checked("GET", "/v1/admin/index", user.AccessToken, nil); rec.Code != http.StatusForbidden {
		t.Errorf("a plain user: %d", rec.Code)
	}
}
