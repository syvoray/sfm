// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package extract_test

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/syvoray/sfm/server/internal/extract"
	"github.com/syvoray/sfm/server/internal/testutil/samples"
)

func fakeTika(t *testing.T, h http.HandlerFunc) *extract.Tika {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	tk, err := extract.NewTika(srv.URL, 5*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	return tk
}

func TestTikaTextSendsTheFileToTikaText(t *testing.T) {
	path := writeTemp(t, []byte("DOCX BYTES"))
	var method, urlPath, body string
	tk := fakeTika(t, func(w http.ResponseWriter, r *http.Request) {
		method, urlPath = r.Method, r.URL.Path
		b, _ := io.ReadAll(r.Body)
		body = string(b)
		_, _ = io.WriteString(w, "Relatório anual\n\nFinanças\n")
	})
	text, truncated, err := tk.Text(context.Background(), path, extract.MaxTextBytes)
	if err != nil || truncated || text != "Relatório anual\n\nFinanças\n" {
		t.Fatalf("text=%q truncated=%v err=%v", text, truncated, err)
	}
	if method != http.MethodPut || urlPath != "/tika/text" || body != "DOCX BYTES" {
		t.Errorf("request = %s %s %q", method, urlPath, body)
	}
}

func TestTikaStatusMapping(t *testing.T) {
	cases := []struct {
		status   int
		body     string
		wantText string
		wantErr  error // nil with wantFail means "some other error", retried by the job
		wantFail bool
		wantMsg  string
	}{
		{200, "ok text", "ok text", nil, false, ""},
		{204, "", "", nil, false, ""},
		{422, "partial text", "partial text", nil, false, ""},
		{422, "  \n", "", extract.ErrUnparseable, true, ""},
		{413, `{"status":"PAYLOAD_LIMIT_EXCEEDED"}`, "", extract.ErrTooLarge, true, ""},
		{415, "", "", extract.ErrUnsupported, true, ""},
		{503, `{"status":"TIMEOUT"}`, "", nil, true, "TIMEOUT"},
		{429, `{"status":"CLIENT_UNAVAILABLE_WITHIN_MS"}`, "", nil, true, "CLIENT_UNAVAILABLE_WITHIN_MS"},
		{400, `{"status":"BAD_REQUEST"}`, "", nil, true, "BAD_REQUEST"},
		{500, "not json", "", nil, true, "500"},
	}
	path := writeTemp(t, []byte("x"))
	for _, tc := range cases {
		t.Run(strconv.Itoa(tc.status)+" "+tc.body, func(t *testing.T) {
			tk := fakeTika(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(tc.status)
				_, _ = io.WriteString(w, tc.body)
			})
			text, _, err := tk.Text(context.Background(), path, extract.MaxTextBytes)
			if !tc.wantFail {
				if err != nil || text != tc.wantText {
					t.Errorf("text=%q err=%v, want %q", text, err, tc.wantText)
				}
				return
			}
			if err == nil {
				t.Fatal("want an error")
			}
			if tc.wantErr != nil && !errors.Is(err, tc.wantErr) {
				t.Errorf("err = %v, want %v", err, tc.wantErr)
			}
			if tc.wantErr == nil {
				for _, sentinel := range []error{extract.ErrUnparseable, extract.ErrTooLarge, extract.ErrUnsupported} {
					if errors.Is(err, sentinel) {
						t.Errorf("status %d must be retried, not %v", tc.status, sentinel)
					}
				}
				if !strings.Contains(err.Error(), strconv.Itoa(tc.status)) || !strings.Contains(err.Error(), tc.wantMsg) {
					t.Errorf("err %q must name the status and %q", err, tc.wantMsg)
				}
			}
			if strings.Contains(err.Error(), path) {
				t.Errorf("err leaks the file path: %v", err)
			}
		})
	}
}

func TestTikaTextTruncatesOnRuneBoundary(t *testing.T) {
	tk := fakeTika(t, func(w http.ResponseWriter, r *http.Request) { _, _ = io.WriteString(w, strings.Repeat("ação ", 100)) })
	text, truncated, err := tk.Text(context.Background(), writeTemp(t, []byte("x")), 9)
	if err != nil || !truncated || text != "ação a" {
		t.Errorf("text=%q truncated=%v err=%v", text, truncated, err)
	}
}

func TestTikaNeverFollowsRedirects(t *testing.T) {
	var hit atomic.Bool
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { hit.Store(true) }))
	defer other.Close()
	tk := fakeTika(t, func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, other.URL+"/tika/text", http.StatusTemporaryRedirect)
	})
	if _, _, err := tk.Text(context.Background(), writeTemp(t, []byte("x")), extract.MaxTextBytes); err == nil {
		t.Error("a redirect must be an error")
	}
	if hit.Load() {
		t.Error("the client followed the redirect")
	}
}

