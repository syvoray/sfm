// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package httpapi_test

import (
	"bytes"
	"context"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/textproto"
	"net/url"
	"os"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/syvoray/sfm/server/internal/httpapi/gen"
	"github.com/syvoray/sfm/server/internal/pipeline"
	"github.com/syvoray/sfm/server/internal/testutil/exttool"
	"github.com/syvoray/sfm/server/internal/testutil/samples"
)

// voiceRequest builds the multipart POST of a voice note, language first.
func voiceRequest(t *testing.T, nodeID uuid.UUID, token, lang string, raw []byte) *http.Request {
	t.Helper()
	var b bytes.Buffer
	w := multipart.NewWriter(&b)
	if lang != "" {
		if err := w.WriteField("language", lang); err != nil {
			t.Fatal(err)
		}
	}
	h := make(textproto.MIMEHeader)
	h.Set("Content-Disposition", `form-data; name="audio"; filename="memo.wav"`)
	h.Set("Content-Type", "audio/wav")
	part, err := w.CreatePart(h)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = part.Write(raw)
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest("POST", "/v1/files/"+nodeID.String()+"/notes", &b)
	req.Header.Set("Content-Type", w.FormDataContentType())
	req.Header.Set("Authorization", "Bearer "+token)
	return req
}

// recording is a voice note's audio: a 440 Hz tone in the format of name (P02 part B's samples.Audio).
func recording(t *testing.T, name string, seconds int) []byte {
	t.Helper()
	exttool.Require(t, "ffmpeg", "ffprobe")
	raw, err := os.ReadFile(samples.Audio(t, t.TempDir(), name, seconds))
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func TestTextNoteRoutes(t *testing.T) {
	a := newP05API(t)
	node, _ := a.h.Env.AddFile(t, "contrato.pdf", []byte("%PDF"))
	path := "/v1/files/" + node.ID.String() + "/notes"
	var ids []uuid.UUID
	for _, text := range []string{"primeira", "segunda", "terceira"} {
		n := decode[gen.Note](t, a.checked("POST", path, a.token, map[string]any{"text": text}), http.StatusCreated)
		if n.Text != text || n.Kind != "text" || n.TranscriptStatus != nil || n.AudioUrl != nil || n.NodeId != node.ID {
			t.Fatalf("note = %+v", n)
		}
		ids = append(ids, n.Id)
	}
	page := decode[gen.NotePage](t, a.checked("GET", path+"?limit=2", a.token, nil), http.StatusOK)
	if len(page.Items) != 2 || page.Items[0].Text != "primeira" || page.NextCursor == nil {
		t.Fatalf("first page = %+v", page)
	}
	page = decode[gen.NotePage](t, a.checked("GET", path+"?limit=2&cursor="+url.QueryEscape(*page.NextCursor), a.token, nil), http.StatusOK)
	if len(page.Items) != 1 || page.Items[0].Text != "terceira" || page.NextCursor != nil {
		t.Fatalf("second page = %+v", page)
	}
	upd := decode[gen.Note](t, a.checked("PATCH", "/v1/notes/"+ids[0].String(), a.token, map[string]any{"text": "corrigida"}), http.StatusOK)
	if upd.Text != "corrigida" {
		t.Errorf("updated = %+v", upd)
	}
	if rec := a.checked("DELETE", "/v1/notes/"+ids[1].String(), a.token, nil); rec.Code != http.StatusNoContent {
		t.Errorf("delete: status %d", rec.Code)
	}
	if code := problemCode(t, a.checked("PATCH", "/v1/notes/"+ids[1].String(), a.token, map[string]any{"text": "x"}), http.StatusNotFound); code != "note_not_found" {
		t.Errorf("code = %q", code)
	}
	if code := problemCode(t, a.checked("POST", path, a.token, map[string]any{"text": "  "}), http.StatusUnprocessableEntity); code != "empty_note" {
		t.Errorf("code = %q", code)
	}
	stranger := a.stranger()
	problemCode(t, a.checked("GET", path, stranger, nil), http.StatusNotFound)
	// The routes of a note answer for a note of a file out of reach as for one that does not exist.
	if code := problemCode(t, a.checked("PATCH", "/v1/notes/"+ids[0].String(), stranger, map[string]any{"text": "x"}), http.StatusNotFound); code != "note_not_found" {
		t.Errorf("stranger's PATCH: code = %q", code)
	}
	if code := problemCode(t, a.checked("DELETE", "/v1/notes/"+ids[0].String(), stranger, nil), http.StatusNotFound); code != "note_not_found" {
		t.Errorf("stranger's DELETE: code = %q", code)
	}
}

func TestVoiceNoteRoutesAndRecording(t *testing.T) {
	a := newP05API(t)
	node, fileVersion := a.h.Env.AddFile(t, "reuniao.pdf", []byte("%PDF"))
	raw := recording(t, "memo.wav", 2)

	n := decode[gen.Note](t, a.do(voiceRequest(t, node.ID, a.token, "pt-BR", raw)), http.StatusCreated)
	if n.Kind != "voice" || n.TranscriptStatus == nil || *n.TranscriptStatus != "pending" || n.DurationMs == nil ||
		*n.DurationMs < 1900 || *n.DurationMs > 2100 || n.AudioUrl == nil || !strings.HasPrefix(*n.AudioUrl, "/v1/notes/"+n.Id.String()+"/audio?t=") {
		t.Fatalf("note = %+v", n)
	}
	if job, ok := a.h.Queue.Last(pipeline.JobNoteTranscribe); !ok || job.UniqueKey != n.Id.String() {
		t.Errorf("the voice note must enqueue its transcription: %+v %v", job, ok)
	}

	get := func(target, token, rangeHeader string) *httptest.ResponseRecorder {
		req := httptest.NewRequest("GET", target, nil)
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		if rangeHeader != "" {
			req.Header.Set("Range", rangeHeader)
		}
		rec := httptest.NewRecorder()
		a.srv.ServeHTTP(rec, req)
		if rec.Code < 300 {
			assertMatchesFileContract(t, req, rec)
		}
		return rec
	}
	audioPath := "/v1/notes/" + n.Id.String() + "/audio"
	if rec := get(*n.AudioUrl, "", ""); rec.Code != http.StatusOK || !bytes.Equal(rec.Body.Bytes(), raw) || rec.Header().Get("Content-Type") != "audio/wav" {
		t.Errorf("signed URL: status %d, %d bytes, %q", rec.Code, rec.Body.Len(), rec.Header().Get("Content-Type"))
	}
	if rec := get(audioPath, a.token, "bytes=0-99"); rec.Code != http.StatusPartialContent || !bytes.Equal(rec.Body.Bytes(), raw[:100]) {
		t.Errorf("range: status %d, %d bytes", rec.Code, rec.Body.Len())
	}
	if code := problemCode(t, get(audioPath, a.stranger(), ""), http.StatusNotFound); code != "note_not_found" {
		t.Errorf("a user without access: code %q", code)
	}
	other := decode[gen.Note](t, a.do(voiceRequest(t, node.ID, a.token, "", raw)), http.StatusCreated)
	token := (*n.AudioUrl)[strings.Index(*n.AudioUrl, "?t="):]
	if rec := get("/v1/notes/"+other.Id.String()+"/audio"+token, "", ""); rec.Code != http.StatusNotFound {
		t.Errorf("a token issued for another note: status %d", rec.Code)
	}
	// Valid tokens for the same node whose version slot is not this note's id.
	signer, owner := a.h.Env.Signer, a.h.Env.UserID
	for name, tok := range map[string]string{
		"the file's own content token": signer.Token(owner, node.ID, fileVersion.ID),
		"a token with no id":           signer.Token(owner, node.ID, uuid.Nil),
	} {
		if rec := get(audioPath+"?t="+url.QueryEscape(tok), "", ""); rec.Code != http.StatusNotFound {
			t.Errorf("%s: status %d", name, rec.Code)
		}
	}
	if rec := get(audioPath, "", ""); rec.Code != http.StatusUnauthorized {
		t.Errorf("no credentials: status %d", rec.Code)
	}

	bad := httptest.NewRequest("POST", "/v1/files/"+node.ID.String()+"/notes", strings.NewReader("--x--\r\n"))
	bad.Header.Set("Content-Type", "multipart/form-data; boundary=x")
	bad.Header.Set("Authorization", "Bearer "+a.token)
	if code := problemCode(t, a.do(bad), http.StatusUnprocessableEntity); code != "missing_audio" {
		t.Errorf("code = %q", code)
	}
}

func TestVoiceNoteLargerThanAJSONBody(t *testing.T) {
	a := newP05API(t)
	node, _ := a.h.Env.AddFile(t, "aula.pdf", []byte("%PDF"))
	raw := recording(t, "aula.wav", 15) // about 1.3 MB: more than the 1 MiB of a JSON body
	if len(raw) <= 1<<20 {
		t.Fatalf("the recording has %d bytes; the test needs more than 1 MiB", len(raw))
	}
	n := decode[gen.Note](t, a.do(voiceRequest(t, node.ID, a.token, "", raw)), http.StatusCreated)
	if n.DurationMs == nil || *n.DurationMs < 14900 || *n.DurationMs > 15100 {
		t.Errorf("note = %+v", n)
	}
}

func TestCreateNoteWithoutABody(t *testing.T) {
	a := newP05API(t)
	node, _ := a.h.Env.AddFile(t, "a.pdf", []byte("%PDF"))
	req := httptest.NewRequest("POST", "/v1/files/"+node.ID.String()+"/notes", nil)
	req.Header.Set("Authorization", "Bearer "+a.token)
	if code := problemCode(t, a.do(req), http.StatusUnprocessableEntity); code != "missing_body" {
		t.Errorf("code = %q", code)
	}
}

// Only the voice-note route, and only with a multipart body, gets the recording's limit: a client
// that labels a JSON body multipart must not lift the 1 MiB limit anywhere else, before any
// authentication.
func TestTheRecordingLimitBelongsToTheVoiceNoteRouteOnly(t *testing.T) {
	a := newP05API(t)
	node, _ := a.h.Env.AddFile(t, "a.pdf", []byte("%PDF"))
	big := `{"text":"` + strings.Repeat("a", 3<<20) + `"}`
	for _, tc := range []struct{ method, target, contentType string }{
		{"PATCH", "/v1/notes/018f3b5e-7c1a-7000-8000-000000000001", "multipart/form-data; boundary=x"},
		{"POST", "/v1/auth/login", "multipart/form-data; boundary=x"},
		{"POST", "/v1/files/" + node.ID.String() + "/notes", "application/json"},
	} {
		req := httptest.NewRequest(tc.method, tc.target, strings.NewReader(big))
		req.Header.Set("Content-Type", tc.contentType) // no credentials
		rec := httptest.NewRecorder()
		a.srv.ServeHTTP(rec, req)
		if rec.Code != http.StatusRequestEntityTooLarge {
			t.Errorf("%s %s as %s: status %d, want 413 (the body passed the 1 MiB limit)", tc.method, tc.target, tc.contentType, rec.Code)
		}
	}
}

// The language part is a BCP 47 tag of at most 64 bytes, kept in its canonical form: NUL, invalid
// UTF-8 or anything longer is 422 invalid_language.
func TestVoiceNoteLanguagePart(t *testing.T) {
	a := newP05API(t)
	node, _ := a.h.Env.AddFile(t, "reuniao.pdf", []byte("%PDF"))
	raw := recording(t, "memo.wav", 2)
	longTag := "pt-BR-x" + strings.Repeat("-aaaaaaaa", 8) // well formed, but 79 bytes
	for _, lang := range []string{"pt\x00BR", "pt\xffBR", longTag} {
		if code := problemCode(t, a.do(voiceRequest(t, node.ID, a.token, lang, raw)), http.StatusUnprocessableEntity); code != "invalid_language" {
			t.Errorf("%q: code %q", lang, code)
		}
	}
	n := decode[gen.Note](t, a.do(voiceRequest(t, node.ID, a.token, "pt_br", raw)), http.StatusCreated)
	_, hint, cleanup, err := a.h.Notes.Recording(context.Background(), n.Id)
	if err != nil || hint != "pt-BR" {
		t.Errorf("hint kept as %q (%v), want pt-BR", hint, err)
	}
	if cleanup != nil {
		cleanup()
	}
}
