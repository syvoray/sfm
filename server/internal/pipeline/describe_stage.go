// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package pipeline

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/syvoray/sfm/server/internal/ai"
	"github.com/syvoray/sfm/server/internal/extract"
	"github.com/syvoray/sfm/server/internal/files"
	"github.com/syvoray/sfm/server/internal/jobs"
	"github.com/syvoray/sfm/server/internal/toolrun"
)

const (
	// ImageTokens is what one image weighs in ai.EstimatePrompt (P04).
	ImageTokens = 1600
	// DescribeAnswerReserve is the room kept for the answer of a describe call.
	DescribeAnswerReserve = 1024
)

// transcriptBlockTokens is what the title and markers of a window's transcript block weigh.
const transcriptBlockTokens = 32

const imageSchema = `{"type":"object","additionalProperties":false,"required":["caption","description","visible_text","objects"],"properties":{"caption":{"type":"string","maxLength":200},"description":{"type":"string","maxLength":2000},"visible_text":{"type":"string","maxLength":8000},"objects":{"type":"array","maxItems":20,"items":{"type":"string","maxLength":60}}}}`

const videoSchema = `{"type":"object","additionalProperties":false,"required":["description","visible_text","actions"],"properties":{"description":{"type":"string","maxLength":2000},"visible_text":{"type":"string","maxLength":4000},"actions":{"type":"array","maxItems":20,"items":{"type":"string","maxLength":80}}}}`

// The system prompts; %s is the English name of the space's metadata language.
const (
	imagePrompt = "You describe one picture from a person's file collection so that it can be found later by search. Reply with JSON only. Write caption (one short line), description (two to four sentences) and objects (the main things and people shown, as short nouns) in %s. Copy all readable text in the picture into visible_text exactly as written, in its original language, keeping line breaks; leave it empty when there is none."
	videoPrompt = "You describe a part of a video from a person's file collection so that it can be found later by search. You get frames of that part in time order and, when there is one, what is said in it. Reply with JSON only. Write description (two to four sentences about what happens) and actions (what people or things do, as short phrases) in %s. Copy readable on-screen text into visible_text exactly as written, in its original language; leave it empty when there is none."
)

// describeUnit is one vision call: a picture or a page (Page), or a video window.
type describeUnit struct {
	Page    int   `json:"page,omitempty"`
	StartMS int64 `json:"start_ms,omitempty"`
	EndMS   int64 `json:"end_ms,omitempty"`
}

// describeProgress is the artifact "progress.describe".
type describeProgress struct {
	Units []describeUnit `json:"units"`
	Done  int            `json:"done"`
	Items []VisualItem   `json:"items"`
}

// FramesThatFit is how many frames one describe_video call may carry: MaxWindowFrames, lowered to
// limits.MaxImages when that is set, and, when limits.ContextTokens is known, to
// (ContextTokens − textTokens − DescribeAnswerReserve) / ImageTokens, rounded down. textTokens is
// ai.EstimatePrompt of the request without its frames. 0 means not even one frame fits: the
// window fails with ai.ErrPromptTooLong before any call, and so does the stage (prompt_too_long).
func FramesThatFit(limits ai.Limits, textTokens int) int {
	n := extract.MaxWindowFrames
	if limits.MaxImages > 0 {
		n = min(n, limits.MaxImages)
	}
	if limits.ContextTokens > 0 {
		n = min(n, max(0, (limits.ContextTokens-textTokens-DescribeAnswerReserve)/ImageTokens))
	}
	return n
}

