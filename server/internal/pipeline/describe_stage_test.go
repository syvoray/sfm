// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package pipeline_test

import (
	"bytes"
	"context"
	"errors"
	"image/jpeg"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/syvoray/sfm/server/internal/ai"
	"github.com/syvoray/sfm/server/internal/files"
	"github.com/syvoray/sfm/server/internal/pipeline"
	"github.com/syvoray/sfm/server/internal/testutil/exttool"
	"github.com/syvoray/sfm/server/internal/testutil/ingesttest"
	"github.com/syvoray/sfm/server/internal/testutil/samples"
)

// parts returns the concatenated text parts and the JPEG parts of a request.
func parts(req ai.ChatRequest) (string, [][]byte) {
	var b strings.Builder
	var images [][]byte
	for _, m := range req.Messages {
		for _, p := range m.Parts {
			b.WriteString(p.Text)
			if p.ImageJPEG != nil {
				images = append(images, p.ImageJPEG)
			}
		}
	}
	return b.String(), images
}

func jpegDims(t *testing.T, b []byte) (int, int) {
	t.Helper()
	cfg, err := jpeg.DecodeConfig(bytes.NewReader(b))
	if err != nil {
		t.Fatal(err)
	}
	return cfg.Width, cfg.Height
}

func visual(t *testing.T, h *ingesttest.Harness, v files.Version) pipeline.Visual {
	t.Helper()
	var vis pipeline.Visual
	if found, err := h.Env.Artifacts.Get(context.Background(), v.ID, pipeline.ArtifactVisual, &vis); err != nil || !found {
		t.Fatalf("visual: found=%v err=%v", found, err)
	}
	return vis
}

const (
	photoReply  = `{"caption":"Carro vermelho","description":"Um carro vermelho numa garagem.","visible_text":"ABC-1234","objects":["carro","garagem"]}`
	pageReply   = `{"caption":"Recibo","description":"Recibo de aluguel.","visible_text":"Recebi R$ 2.500,00","objects":[]}`
	windowReply = `{"description":"Praia com um barco.","visible_text":"","actions":["caminhar","acenar"]}`
)

// script makes every chat call answer with the fakeai script name.
func script(h *ingesttest.Harness, name, reply string) {
	h.Env.Fake.Script(name, reply)
	h.AI.Script = func(int, ai.Role, ai.ChatRequest) string { return name }
}

func TestDescribeImage(t *testing.T) {
	exttool.Require(t, "ffmpeg")
	ctx := context.Background()
	h := ingesttest.NewHarness(t, ingesttest.New(t))
	script(h, "photo", photoReply)
	raw := samples.PNG(4000, 3000)
	_, v := addProbed(t, h, "IMG_2034.png", raw, pipeline.Probe{MediaKind: "image", MIME: "image/png"})
	if err := h.Describe(ctx, ingesttest.Job(D, v)); err != nil {
		t.Fatal(err)
	}
	calls := h.AI.Chats()
	if len(calls) != 1 || calls[0].Role != ai.RoleVision || calls[0].Req.Use != ai.UseDescribeImage ||
		!calls[0].Req.Background || len(calls[0].Req.Schema) == 0 {
		t.Fatalf("calls = %+v", calls)
	}
	_, imgs := parts(calls[0].Req)
	if len(imgs) != 1 {
		t.Fatalf("%d images in the request", len(imgs))
	}
	if w, hgt := jpegDims(t, imgs[0]); w != 1568 || hgt != 1176 {
		t.Errorf("image sent at %dx%d, want 1568x1176", w, hgt)
	}
	lang, _ := h.Env.Files.MetadataLanguage(ctx, h.Env.SpaceID)
	if !strings.Contains(calls[0].Req.System, pipeline.LanguageName(lang)) {
		t.Errorf("the system prompt does not name the metadata language %q", pipeline.LanguageName(lang))
	}
	want := pipeline.Visual{Items: []pipeline.VisualItem{{Page: intp(1), Caption: "Carro vermelho",
		Description: "Um carro vermelho numa garagem.", VisibleText: "ABC-1234", Objects: []string{"carro", "garagem"}}}}
	if got := visual(t, h, v); !reflect.DeepEqual(got, want) {
		t.Errorf("visual = %+v", got)
	}
	if s := runState(t, h, v, D); s.State != pipeline.Done {
		t.Errorf("describe = %+v", s)
	}
	if got := h.Queue.Kinds(); !slices.Equal(got, []string{C, A}) {
		t.Errorf("enqueued %v, want chunk and analyze", got)
	}
}

