// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package httpapi

import (
	"errors"
	"net/http"
	"os"
	"strconv"

	"github.com/google/uuid"

	"github.com/syvoray/sfm/server/internal/apperr"
	"github.com/syvoray/sfm/server/internal/auth"
	"github.com/syvoray/sfm/server/internal/files"
	"github.com/syvoray/sfm/server/internal/thumbs"
)

// NewThumbnailHandler serves GET /v1/files/{id}/thumbnail (tag raw), registered by hand on the mux.
// The caller is the bearer principal or the user of a t token issued for this file; either needs
// read access. A t token shows the thumbnail of the version it was issued for, the bearer that of
// the current version. The pattern "GET ..." also answers HEAD.
func NewThumbnailHandler(fs *files.Service, signer *auth.ContentSigner, th *thumbs.Store) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx := r.Context()
		nodeID, err := uuid.Parse(r.PathValue("id"))
		if err != nil {
			WriteError(w, r, apperr.New(apperr.NotFound, "node_not_found", "no such file or folder"))
			return
		}
		size := thumbs.Small
		if s := r.URL.Query().Get("size"); s != "" {
			n, err := strconv.Atoi(s)
			if err != nil || !thumbs.ValidSize(n) {
				WriteError(w, r, apperr.New(apperr.Invalid, "invalid_size", "size must be 256 or 1024"))
				return
			}
			size = n
		}
		p, tokenVersion, err := signer.CallerForContent(r, nodeID)
		if err != nil {
			WriteError(w, r, err)
			return
		}
		if _, err := fs.Authorize(ctx, p, nodeID, files.AccessRead); err != nil {
			WriteError(w, r, err)
			return
		}
		var v files.Version
		if tokenVersion != uuid.Nil {
			v, err = fs.Version(ctx, tokenVersion)
			if err == nil && v.NodeID != nodeID {
				err = versionNotFound()
			}
		} else {
			v, err = fs.CurrentVersion(ctx, nodeID)
		}
		if err != nil {
			WriteError(w, r, err)
			return
		}
		f, err := th.Open(v.BlobSHA256, size)
		if errors.Is(err, os.ErrNotExist) {
			WriteError(w, r, apperr.New(apperr.NotFound, "no_thumbnail", "this file has no thumbnail yet"))
			return
		}
		if err != nil {
			WriteError(w, r, err)
			return
		}
		defer func() { _ = f.Close() }()
		info, err := f.Stat()
		if err != nil {
			WriteError(w, r, err)
			return
		}
		h := w.Header()
		h.Set("Content-Type", "image/jpeg")
		h.Set("ETag", `"`+v.BlobSHA256+"-"+strconv.Itoa(size)+`"`)
		h.Set("Cache-Control", "private, no-cache")
		h.Set("X-Content-Type-Options", "nosniff")
		// ServeContent answers If-None-Match with 304 and HEAD without a body.
		http.ServeContent(w, r, "", info.ModTime(), f)
	})
}
