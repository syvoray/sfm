// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package pipeline_test

import (
	"archive/zip"
	"bytes"
	"math/rand/v2"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/syvoray/sfm/server/internal/pipeline"
	"github.com/syvoray/sfm/server/internal/testutil/samples"
)

func writeTemp(t *testing.T, name string, b []byte) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(p, b, 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func zipOf(t *testing.T, names ...string) []byte {
	t.Helper()
	var b bytes.Buffer
	w := zip.NewWriter(&b)
	for _, n := range names {
		f, err := w.Create(n)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = f.Write([]byte("<x/>"))
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func noise(n int) []byte {
	r := rand.New(rand.NewPCG(1, 2))
	b := make([]byte, n)
	for i := range b {
		b[i] = byte(r.Uint32())
	}
	return b
}

func TestDetectTypeAndMediaKind(t *testing.T) {
	docx := zipOf(t, "[Content_Types].xml", "_rels/.rels", "word/document.xml")
	cases := []struct {
		name       string
		content    []byte
		mime, kind string
	}{
		{"photo.png", samples.PNG(8, 8), "image/png", "image"},
		{"photo.jpg", samples.JPEG(8, 8), "image/jpeg", "image"},
		{"photo.jpg.png", samples.JPEG(8, 8), "image/jpeg", "image"}, // the bytes win over the name
		{"fake.jpg", []byte("hello, I am text\n"), "text/plain", "document"},
		{"doc.pdf", samples.PDF(1, "t", "a"), "application/pdf", "document"},
		{"report.docx", docx, "application/vnd.openxmlformats-officedocument.wordprocessingml.document", "document"},
		{"a.zip", zipOf(t, "a.txt"), "application/zip", "archive"},
		{"main.go", []byte("package main\n\nfunc main() {}\n"), "text/x-go", "code"},
		{"run.sh", []byte("#!/bin/sh\necho hi\n"), "text/x-shellscript", "code"},
		{"conf.yaml", []byte("a: 1\nb: [2, 3]\n"), "application/yaml", "data"},
		{"t.csv", []byte("a,b\n1,2\n"), "text/csv", "data"},
		{"d.json", []byte(`{"a": 1}`), "application/json", "data"},
		{"readme.md", []byte("# Title\n\nText.\n"), "text/markdown", "document"},
		{"page.html", []byte("<!DOCTYPE html><html><body>x</body></html>"), "text/html", "document"},
		{"blob.bin", noise(4096), "application/octet-stream", "other"},
		{"damaged.docx", noise(4096), "application/vnd.openxmlformats-officedocument.wordprocessingml.document", "document"},
		{"empty.txt", nil, "text/plain", "document"},
		{"empty.bin", nil, "application/octet-stream", "other"},
	}
	for _, c := range cases {
		ext := strings.ToLower(strings.TrimPrefix(filepath.Ext(c.name), "."))
		mime, err := pipeline.DetectType(writeTemp(t, c.name, c.content), ext, int64(len(c.content)))
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		if kind := pipeline.MediaKind(mime, ext); mime != c.mime || kind != c.kind {
			t.Errorf("%s: got %s/%s, want %s/%s", c.name, mime, kind, c.mime, c.kind)
		}
	}
}

func TestTypeByExtension(t *testing.T) {
	for ext, want := range map[string]string{
		"pdf": "application/pdf", "jpg": "image/jpeg", "mp3": "audio/mpeg", "go": "text/x-go",
		"": "application/octet-stream", "xyz": "application/octet-stream",
	} {
		if got := pipeline.TypeByExtension(ext); got != want {
			t.Errorf("%q: %s, want %s", ext, got, want)
		}
		// An empty file is typed by the same table.
		if got, err := pipeline.DetectType(writeTemp(t, "f."+ext, nil), ext, 0); err != nil || got != want {
			t.Errorf("DetectType of an empty .%s file: %s, %v", ext, got, err)
		}
	}
}