func TestDescribeImageHonoursTheModelImageEdge(t *testing.T) {
	exttool.Require(t, "ffmpeg")
	h := ingesttest.NewHarness(t, ingesttest.New(t))
	h.AI.Limit = map[ai.Role]ai.Limits{ai.RoleVision: {MaxImageEdge: 512}}
	raw := samples.PNG(4000, 3000)
	_, v := addProbed(t, h, "big.png", raw, pipeline.Probe{MediaKind: "image", MIME: "image/png"})
	if err := h.Describe(context.Background(), ingesttest.Job(D, v)); err != nil {
		t.Fatal(err)
	}
	_, imgs := parts(h.AI.Chats()[0].Req)
	if w, hgt := jpegDims(t, imgs[0]); w != 512 || hgt != 384 {
		t.Errorf("image sent at %dx%d, want 512x384", w, hgt)
	}
}

func TestDescribeScannedPDFPagesUpToTheLimit(t *testing.T) {
	exttool.Require(t, "pdftoppm")
	ctx := context.Background()
	h := ingesttest.NewHarness(t, ingesttest.New(t), func(d *pipeline.IngestDeps) { d.Config.VisionMaxPDFPages = 2 })
	script(h, "page", pageReply)
	pdf := samples.TextPDF(samples.PDFInfo{}, samples.PDFPage{Lines: []string{"capa"}},
		samples.PDFPage{Scanned: true}, samples.PDFPage{Scanned: true}, samples.PDFPage{Scanned: true})
	_, v := addProbed(t, h, "recibos.pdf", pdf, pipeline.Probe{MediaKind: "document", MIME: "application/pdf"})
	doc := pipeline.TextDoc{Pages: []pipeline.TextPage{{Page: 1, Text: "capa"},
		{Page: 2, NeedsVision: true}, {Page: 3, NeedsVision: true}, {Page: 4, NeedsVision: true}}}
	if err := h.Env.Artifacts.Put(ctx, v.ID, pipeline.ArtifactText, doc); err != nil {
		t.Fatal(err)
	}
	if err := h.Describe(ctx, ingesttest.Job(D, v)); err != nil {
		t.Fatal(err)
	}
	calls := h.AI.Chats()
	if len(calls) != 2 {
		t.Fatalf("%d vision calls, want 2 (SFM_VISION_MAX_PDF_PAGES=2)", len(calls))
	}
	text, imgs := parts(calls[0].Req)
	if !strings.Contains(text, "page 2 of a scanned document") || len(imgs) != 1 {
		t.Errorf("first request: %q with %d images", text, len(imgs))
	}
	if w, hgt := jpegDims(t, imgs[0]); hgt != 1568 || w < 1205 || w > 1215 {
		t.Errorf("page rendered at %dx%d, want about 1212x1568", w, hgt)
	}
	items := visual(t, h, v).Items
	if len(items) != 2 || *items[0].Page != 2 || *items[1].Page != 3 || items[0].VisibleText != "Recebi R$ 2.500,00" {
		t.Errorf("items = %+v", items)
	}
}

