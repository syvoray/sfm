// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package pipeline

import (
	"fmt"
	"mime"
	"strings"

	"github.com/gabriel-vasile/mimetype"
)

const octetStream = "application/octet-stream"

// extMIME is the type of each known extension (lowercase, without the dot).
var extMIME = map[string]string{
	"txt": "text/plain", "text": "text/plain", "log": "text/plain",
	"md": "text/markdown", "markdown": "text/markdown",
	"csv": "text/csv", "tsv": "text/tab-separated-values",
	"json": "application/json", "geojson": "application/geo+json",
	"xml": "application/xml", "yaml": "application/yaml", "yml": "application/yaml", "toml": "application/toml",
	"html": "text/html", "htm": "text/html", "rtf": "text/rtf", "eml": "message/rfc822",
	"msg": "application/vnd.ms-outlook", "pdf": "application/pdf",
	"doc": "application/msword", "xls": "application/vnd.ms-excel", "ppt": "application/vnd.ms-powerpoint",
	"docx": "application/vnd.openxmlformats-officedocument.wordprocessingml.document",
	"xlsx": "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet",
	"pptx": "application/vnd.openxmlformats-officedocument.presentationml.presentation",
	"odt":  "application/vnd.oasis.opendocument.text",
	"ods":  "application/vnd.oasis.opendocument.spreadsheet",
	"odp":  "application/vnd.oasis.opendocument.presentation",
	"epub": "application/epub+zip",
	"zip":  "application/zip", "gz": "application/gzip", "tgz": "application/gzip", "tar": "application/x-tar",
	"7z": "application/x-7z-compressed", "rar": "application/vnd.rar", "bz2": "application/x-bzip2",
	"xz": "application/x-xz", "zst": "application/zstd", "iso": "application/x-iso9660-image",
	"jar": "application/java-archive", "apk": "application/vnd.android.package-archive",
	"dmg": "application/x-apple-diskimage", "sqlite": "application/vnd.sqlite3", "db": "application/vnd.sqlite3",
	"parquet": "application/vnd.apache.parquet",
	"gpx":     "application/gpx+xml", "kml": "application/vnd.google-earth.kml+xml",
	"jpg": "image/jpeg", "jpeg": "image/jpeg", "png": "image/png", "gif": "image/gif", "webp": "image/webp",
	"heic": "image/heic", "heif": "image/heif", "avif": "image/avif", "tif": "image/tiff", "tiff": "image/tiff",
	"bmp": "image/bmp", "svg": "image/svg+xml",
	"mp4": "video/mp4", "m4v": "video/mp4", "mov": "video/quicktime", "mkv": "video/x-matroska",
	"webm": "video/webm", "avi": "video/x-msvideo",
	"mp3": "audio/mpeg", "m4a": "audio/mp4", "wav": "audio/wav", "flac": "audio/flac", "ogg": "audio/ogg",
	"oga": "audio/ogg", "opus": "audio/opus", "aac": "audio/aac",
	"go": "text/x-go", "py": "text/x-python", "js": "text/javascript", "mjs": "text/javascript",
	"ts": "text/x-typescript", "tsx": "text/x-typescript", "jsx": "text/javascript",
	"java": "text/x-java", "kt": "text/x-kotlin", "swift": "text/x-swift", "c": "text/x-c", "h": "text/x-c",
	"cc": "text/x-c++", "cpp": "text/x-c++", "hpp": "text/x-c++", "cs": "text/x-csharp", "rb": "text/x-ruby",
	"php": "text/x-php", "rs": "text/x-rust", "sh": "text/x-shellscript", "bash": "text/x-shellscript",
	"zsh": "text/x-shellscript", "ps1": "text/x-powershell", "sql": "application/sql", "css": "text/css",
	"scss": "text/x-scss", "dart": "text/x-dart", "lua": "text/x-lua", "r": "text/x-r", "scala": "text/x-scala",
	"vue": "text/x-vue",
}

func setOf(items ...string) map[string]bool {
	m := make(map[string]bool, len(items))
	for _, s := range items {
		m[s] = true
	}
	return m
}

