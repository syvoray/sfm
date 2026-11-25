// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package extract

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// TikaTimeout bounds one request; the Tika 4 server's own per-task default is one hour.
const TikaTimeout = 5 * time.Minute

// MaxTikaInputBytes is the largest file sent to Tika: the server's default maxRequestSizeBytes.
const MaxTikaInputBytes = 1 << 30

// Bounds of what is read from Tika besides text.
const (
	tikaErrorBody = 4 << 10
	tikaMetaBody  = 8 << 20
)

// Tika talks to an Apache Tika 4.x server. It never follows redirects.
type Tika struct {
	base   string
	client *http.Client
}

// NewTika returns a client for baseURL (SFM_TIKA_URL), which must be http or https with a host.
func NewTika(baseURL string, timeout time.Duration) (*Tika, error) {
	u, err := url.Parse(baseURL)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return nil, errors.New("extract: the Tika URL must be an http or https URL with a host")
	}
	return &Tika{
		base: strings.TrimRight(baseURL, "/"),
		client: &http.Client{Timeout: timeout, CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		}},
	}, nil
}

// Text uploads the file with PUT {base}/tika/text and returns its plain text, cut at maxBytes on a
// rune boundary. 200 gives the text and 204 an empty one; 422 gives the partial text, or
// ErrUnparseable when it is blank; 413 gives ErrTooLarge; 415 gives ErrUnsupported; any other
// status gives an error naming the status and the "status" field of Tika's JSON body (the job
// retries it). A file above MaxTikaInputBytes is not sent: ErrTooLarge.
func (t *Tika) Text(ctx context.Context, path string, maxBytes int) (text string, truncated bool, err error) {
	resp, err := t.put(ctx, "/tika/text", path, "")
	if err != nil {
		return "", false, err
	}
	defer func() { _ = resp.Body.Close() }()
	switch resp.StatusCode {
	case http.StatusOK, http.StatusUnprocessableEntity:
		b, err := io.ReadAll(io.LimitReader(resp.Body, int64(maxBytes)+4))
		if err != nil {
			return "", false, fmt.Errorf("extract: tika: %w", err)
		}
		if len(b) > maxBytes {
			cut := maxBytes
			for cut > 0 && !utf8.RuneStart(b[cut]) {
				cut--
			}
			b, truncated = b[:cut], true
		}
		if resp.StatusCode == http.StatusUnprocessableEntity && strings.TrimSpace(string(b)) == "" {
			return "", false, fmt.Errorf("%w: tika could not parse it", ErrUnparseable)
		}
		return StripNUL(string(b)), truncated, nil
	case http.StatusNoContent:
		return "", false, nil
	}
	return "", false, statusError(resp)
}

// Meta uploads the file with PUT {base}/meta and Accept: application/json and returns every value
// as a list of strings: a JSON string becomes a one-element list, numbers and booleans their JSON
// text. Tika 4 answers 200 even when parsing failed (key tk:exception:container-exception); the
// metadata found so far is returned all the same.
func (t *Tika) Meta(ctx context.Context, path string) (map[string][]string, error) {
	resp, err := t.put(ctx, "/meta", path, "application/json")
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, statusError(resp)
	}
	var raw map[string]json.RawMessage
	if err := json.NewDecoder(io.LimitReader(resp.Body, tikaMetaBody)).Decode(&raw); err != nil {
		return nil, fmt.Errorf("extract: tika metadata is not a JSON object: %w", err)
	}
	out := make(map[string][]string, len(raw))
	for k, v := range raw {
		if vals := metaValues(v); len(vals) > 0 {
			out[k] = vals
		}
	}
	return out, nil
}

// metaValues is one metadata value as strings: a string as it is, a list element by element,
// anything else (numbers, booleans) as its JSON text; null is nothing.
func metaValues(v json.RawMessage) []string {
	v = bytes.TrimSpace(v)
	switch {
	case len(v) == 0 || string(v) == "null":
		return nil
	case v[0] == '"':
		var s string
		if json.Unmarshal(v, &s) != nil {
			return nil
		}
		return []string{s}
	case v[0] == '[':
		var items []json.RawMessage
		if json.Unmarshal(v, &items) != nil {
			return nil
		}
		var out []string
		for _, it := range items {
			out = append(out, metaValues(it)...)
		}
		return out
	}
	return []string{string(v)}
}