func TestDescribeVideoWindowsUseScenesTranscriptAndModelLimit(t *testing.T) {
	exttool.Require(t, "ffmpeg")
	ctx := context.Background()
	h := ingesttest.NewHarness(t, ingesttest.New(t))
	h.AI.Limit = map[ai.Role]ai.Limits{ai.RoleVision: {MaxImages: 3}}
	script(h, "window", windowReply)
	raw, _ := os.ReadFile(samples.ScenesVideo(t, t.TempDir()))
	_, v := addProbed(t, h, "ferias.mp4", raw, pipeline.Probe{MediaKind: "video", MIME: "video/mp4",
		HasAudio: true, HasVideo: true, DurationMS: i64p(70000)})
	tr := pipeline.Transcript{Language: "pt", Segments: []pipeline.TranscriptSegment{
		{StartMS: 0, EndMS: 30000, Text: "chegamos na praia"}, {StartMS: 30000, EndMS: 65000, Text: "olha o barco"}}}
	if err := h.Env.Artifacts.Put(ctx, v.ID, pipeline.ArtifactTranscript, tr); err != nil {
		t.Fatal(err)
	}
	if err := h.Describe(ctx, ingesttest.Job(D, v)); err != nil {
		t.Fatal(err)
	}
	calls := h.AI.Chats()
	if len(calls) != 2 {
		t.Fatalf("%d vision calls, want one per window (2)", len(calls))
	}
	text1, imgs1 := parts(calls[0].Req)
	text2, imgs2 := parts(calls[1].Req)
	// Window 1 has the three scene changes (7, 15 and 40 s); window 2 gets three uniform frames.
	if calls[0].Req.Use != ai.UseDescribeVideo || len(imgs1) != 3 || len(imgs2) != 3 {
		t.Errorf("use %s, %d and %d frames; want describe_video with 3 frames each", calls[0].Req.Use, len(imgs1), len(imgs2))
	}
	for _, img := range append(imgs1, imgs2...) {
		if w, hgt := jpegDims(t, img); w != 640 || hgt != 360 {
			t.Errorf("frame at %dx%d, want 640x360 (never enlarged)", w, hgt)
		}
	}
	if !strings.Contains(text1, pipeline.DataBlock("transcript", "chegamos na praia\nolha o barco")) ||
		!strings.Contains(text2, pipeline.DataBlock("transcript", "olha o barco")) || strings.Contains(text2, "chegamos") {
		t.Errorf("transcript per window:\n%s\n---\n%s", text1, text2)
	}
	if !strings.Contains(calls[0].Req.System, pipeline.UntrustedNotice) {
		t.Error("the video prompt carries a data block and must say it is data")
	}
	want := []pipeline.VisualItem{
		{StartMS: i64p(0), EndMS: i64p(60000), Description: "Praia com um barco.", Objects: []string{"caminhar", "acenar"}},
		{StartMS: i64p(60000), EndMS: i64p(70000), Description: "Praia com um barco.", Objects: []string{"caminhar", "acenar"}},
	}
	if got := visual(t, h, v).Items; !reflect.DeepEqual(got, want) {
		t.Errorf("items = %+v", got)
	}
}

func TestFramesThatFitTheVisionContext(t *testing.T) {
	cases := []struct {
		name       string
		limits     ai.Limits
		textTokens int
		want       int
	}{
		{"nothing known", ai.Limits{}, 500, 8},
		{"max images lower", ai.Limits{MaxImages: 3}, 500, 3},
		{"large window", ai.Limits{ContextTokens: 262144}, 500, 8},
		{"12k window", ai.Limits{ContextTokens: 12288}, 500, 6},                            // (12288-500-1024)/1600 = 6.7
		{"8k window and max images", ai.Limits{ContextTokens: 8192, MaxImages: 5}, 800, 3}, // 3.98
		{"window too small for one frame", ai.Limits{ContextTokens: 2048}, 600, 0},         // 0.27
		{"prompt larger than the window", ai.Limits{ContextTokens: 1024}, 2000, 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := pipeline.FramesThatFit(tc.limits, tc.textTokens); got != tc.want {
				t.Errorf("FramesThatFit(%+v, %d) = %d, want %d", tc.limits, tc.textTokens, got, tc.want)
			}
		})
	}
}

func TestDescribeVideoFailsWithoutCallingWhenNoFrameFits(t *testing.T) {
	exttool.Require(t, "ffmpeg")
	ctx := context.Background()
	h := ingesttest.NewHarness(t, ingesttest.New(t))
	h.AI.Limit = map[ai.Role]ai.Limits{ai.RoleVision: {ContextTokens: 2048}}
	raw, _ := os.ReadFile(samples.ScenesVideo(t, t.TempDir()))
	_, v := addProbed(t, h, "curto.mp4", raw, pipeline.Probe{MediaKind: "video", MIME: "video/mp4",
		HasVideo: true, DurationMS: i64p(70000)})
	// The same request would fail the same way: the job ends (no retry) and the stage fails.
	if err := h.Describe(ctx, ingesttest.Job(D, v)); err != nil {
		t.Fatalf("err = %v, want nil: retrying sends the same request", err)
	}
	if s := runState(t, h, v, D); s.State != pipeline.Failed || s.Reason != "prompt_too_long" {
		t.Errorf("describe = %+v, want failed with prompt_too_long", s)
	}
	if n := len(h.AI.Chats()); n != 0 {
		t.Errorf("%d vision calls, want none when not even one frame fits the model's context", n)
	}
}