var (
	ooxmlMIMEs = []string{
		"application/vnd.openxmlformats-officedocument.wordprocessingml.document",
		"application/vnd.openxmlformats-officedocument.spreadsheetml.sheet",
		"application/vnd.openxmlformats-officedocument.presentationml.presentation",
	}
	odfMIMEs = []string{
		"application/vnd.oasis.opendocument.text",
		"application/vnd.oasis.opendocument.spreadsheet",
		"application/vnd.oasis.opendocument.presentation",
	}
	textualMIMEs = setOf("application/json", "application/xml", "application/yaml", "application/toml",
		"application/sql", "message/rfc822")
	zipBasedMIMEs = setOf(append(append([]string{"application/epub+zip", "application/java-archive",
		"application/vnd.android.package-archive"}, ooxmlMIMEs...), odfMIMEs...)...)
	oleMIMEs = setOf("application/msword", "application/vnd.ms-excel", "application/vnd.ms-powerpoint",
		"application/vnd.ms-outlook")
	xmlBasedMIMEs = setOf("image/svg+xml", "application/gpx+xml", "application/vnd.google-earth.kml+xml")
)

// refines reports whether byExt, the type of the extension, may replace detected, a generic type
// read from the content: only when it is a more precise type of the same family.
func refines(detected, byExt string) bool {
	switch detected {
	case octetStream:
		return true
	case "text/plain":
		return strings.HasPrefix(byExt, "text/") || textualMIMEs[byExt]
	case "application/zip":
		return zipBasedMIMEs[byExt]
	case "application/x-ole-storage":
		return oleMIMEs[byExt]
	case "text/xml", "application/xml":
		return xmlBasedMIMEs[byExt]
	}
	return false
}

// TypeByExtension is the MIME type of the extension table (lowercase extension, no dot), or
// application/octet-stream: what DetectType returns for an empty file.
func TypeByExtension(ext string) string {
	if t, ok := extMIME[ext]; ok {
		return t
	}
	return octetStream
}

// DetectType returns the real MIME type, without parameters, from the first bytes of path and
// its extension (lowercase, no dot). An empty file is typed by its extension alone.
func DetectType(path, ext string, size int64) (string, error) {
	if size == 0 {
		return TypeByExtension(ext), nil
	}
	byExt := extMIME[ext]
	m, err := mimetype.DetectFile(path)
	if err != nil {
		return "", fmt.Errorf("pipeline: detect the file type: %w", err)
	}
	detected, _, err := mime.ParseMediaType(m.String())
	if err != nil {
		detected = strings.TrimSpace(strings.SplitN(m.String(), ";", 2)[0])
	}
	if byExt != "" && refines(detected, byExt) {
		return byExt, nil
	}
	return detected, nil
}

var (
	documentMIMEs = setOf(append(append([]string{"application/pdf", "application/msword",
		"application/vnd.ms-excel", "application/vnd.ms-powerpoint", "application/vnd.ms-outlook", "text/rtf",
		"application/rtf", "application/epub+zip", "text/html", "application/xhtml+xml", "text/markdown",
		"message/rfc822"}, ooxmlMIMEs...), odfMIMEs...)...)
	archiveMIMEs = setOf("application/zip", "application/gzip", "application/x-tar", "application/x-7z-compressed",
		"application/vnd.rar", "application/x-rar-compressed", "application/x-bzip2", "application/x-xz",
		"application/zstd", "application/x-iso9660-image", "application/java-archive",
		"application/vnd.android.package-archive", "application/x-apple-diskimage")
	dataMIMEs = setOf("text/csv", "text/tab-separated-values", "application/json", "application/geo+json",
		"application/xml", "text/xml", "application/yaml", "application/toml", "application/vnd.sqlite3",
		"application/x-sqlite3", "application/vnd.apache.parquet", "application/gpx+xml",
		"application/vnd.google-earth.kml+xml")
	codeMIMEs = setOf("text/javascript", "text/css", "application/sql", "application/javascript")
)

// MediaKind classifies into document, image, audio, video, archive, code, data or other (spec §10).
func MediaKind(mime, ext string) string {
	_ = ext // the type already carries what the extension could tell
	switch {
	case strings.HasPrefix(mime, "image/"):
		return "image"
	case strings.HasPrefix(mime, "video/"):
		return "video"
	case strings.HasPrefix(mime, "audio/"):
		return "audio"
	case documentMIMEs[mime]:
		return "document"
	case archiveMIMEs[mime]:
		return "archive"
	case dataMIMEs[mime]:
		return "data"
	case strings.HasPrefix(mime, "text/x-") || codeMIMEs[mime]:
		return "code"
	case mime == "text/plain":
		return "document"
	}
	return "other"
}