// Describe is the handler of describe jobs. Without a bound vision role it parks before reading the
// file. Otherwise it makes one vision call (Background) per unit, in order:
//   - image: the picture, resized to the smaller of extract.MaxImageEdge and the model's MaxImageEdge
//     (UseDescribeImage), as the item of page 1;
//   - PDF: the pages the "text" artifact flags NeedsVision, the first VisionMaxPDFPages of them,
//     rendered at that same edge (UseDescribeImage);
//   - video: extract.PlanVideoWindows over the first MediaMaxAnalyzed, each with the frames that
//     PickFrames chooses (at most FramesThatFit for the bound model), grabbed at
//     MaxFrameEdge (or the model's edge when lower), plus the window's part of the "transcript"
//     artifact when there is one (UseDescribeVideo). Actions go to VisualItem.Objects.
//
// Items go to the "visual" artifact. Progress is kept in the artifact "progress.describe" after every
// call; a later run that plans the same units starts at the first unit not done. A bound model that
// is down parks the job before reading the file too.
func (in *Ingest) Describe(ctx context.Context, job jobs.Job) error {
	var v VersionJob
	if err := json.Unmarshal(job.Payload, &v); err != nil {
		return fmt.Errorf("describe: payload: %w", err)
	}
	node, ver, ok, err := in.current(ctx, v)
	if err != nil || !ok {
		return err
	}
	if err := in.roleReady(ai.RoleVision); err != nil {
		return in.finish(ctx, job, v, StageDescribe, ai.RoleVision, err)
	}
	if err := in.d.Runs.SetStage(ctx, v.VersionID, StageDescribe, Running, ""); err != nil {
		return err
	}
	err = in.describe(ctx, node, ver)
	if errors.Is(err, errSuperseded) {
		return in.superseded(ctx, v, StageDescribe)
	}
	return in.finish(ctx, job, v, StageDescribe, ai.RoleVision, err)
}

// describer holds what the calls of one Describe run share.
type describer struct {
	in        *Ingest
	ver       files.Version
	path      string // the content
	dir       string // scratch files
	language  string // the English name of the metadata language
	limits    ai.Limits
	image     bool // a picture; otherwise the scanned pages of a PDF, or a video
	video     bool
	scenes    []extract.SceneChange
	segments  []TranscriptSegment
	imageEdge int
	frameEdge int
}

func (in *Ingest) describe(ctx context.Context, node files.Node, ver files.Version) error {
	var p Probe
	found, err := in.d.Artifacts.Get(ctx, ver.ID, ArtifactProbe, &p)
	if err != nil {
		return err
	}
	if !found {
		return fmt.Errorf("describe: version %s has no probe", ver.ID)
	}
	lang, err := in.d.Files.MetadataLanguage(ctx, node.SpaceID)
	if err != nil {
		return err
	}
	path, cleanup, err := in.d.Blobs.LocalPath(ctx, ver.BlobSHA256)
	if err != nil {
		return fmt.Errorf("describe: the content of version %s: %w", ver.ID, err)
	}
	defer cleanup()
	dir, err := os.MkdirTemp(in.d.Config.WorkDir, "sfm-describe-*")
	if err != nil {
		return fmt.Errorf("describe: work directory: %w", err)
	}
	defer func() { _ = os.RemoveAll(dir) }()

	limits, _ := in.d.AI.Limits(ai.RoleVision)
	d := &describer{
		in: in, ver: ver, path: path, dir: dir, language: LanguageName(lang), limits: limits,
		image: p.MediaKind == "image", video: p.MediaKind == "video",
		imageEdge: extract.MaxImageEdge, frameEdge: extract.MaxFrameEdge,
	}
	if limits.MaxImageEdge > 0 {
		d.imageEdge, d.frameEdge = min(d.imageEdge, limits.MaxImageEdge), min(d.frameEdge, limits.MaxImageEdge)
	}
	units, err := d.plan(ctx, p)
	if err != nil {
		return err
	}

	var prog describeProgress
	if _, err := in.d.Artifacts.Get(ctx, ver.ID, artifactProgressDescribe, &prog); err != nil {
		return err
	}
	if !slices.Equal(prog.Units, units) || prog.Done > len(units) {
		prog = describeProgress{Units: units} // another plan, or none: start over
	}
	if d.video && prog.Done < len(units) {
		if err := d.loadVideo(ctx); err != nil {
			return err
		}
	}
	for prog.Done < len(units) {
		if err := in.stillCurrent(ctx, VersionJob{NodeID: node.ID, VersionID: ver.ID}); err != nil {
			return err // errSuperseded once the file was replaced: stop spending the budget
		}
		item, ok, err := d.unit(ctx, prog.Done, units[prog.Done])
		if err != nil {
			if len(prog.Items) > 0 { // the units done stay readable, whatever happens to the rest
				in.keepArtifact(ctx, ver.ID, ArtifactVisual, Visual{Items: prog.Items})
			}
			return err
		}
		if ok {
			prog.Items = append(prog.Items, item)
		}
		prog.Done++
		if err := in.d.Artifacts.Put(ctx, ver.ID, artifactProgressDescribe, prog); err != nil {
			return err
		}
	}
	return in.d.Artifacts.Put(ctx, ver.ID, ArtifactVisual, Visual{Items: prog.Items})
}