func TestDescribeVideoResumesAfterOutage(t *testing.T) {
	exttool.Require(t, "ffmpeg")
	ctx := context.Background()
	h := ingesttest.NewHarness(t, ingesttest.New(t))
	script(h, "window", windowReply)
	h.AI.FailChat = func(n int, _ ai.Role, _ ai.ChatRequest) error {
		if n == 2 {
			return ai.ErrUnavailable
		}
		return nil
	}
	raw, _ := os.ReadFile(samples.ScenesVideo(t, t.TempDir()))
	_, v := addProbed(t, h, "ferias.mp4", raw, pipeline.Probe{MediaKind: "video", MIME: "video/mp4", HasVideo: true, DurationMS: i64p(70000)})
	if err := h.Describe(ctx, ingesttest.Job(D, v)); err == nil {
		t.Fatal("the job must park while vision is down")
	}
	if s := runState(t, h, v, D); s.State != pipeline.WaitingModel || s.Reason != "model:vision" {
		t.Errorf("describe = %+v", s)
	}
	if got := h.Queue.Kinds(); !slices.Equal(got, []string{C, A}) {
		t.Errorf("a parked describe releases chunk and analyze: %v", got)
	}

	h.AI.Reset()
	h.AI.FailChat = nil
	if err := h.Describe(ctx, ingesttest.Job(D, v)); err != nil {
		t.Fatal(err)
	}
	if n := len(h.AI.Chats()); n != 1 {
		t.Errorf("the second run made %d calls; want only the second window", n)
	}
	if items := visual(t, h, v).Items; len(items) != 2 || *items[1].StartMS != 60000 {
		t.Errorf("items after resuming = %+v", items)
	}
}

func TestDescribeWithoutVisionParksBeforeRendering(t *testing.T) {
	h := ingesttest.NewHarness(t, ingesttest.New(t))
	h.AI.State = map[ai.Role]ai.RoleStatus{ai.RoleVision: {Role: ai.RoleVision}}
	_, v := addProbed(t, h, "x.png", []byte("not an image: rendering it would fail"), pipeline.Probe{MediaKind: "image", MIME: "image/png"})
	if err := h.Describe(context.Background(), ingesttest.Job(D, v)); err == nil {
		t.Fatal("want the park error")
	}
	if s := runState(t, h, v, D); s.State != pipeline.NoModel || s.Reason != "nomodel:vision" {
		t.Errorf("describe = %+v", s)
	}
	if n := len(h.AI.Chats()); n != 0 {
		t.Errorf("%d vision calls without a model", n)
	}
}

func TestDescribeUnreadableImageFails(t *testing.T) {
	exttool.Require(t, "ffmpeg")
	h := ingesttest.NewHarness(t, ingesttest.New(t))
	_, v := addProbed(t, h, "x.png", []byte("not an image"), pipeline.Probe{MediaKind: "image", MIME: "image/png"})
	if err := h.Describe(context.Background(), ingesttest.Job(D, v)); err != nil {
		t.Fatalf("an unparseable file must not be retried: %v", err)
	}
	if s := runState(t, h, v, D); s.State != pipeline.Failed || s.Reason != "unparseable" {
		t.Errorf("describe = %+v", s)
	}
	if n := len(h.AI.Chats()); n != 0 {
		t.Errorf("%d vision calls for an unreadable file", n)
	}
	if got := h.Queue.Kinds(); !slices.Equal(got, []string{C, A}) {
		t.Errorf("enqueued %v", got)
	}
}

func TestDescribeParksWhileTheModelIsDown(t *testing.T) {
	h := ingesttest.NewHarness(t, ingesttest.New(t))
	h.AI.State = map[ai.Role]ai.RoleStatus{ai.RoleVision: {Role: ai.RoleVision, Bound: true}}
	_, v := addProbed(t, h, "x.png", []byte("not an image: rendering it would fail"), pipeline.Probe{MediaKind: "image", MIME: "image/png"})
	if err := h.Describe(context.Background(), ingesttest.Job(D, v)); err == nil {
		t.Fatal("want the park error")
	}
	if s := runState(t, h, v, D); s.State != pipeline.WaitingModel || s.Reason != "model:vision" {
		t.Errorf("describe = %+v, want waiting_model before reading the file", s)
	}
}

