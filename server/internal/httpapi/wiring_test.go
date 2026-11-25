// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package httpapi_test

import (
	"net/http"
	"testing"

	"github.com/syvoray/sfm/server/internal/httpapi"
	"github.com/syvoray/sfm/server/internal/thumbs"
	"github.com/syvoray/sfm/server/internal/toolrun"
)

func TestThumbnailAndQueueRoutesAreWired(t *testing.T) {
	th := thumbs.NewStore(t.TempDir(), toolrun.Options{})
	e := newTestEnv(t, func(d *httpapi.Deps) { d.Thumbs = th })
	a := e.setup()
	id := e.putFile(a.User.Id, e.root(a.AccessToken), "photo.jpg", "not a thumbnail yet")
	rec := e.call("GET", "/v1/files/"+id.String()+"/thumbnail", a.AccessToken, nil)
	if rec.Code != http.StatusNotFound || decodeProblem(t, rec)["code"] != "no_thumbnail" {
		t.Errorf("thumbnail route: %d %s", rec.Code, rec.Body)
	}
	if rec := e.call("GET", "/v1/files/"+id.String()+"/thumbnail", "", nil); rec.Code != http.StatusUnauthorized {
		t.Errorf("thumbnail without credentials: %d %s", rec.Code, rec.Body)
	}
	rec = e.checked("GET", "/v1/admin/queue", a.AccessToken, nil)
	if rec.Code != http.StatusServiceUnavailable || decodeProblem(t, rec)["code"] != "queue_unavailable" {
		t.Errorf("queue route without a queue: %d %s", rec.Code, rec.Body)
	}
}

func TestThumbnailRouteNeedsAThumbnailStore(t *testing.T) {
	e := newTestEnv(t)
	a := e.setup()
	id := e.putFile(a.User.Id, e.root(a.AccessToken), "photo.jpg", "x")
	if rec := e.call("GET", "/v1/files/"+id.String()+"/thumbnail", a.AccessToken, nil); rec.Code != http.StatusNotFound ||
		decodeProblem(t, rec)["code"] == "no_thumbnail" {
		t.Errorf("without Deps.Thumbs the route must not exist: %d %s", rec.Code, rec.Body)
	}
}