// plan lists the units of a version.
func (d *describer) plan(ctx context.Context, p Probe) ([]describeUnit, error) {
	switch {
	case d.image:
		return []describeUnit{{Page: 1}}, nil
	case d.video:
		duration := int64(0)
		if p.DurationMS != nil {
			duration = *p.DurationMS
		} else {
			info, err := d.in.d.Tools.ProbeMedia(ctx, d.path)
			if err != nil {
				return nil, err
			}
			duration = info.DurationMS
		}
		duration = min(duration, d.in.d.Config.MediaMaxAnalyzed.Milliseconds())
		var units []describeUnit
		for _, w := range extract.PlanVideoWindows(duration, extract.VideoWindowMS, extract.MaxVideoWindows) {
			units = append(units, describeUnit{StartMS: w.StartMS, EndMS: w.EndMS})
		}
		return units, nil
	case extract.Reader(p.MIME, p.MediaKind) == "pdf":
		var doc TextDoc
		if _, err := d.in.d.Artifacts.Get(ctx, d.ver.ID, ArtifactText, &doc); err != nil {
			return nil, err
		}
		var units []describeUnit
		for _, page := range doc.Pages {
			if page.NeedsVision && len(units) < d.in.d.Config.VisionMaxPDFPages {
				units = append(units, describeUnit{Page: page.Page})
			}
		}
		return units, nil
	}
	return nil, extract.ErrUnsupported
}

// loadVideo reads the scene changes, in one pass, and the transcript, when there is one. A scene
// pass that runs out of time (hours of video on a small CPU) leaves the frames evenly spaced instead
// of failing every attempt the same way.
func (d *describer) loadVideo(ctx context.Context) error {
	scenes, err := d.in.d.Tools.DetectScenes(ctx, d.path, d.in.d.Config.MediaMaxAnalyzed)
	var exit *toolrun.ExitError
	switch {
	case errors.As(err, &exit) && exit.TimedOut:
		d.in.d.Logger.Warn("describe: the scene pass ran out of time; frames are evenly spaced", slog.String("version_id", d.ver.ID.String()))
		scenes = nil
	case err != nil:
		return err
	}
	d.scenes = scenes
	var tr Transcript
	if _, err := d.in.d.Artifacts.Get(ctx, d.ver.ID, ArtifactTranscript, &tr); err != nil {
		return err
	}
	d.segments = tr.Segments
	return nil
}

// unit describes unit u, the i-th; ok is false when a video window gave no frame (no call, no item).
func (d *describer) unit(ctx context.Context, i int, u describeUnit) (VisualItem, bool, error) {
	if d.video {
		return d.window(ctx, i, extract.Interval{StartMS: u.StartMS, EndMS: u.EndMS})
	}
	jpg := filepath.Join(d.dir, fmt.Sprintf("page-%d.jpg", u.Page))
	text := "Describe this picture."
	var err error
	if d.image {
		err = d.in.d.Tools.ResizeImageJPEG(ctx, d.path, jpg, d.imageEdge)
	} else {
		text = fmt.Sprintf("This is page %d of a scanned document.", u.Page)
		err = d.in.d.Tools.RenderPDFPage(ctx, d.path, u.Page, d.imageEdge, jpg)
	}
	if err != nil {
		return VisualItem{}, false, err
	}
	img, err := os.ReadFile(jpg)
	if err != nil {
		return VisualItem{}, false, fmt.Errorf("describe: read the picture: %w", err)
	}
	resp, err := d.in.d.AI.Chat(ctx, ai.RoleVision, ai.ChatRequest{
		Use: ai.UseDescribeImage, System: fmt.Sprintf(imagePrompt, d.language), Schema: json.RawMessage(imageSchema), Background: true,
		Messages: []ai.Message{{Role: "user", Parts: []ai.Part{{Text: text}, {ImageJPEG: img}}}},
	})
	if err != nil {
		return VisualItem{}, false, fmt.Errorf("describe: page %d: %w", u.Page, err)
	}
	var out struct {
		Caption     string   `json:"caption"`
		Description string   `json:"description"`
		VisibleText string   `json:"visible_text"`
		Objects     []string `json:"objects"`
	}
	if err := json.Unmarshal(resp.JSON, &out); err != nil {
		return VisualItem{}, false, fmt.Errorf("describe: page %d: %w: %w", u.Page, ai.ErrInvalidOutput, err)
	}
	page := u.Page
	return VisualItem{Page: &page, Caption: extract.StripNUL(out.Caption), Description: extract.StripNUL(out.Description),
		VisibleText: extract.StripNUL(out.VisibleText), Objects: stripNULs(out.Objects)}, true, nil
}

