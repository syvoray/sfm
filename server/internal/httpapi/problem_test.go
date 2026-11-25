// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package httpapi_test

import (
	"net/http"
	"reflect"
	"testing"

	"github.com/syvoray/sfm/server/internal/httpapi"
)

func TestWriteProblemShape(t *testing.T) {
	h := httpapi.RequestID(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		httpapi.WriteProblem(w, r, http.StatusNotFound, httpapi.CodeNotFound, "no such route")
	}))
	rec := do(h, "GET", "/x", map[string]string{"X-Request-Id": "req-1"})
	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d", rec.Code)
	}
	got := decodeProblem(t, rec)
	want := map[string]any{
		"type": "about:blank", "title": "Not Found", "status": float64(404),
		"code": "not_found", "detail": "no such route", "request_id": "req-1",
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %v\nwant %v", got, want)
	}
}

func TestWriteProblemOmitsEmptyDetail(t *testing.T) {
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		httpapi.WriteProblem(w, r, http.StatusInternalServerError, httpapi.CodeInternal, "")
	})
	got := decodeProblem(t, do(h, "GET", "/x", nil))
	if _, ok := got["detail"]; ok {
		t.Errorf("detail must be omitted when empty: %v", got)
	}
	if _, ok := got["request_id"]; ok {
		t.Errorf("request_id must be omitted when the context has none: %v", got)
	}
}
