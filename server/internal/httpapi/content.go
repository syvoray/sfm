// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package httpapi

import (
	"errors"
	"fmt"
	"mime"
	"net/http"
	"strconv"

	"github.com/google/uuid"

	"github.com/syvoray/sfm/server/internal/apperr"
	"github.com/syvoray/sfm/server/internal/blob"
)

// contentHandler serves GET and HEAD /v1/files/{id}/content (a raw route: the generated
// server does not know it). NewHandler registers it on the mux with the pattern
// "GET /v1/files/{id}/content", which also answers HEAD.
func contentHandler(d Deps) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx := r.Context()
		nodeID, err := uuid.Parse(r.PathValue("id"))
		if err != nil {
			WriteProblem(w, r, http.StatusBadRequest, CodeBadRequest, "the file id is not a UUID")
			return
		}
		p, tokenVersion, err := d.Content.CallerForContent(r, nodeID)
		if err != nil {
			WriteError(w, r, err)
			return
		}
		f, err := d.Files.File(ctx, p, nodeID)
		if err != nil {
			WriteError(w, r, err)
			return
		}
		versionID := f.VersionID
		if s := r.URL.Query().Get("version"); s != "" {
			asked, err := uuid.Parse(s)
			if err != nil {
				WriteError(w, r, apperr.New(apperr.Invalid, "invalid_version", "version must be a version id"))
				return
			}
			// A t token opens the version it was issued for, and only that one.
			if tokenVersion != uuid.Nil && asked != tokenVersion {
				WriteError(w, r, versionNotFound())
				return
			}
			versionID = asked
		} else if tokenVersion != uuid.Nil {
			versionID = tokenVersion
		}
		// An unknown id is version_not_found already; so is a version of another file, which is
		// also what a t token whose id is not a version of this file gets.
		v, err := d.Files.Version(ctx, versionID)
		if err == nil && v.NodeID != nodeID {
			err = versionNotFound()
		}
		if err != nil {
			WriteError(w, r, err)
			return
		}
		content, err := d.Blobs.Open(ctx, v.BlobSHA256)
		if err != nil {
			if errors.Is(err, blob.ErrNotFound) {
				err = fmt.Errorf("content of version %s is missing from the blob store: %w", v.ID, err) // data loss
			}
			WriteError(w, r, err)
			return
		}
		defer func() { _ = content.Close() }()

		h := w.Header()
		contentType := v.MIME
		if contentType == "" {
			contentType = "application/octet-stream"
		}
		h.Set("Content-Type", contentType)
		h.Set("ETag", `"`+v.BlobSHA256+`"`)
		h.Set("Cache-Control", "private, no-cache")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Content-Security-Policy", "sandbox")
		disposition := "inline"
		if download, _ := strconv.ParseBool(r.URL.Query().Get("download")); download {
			disposition = "attachment"
		}
		if value := mime.FormatMediaType(disposition, map[string]string{"filename": f.Name}); value != "" {
			disposition = value
		}
		h.Set("Content-Disposition", disposition)
		// ServeContent answers Range (206, 416, multipart/byteranges), If-Range, If-None-Match and HEAD.
		http.ServeContent(w, r, "", v.CreatedAt, content)
	})
}

func versionNotFound() error {
	return apperr.New(apperr.NotFound, "version_not_found", "no such version of this file")
}