func TestDescribeVideoWindowWithoutFramesIsDoneWithoutACall(t *testing.T) {
	exttool.Require(t, "ffmpeg")
	h := ingesttest.NewHarness(t, ingesttest.New(t))
	script(h, "window", windowReply)
	raw, _ := os.ReadFile(samples.ScenesVideo(t, t.TempDir()))
	// The probe says 130 s; the video has 70: the third window, 120 to 130 s, has no frame.
	_, v := addProbed(t, h, "longer.mp4", raw, pipeline.Probe{MediaKind: "video", MIME: "video/mp4", HasVideo: true, DurationMS: i64p(130000)})
	if err := h.Describe(context.Background(), ingesttest.Job(D, v)); err != nil {
		t.Fatal(err)
	}
	if n := len(h.AI.Chats()); n != 2 {
		t.Errorf("%d vision calls, want 2: a window without frames makes none", n)
	}
	if items := visual(t, h, v).Items; len(items) != 2 || *items[1].StartMS != 60000 {
		t.Errorf("items = %+v", items)
	}
	if s := runState(t, h, v, D); s.State != pipeline.Done {
		t.Errorf("describe = %+v", s)
	}
}

// A window's transcript can take the room of every frame: it is cut so that one frame fits,
// instead of failing the window (and every window after it).
func TestDescribeCutsTheTranscriptToFitAFrame(t *testing.T) {
	exttool.Require(t, "ffmpeg")
	ctx := context.Background()
	h := ingesttest.NewHarness(t, ingesttest.New(t))
	h.AI.Limit = map[ai.Role]ai.Limits{ai.RoleVision: {ContextTokens: 4096}}
	script(h, "window", windowReply)
	raw, _ := os.ReadFile(samples.ScenesVideo(t, t.TempDir()))
	_, v := addProbed(t, h, "palestra.mp4", raw, pipeline.Probe{MediaKind: "video", MIME: "video/mp4", HasAudio: true, HasVideo: true, DurationMS: i64p(70000)})
	tr := pipeline.Transcript{Segments: []pipeline.TranscriptSegment{
		{StartMS: 61000, EndMS: 69000, Text: strings.Repeat("e então o palestrante explicou mais um detalhe ", 120)}}}
	if err := h.Env.Artifacts.Put(ctx, v.ID, pipeline.ArtifactTranscript, tr); err != nil {
		t.Fatal(err)
	}
	if err := h.Describe(ctx, ingesttest.Job(D, v)); err != nil {
		t.Fatal(err)
	}
	calls := h.AI.Chats()
	if len(calls) != 2 {
		t.Fatalf("%d vision calls, want 2", len(calls))
	}
	if _, imgs := parts(calls[1].Req); len(imgs) == 0 || ai.EstimatePrompt(calls[1].Req) > 4096-pipeline.DescribeAnswerReserve {
		t.Errorf("window 2: %d frames, prompt %d tokens; want at least one frame within the context", len(imgs), ai.EstimatePrompt(calls[1].Req))
	}
	if items := visual(t, h, v).Items; len(items) != 2 {
		t.Errorf("items = %+v", items)
	}
}

func TestDescribeKeepsFinishedWindowsWhenOneFails(t *testing.T) {
	exttool.Require(t, "ffmpeg")
	ctx := context.Background()
	h := ingesttest.NewHarness(t, ingesttest.New(t))
	script(h, "window", windowReply)
	h.AI.FailChat = func(n int, _ ai.Role, _ ai.ChatRequest) error {
		if n == 2 {
			return errors.New("vision: 500 internal error")
		}
		return nil
	}
	raw, _ := os.ReadFile(samples.ScenesVideo(t, t.TempDir()))
	_, v := addProbed(t, h, "ferias.mp4", raw, pipeline.Probe{MediaKind: "video", MIME: "video/mp4", HasVideo: true, DurationMS: i64p(70000)})
	last := ingesttest.Job(D, v)
	last.Attempt = pipeline.StageKindOptions[D].MaxAttempts
	if err := h.Describe(ctx, last); err == nil {
		t.Fatal("the failing window must fail the stage")
	}
	if items := visual(t, h, v).Items; len(items) != 1 || *items[0].StartMS != 0 {
		t.Errorf("items kept = %+v, want the window described before the failure", items)
	}
}