// put sends the file at path to {base}{route}. The body is the file itself, with its size and no
// Content-Type, so that Tika detects the type from the bytes. Errors never name the path.
func (t *Tika) put(ctx context.Context, route, path, accept string) (*http.Response, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("extract: cannot read the file: %w", pathless(err))
	}
	st, err := f.Stat()
	if err != nil {
		_ = f.Close()
		return nil, fmt.Errorf("extract: cannot read the file: %w", pathless(err))
	}
	if st.Size() > MaxTikaInputBytes {
		_ = f.Close()
		return nil, fmt.Errorf("%w: %d bytes, more than Tika takes", ErrTooLarge, st.Size())
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPut, t.base+route, f) // the request closes f
	if err != nil {
		_ = f.Close()
		return nil, fmt.Errorf("extract: tika request: %w", err)
	}
	req.ContentLength = st.Size()
	if accept != "" {
		req.Header.Set("Accept", accept)
	}
	resp, err := t.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("extract: tika: %w", err)
	}
	if resp.StatusCode >= 300 && resp.StatusCode < 400 {
		_ = resp.Body.Close()
		return nil, fmt.Errorf("extract: tika answered a redirect (%d), which is not followed", resp.StatusCode)
	}
	return resp, nil
}

// pathless is a file error without the path it names.
func pathless(err error) error {
	var pe *os.PathError
	if errors.As(err, &pe) {
		return pe.Err
	}
	return err
}

// statusError maps a status Text and Meta do not take: 413 ErrTooLarge, 415 ErrUnsupported, any
// other an error naming the status and the "status" field of Tika's JSON body.
func statusError(resp *http.Response) error {
	switch resp.StatusCode {
	case http.StatusRequestEntityTooLarge:
		return fmt.Errorf("%w: tika refused the size", ErrTooLarge)
	case http.StatusUnsupportedMediaType:
		return fmt.Errorf("%w: tika cannot read the type", ErrUnsupported)
	}
	b, _ := io.ReadAll(io.LimitReader(resp.Body, tikaErrorBody))
	var body struct {
		Status string `json:"status"`
	}
	if json.Unmarshal(b, &body) == nil && body.Status != "" {
		return fmt.Errorf("extract: tika answered %d: %s", resp.StatusCode, body.Status)
	}
	return fmt.Errorf("extract: tika answered %d", resp.StatusCode)
}

// DocMeta is the part of Tika's metadata that enriches the probe document.
type DocMeta struct {
	Title, Author, Application, Camera string
	Pages                              *int
	Created, Modified, CapturedAt      *time.Time
	Latitude, Longitude                *float64
}

// tikaKeys are the keys of each DocMeta field, the first present winning.
var tikaKeys = struct {
	title, author, application, pages, created, modified, captured, lat, long, make, model []string
}{
	title:       []string{"dc:title"},
	author:      []string{"dc:creator", "meta:author"},
	application: []string{"xmp:CreatorTool", "extended-properties:Application", "pdf:producer"},
	pages:       []string{"xmpTPg:NPages", "meta:page-count"},
	created:     []string{"dcterms:created"},
	modified:    []string{"dcterms:modified"},
	captured:    []string{"exif:DateTimeOriginal"},
	lat:         []string{"geo:lat"},
	long:        []string{"geo:long"},
	make:        []string{"tiff:Make"},
	model:       []string{"tiff:Model"},
}

// ParseDocMeta picks DocMeta out of Tika's metadata with the keys of tikaKeys; values that do not
// parse are left empty, and so is a position that is not two finite coordinates in range.
func ParseDocMeta(m map[string][]string) DocMeta {
	first := func(keys []string) string {
		for _, k := range keys {
			for _, v := range m[k] {
				if v = strings.TrimSpace(v); v != "" {
					return v
				}
			}
		}
		return ""
	}
	d := DocMeta{
		Title: first(tikaKeys.title), Author: first(tikaKeys.author), Application: first(tikaKeys.application),
		Camera: strings.TrimSpace(first(tikaKeys.make) + " " + first(tikaKeys.model)),
	}
	if n, err := strconv.Atoi(first(tikaKeys.pages)); err == nil && n > 0 {
		d.Pages = &n
	}
	d.Created, d.Modified, d.CapturedAt = tikaTime(first(tikaKeys.created)), tikaTime(first(tikaKeys.modified)), tikaTime(first(tikaKeys.captured))
	d.Latitude, d.Longitude = tikaFloat(first(tikaKeys.lat)), tikaFloat(first(tikaKeys.long))
	if d.Latitude == nil || d.Longitude == nil || math.Abs(*d.Latitude) > 90 || math.Abs(*d.Longitude) > 180 {
		d.Latitude, d.Longitude = nil, nil // a position is a pair of possible coordinates, or none
	}
	return d
}

// tikaTime reads time.RFC3339, or 2006-01-02T15:04:05 as UTC; anything else is nil.
func tikaTime(s string) *time.Time {
	if t, err := time.Parse(time.RFC3339, s); err == nil {
		u := t.UTC()
		return &u
	}
	if t, err := time.Parse("2006-01-02T15:04:05", s); err == nil {
		return &t
	}
	return nil
}

func tikaFloat(s string) *float64 {
	f, err := strconv.ParseFloat(s, 64)
	if err != nil || math.IsNaN(f) || math.IsInf(f, 0) { // "Infinity" from a GPS rational over zero
		return nil
	}
	return &f
}
