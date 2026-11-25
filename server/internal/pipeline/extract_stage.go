// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package pipeline

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/syvoray/sfm/server/internal/extract"
	"github.com/syvoray/sfm/server/internal/files"
	"github.com/syvoray/sfm/server/internal/jobs"
)

// pdfTextWait is how long pdftotext may take on one file, unless SFM_TOOL_TIMEOUT allows more.
const pdfTextWait = 2 * time.Minute

// ExtractText is the handler of extract_text jobs: it reads the current version with the reader
// that extract.Reader names (text: TextMaxBytes; pdf: 2 minutes; tika: files up to
// MaxTikaInputBytes, else ErrTooLarge), stores the "text" artifact (one TextPage per PDF page, a
// single page 1 otherwise) and finishes the stage. A job for a version that is no longer current,
// or a node that is gone, does nothing.
func (in *Ingest) ExtractText(ctx context.Context, job jobs.Job) error {
	var v VersionJob
	if err := json.Unmarshal(job.Payload, &v); err != nil {
		return fmt.Errorf("extract_text: payload: %w", err)
	}
	_, ver, ok, err := in.current(ctx, v)
	if err != nil || !ok {
		return err
	}
	if err := in.d.Runs.SetStage(ctx, v.VersionID, StageExtractText, Running, ""); err != nil {
		return err
	}
	return in.finish(ctx, job, v, StageExtractText, "", in.extractText(ctx, ver))
}

func (in *Ingest) extractText(ctx context.Context, ver files.Version) error {
	var p Probe
	found, err := in.d.Artifacts.Get(ctx, ver.ID, ArtifactProbe, &p)
	if err != nil {
		return err
	}
	if !found {
		return fmt.Errorf("extract_text: version %s has no probe", ver.ID)
	}
	reader := extract.Reader(p.MIME, p.MediaKind)
	if reader == "" || (reader == "tika" && in.d.Tika == nil) {
		return extract.ErrUnsupported
	}
	path, cleanup, err := in.d.Blobs.LocalPath(ctx, ver.BlobSHA256)
	if err != nil {
		return fmt.Errorf("extract_text: the content of version %s: %w", ver.ID, err)
	}
	defer cleanup()

	var doc TextDoc
	switch reader {
	case "text":
		text, truncated, err := extract.ReadText(path, in.d.Config.TextMaxBytes)
		if err != nil {
			return err
		}
		doc = TextDoc{Pages: []TextPage{{Page: 1, Text: text}}, Truncated: truncated}
	case "pdf":
		tools := in.d.Tools
		tools.Base.Timeout = max(tools.Base.Timeout, pdfTextWait)
		pages, truncated, err := tools.PDFText(ctx, path, in.d.Config.TextMaxBytes)
		if err != nil {
			return err
		}
		doc.Truncated = truncated
		for _, pg := range pages {
			doc.Pages = append(doc.Pages, TextPage{Page: pg.Number, Text: pg.Text, NeedsVision: pg.NeedsVision})
		}
	case "tika":
		text, truncated, err := in.d.Tika.Text(ctx, path, in.d.Config.TextMaxBytes)
		if err != nil {
			return err
		}
		doc = TextDoc{Pages: []TextPage{{Page: 1, Text: text}}, Truncated: truncated}
	}
	return in.d.Artifacts.Put(ctx, ver.ID, ArtifactText, doc)
}