// window describes the video window w, the i-th.
func (d *describer) window(ctx context.Context, i int, w extract.Interval) (VisualItem, bool, error) {
	head := fmt.Sprintf("Frames from %s to %s of the video, in time order.", clock(w.StartMS), clock(w.EndMS))
	var segments []string
	for _, s := range d.segments {
		if s.StartMS < w.EndMS && s.EndMS > w.StartMS {
			segments = append(segments, s.Text)
		}
	}
	said := neutralise(strings.Join(segments, "\n"))
	request := func(said string) ai.ChatRequest {
		text := head
		if said != "" {
			text += "\n\nWhat is said in this part:\n" + DataBlock("transcript", said)
		}
		return ai.ChatRequest{
			Use: ai.UseDescribeVideo, System: fmt.Sprintf(videoPrompt, d.language) + " " + UntrustedNotice,
			Schema: json.RawMessage(videoSchema), Background: true,
			Messages: []ai.Message{{Role: "user", Parts: []ai.Part{{Text: text}}}},
		}
	}
	req := request(said)
	n := FramesThatFit(d.limits, ai.EstimatePrompt(req))
	if n == 0 && said != "" && d.limits.ContextTokens > 0 {
		// The transcript takes the room of the frames: cut it so that at least one frame fits.
		room := d.limits.ContextTokens - DescribeAnswerReserve - ImageTokens - ai.EstimatePrompt(request("")) - transcriptBlockTokens
		cut := ""
		if room > 0 {
			cut = cutBytes(said, 3*room)
		}
		req = request(cut)
		n = FramesThatFit(d.limits, ai.EstimatePrompt(req))
	}
	if n == 0 {
		return VisualItem{}, false, fmt.Errorf("window %d: %w", i+1, ai.ErrPromptTooLong)
	}
	for j, at := range extract.PickFrames(w, d.scenes, n) {
		jpg := filepath.Join(d.dir, fmt.Sprintf("frame-%d.jpg", j))
		ok, err := d.in.d.Tools.GrabFrameJPEG(ctx, d.path, at, d.frameEdge, jpg)
		if errors.Is(err, extract.ErrUnparseable) {
			continue // a frame on a damaged stretch: the window goes on with the others
		}
		if err != nil {
			return VisualItem{}, false, err
		}
		if !ok {
			continue
		}
		img, err := os.ReadFile(jpg)
		if err != nil {
			return VisualItem{}, false, fmt.Errorf("describe: read frame: %w", err)
		}
		req.Messages[0].Parts = append(req.Messages[0].Parts, ai.Part{ImageJPEG: img})
	}
	if len(req.Messages[0].Parts) == 1 {
		return VisualItem{}, false, nil // no frame there: done, without a call
	}
	resp, err := d.in.d.AI.Chat(ctx, ai.RoleVision, req)
	if err != nil {
		return VisualItem{}, false, fmt.Errorf("window %d: %w", i+1, err)
	}
	var out struct {
		Description string   `json:"description"`
		VisibleText string   `json:"visible_text"`
		Actions     []string `json:"actions"`
	}
	if err := json.Unmarshal(resp.JSON, &out); err != nil {
		return VisualItem{}, false, fmt.Errorf("window %d: %w: %w", i+1, ai.ErrInvalidOutput, err)
	}
	start, end := w.StartMS, w.EndMS
	return VisualItem{StartMS: &start, EndMS: &end, Description: extract.StripNUL(out.Description),
		VisibleText: extract.StripNUL(out.VisibleText), Objects: stripNULs(out.Actions)}, true, nil
}

// stripNULs is extract.StripNUL on each string of a list.
func stripNULs(list []string) []string {
	for i, s := range list {
		list[i] = extract.StripNUL(s)
	}
	return list
}

// clock writes a time in the video as h:mm:ss.
func clock(ms int64) string {
	s := ms / 1000
	return fmt.Sprintf("%d:%02d:%02d", s/3600, s/60%60, s%60)
}