func TestTikaMetaNormalisesValues(t *testing.T) {
	var accept, urlPath string
	tk := fakeTika(t, func(w http.ResponseWriter, r *http.Request) {
		accept, urlPath = r.Header.Get("Accept"), r.URL.Path
		_, _ = io.WriteString(w, `{"dc:title":"Rental contract","dc:creator":["Ana Souza","Bruno"],"xmpTPg:NPages":"3","pdf:encrypted":false,"meta:word-count":12}`)
	})
	m, err := tk.Meta(context.Background(), writeTemp(t, []byte("%PDF")))
	if err != nil {
		t.Fatal(err)
	}
	want := map[string][]string{
		"dc:title": {"Rental contract"}, "dc:creator": {"Ana Souza", "Bruno"}, "xmpTPg:NPages": {"3"},
		"pdf:encrypted": {"false"}, "meta:word-count": {"12"},
	}
	if !reflect.DeepEqual(m, want) || accept != "application/json" || urlPath != "/meta" {
		t.Errorf("meta = %v, accept %q, path %q", m, accept, urlPath)
	}
}

func TestParseDocMeta(t *testing.T) {
	got := extract.ParseDocMeta(map[string][]string{
		"dc:title": {"Rental contract"}, "meta:author": {"ignored, dc:creator wins"}, "dc:creator": {"Ana Souza"},
		"xmp:CreatorTool": {"Writer"}, "xmpTPg:NPages": {"3"},
		"dcterms:created": {"2024-03-15T12:00:00Z"}, "dcterms:modified": {"not a date"},
		"exif:DateTimeOriginal": {"2023-07-01T10:20:30"}, "geo:lat": {"-23.55"}, "geo:long": {"-46.63"},
		"tiff:Make": {"Canon"}, "tiff:Model": {"EOS R6"},
	})
	if got.Title != "Rental contract" || got.Author != "Ana Souza" || got.Application != "Writer" || got.Camera != "Canon EOS R6" {
		t.Errorf("strings = %+v", got)
	}
	if got.Pages == nil || *got.Pages != 3 || got.Modified != nil {
		t.Errorf("pages %v modified %v", got.Pages, got.Modified)
	}
	if got.Created == nil || !got.Created.Equal(time.Date(2024, 3, 15, 12, 0, 0, 0, time.UTC)) ||
		got.CapturedAt == nil || !got.CapturedAt.Equal(time.Date(2023, 7, 1, 10, 20, 30, 0, time.UTC)) {
		t.Errorf("dates created %v captured %v", got.Created, got.CapturedAt)
	}
	if got.Latitude == nil || *got.Latitude != -23.55 || got.Longitude == nil || *got.Longitude != -46.63 {
		t.Errorf("location %v %v", got.Latitude, got.Longitude)
	}
}

func TestNewTikaRejectsBadURL(t *testing.T) {
	for _, u := range []string{"tika:9998", "ftp://tika:9998", "http://"} {
		if _, err := extract.NewTika(u, time.Second); err == nil {
			t.Errorf("NewTika(%q) must fail", u)
		}
	}
}

// TestTikaLive runs against a real server: SFM_TEST_TIKA_URL=http://127.0.0.1:9998.
func TestTikaLive(t *testing.T) {
	base := os.Getenv("SFM_TEST_TIKA_URL")
	if base == "" {
		t.Skip("SFM_TEST_TIKA_URL is not set")
	}
	dir := t.TempDir()
	if err := samples.WriteAll(dir); err != nil {
		t.Fatal(err)
	}
	tk, err := extract.NewTika(base, extract.TikaTimeout)
	if err != nil {
		t.Fatal(err)
	}
	text, _, err := tk.Text(context.Background(), filepath.Join(dir, "report.docx"), extract.MaxTextBytes)
	if err != nil || !strings.Contains(text, "Relatório anual") || !strings.Contains(text, "A receita cresceu 12% em 2024.") {
		t.Errorf("docx text = %q, %v", text, err)
	}
	m, err := tk.Meta(context.Background(), filepath.Join(dir, "mixed.pdf"))
	if err != nil {
		t.Fatal(err)
	}
	if dm := extract.ParseDocMeta(m); dm.Title != "Rental contract" || dm.Author != "Ana Souza" || dm.Pages == nil || *dm.Pages != 3 {
		t.Errorf("pdf meta = %+v from %v", dm, m)
	}
	if _, _, err := tk.Text(context.Background(), filepath.Join(dir, "garbage.docx"), extract.MaxTextBytes); err != nil && !errors.Is(err, extract.ErrUnparseable) {
		t.Errorf("garbage.docx: err = %v, want nil or ErrUnparseable", err)
	}
}

func TestParseDocMetaRefusesImpossibleCoordinates(t *testing.T) {
	for _, pair := range [][2]string{{"Infinity", "-46.63"}, {"NaN", "-46.63"}, {"91", "-46.63"}, {"-23.55", "-181"}, {"-23.55", ""}} {
		m := extract.ParseDocMeta(map[string][]string{"geo:lat": {pair[0]}, "geo:long": {pair[1]}})
		if m.Latitude != nil || m.Longitude != nil {
			t.Errorf("lat %q long %q gave %v %v, want no position", pair[0], pair[1], m.Latitude, m.Longitude)
		}
	}
	if m := extract.ParseDocMeta(map[string][]string{"geo:lat": {"-23.55"}, "geo:long": {"-46.63"}}); m.Latitude == nil || *m.Longitude != -46.63 {
		t.Errorf("a real position was dropped: %v %v", m.Latitude, m.Longitude)
	}
}
