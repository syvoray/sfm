// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package pipeline

import (
	"fmt"
	"math"
	"os"
	"strings"
	"time"

	"github.com/bep/imagemeta"
)

// imageFormats are the types imagemeta reads, with its format for each.
var imageFormats = map[string]imagemeta.ImageFormat{
	"image/jpeg": imagemeta.JPEG, "image/png": imagemeta.PNG, "image/tiff": imagemeta.TIFF,
	"image/webp": imagemeta.WebP, "image/heic": imagemeta.HEIF, "image/heif": imagemeta.HEIF,
	"image/avif": imagemeta.AVIF, "image/gif": imagemeta.GIF,
}

// imageInfo is what imagemeta read from an image.
type imageInfo struct {
	Width, Height       int // as stored, before the orientation
	Frames              int
	Orientation         int // 1..8, 0 when absent
	Make, Model         string
	CapturedAt          *time.Time
	Latitude, Longitude *float64
}

// readImage reads the dimensions and the EXIF metadata of an image in Go. read is false when
// imagemeta does not know the type. What was read before an error is kept.
func readImage(path, mimeType string) (info imageInfo, read bool, err error) {
	format, ok := imageFormats[mimeType]
	if !ok {
		return imageInfo{}, false, nil
	}
	f, err := os.Open(path)
	if err != nil {
		return imageInfo{}, true, err
	}
	defer func() { _ = f.Close() }()
	sources := imagemeta.EXIF | imagemeta.CONFIG
	if format == imagemeta.GIF {
		sources = imagemeta.CONFIG
	}
	var tags imagemeta.Tags
	res, err := imagemeta.Decode(imagemeta.Options{
		R: f, ImageFormat: format, Sources: sources,
		ShouldHandleTag: func(imagemeta.TagInfo) bool { return true },
		HandleTag:       func(ti imagemeta.TagInfo) error { tags.Add(ti); return nil },
		Warnf:           func(string, ...any) {},
		Timeout:         10 * time.Second,
	})
	info = imageInfo{Width: res.ImageConfig.Width, Height: res.ImageConfig.Height, Frames: res.ImageConfig.FrameCount}
	exif := tags.EXIF()
	if o, ok := intValue(exif["Orientation"].Value); ok && o >= 1 && o <= 8 {
		info.Orientation = o
	}
	info.Make = stringValue(exif["Make"].Value)
	info.Model = stringValue(exif["Model"].Value)
	info.CapturedAt = exifTime(stringValue(exif["DateTimeOriginal"].Value), stringValue(exif["OffsetTimeOriginal"].Value))
	if _, ok := exif["GPSLatitude"]; ok {
		if lat, lon, ok := latLong(tags); ok {
			info.Latitude, info.Longitude = &lat, &lon
		}
	}
	return info, true, err
}

// exifTime reads DateTimeOriginal ("2006:01:02 15:04:05") with OffsetTimeOriginal ("-03:00")
// when there is one. Without an offset it is UTC: the machine's zone must not leak into it.
func exifTime(when, offset string) *time.Time {
	if when == "" {
		return nil
	}
	const layout = "2006:01:02 15:04:05"
	var t time.Time
	var err error
	if offset != "" {
		t, err = time.Parse(layout+"-07:00", when+offset)
	} else {
		t, err = time.ParseInLocation(layout, when, time.UTC)
	}
	if err != nil {
		return nil
	}
	t = t.UTC()
	return &t
}

// latLong is Tags.GetLatLong with malformed values (it asserts their types) and positions off
// the globe turned into "no position".
func latLong(tags imagemeta.Tags) (lat, lon float64, ok bool) {
	defer func() {
		if recover() != nil {
			ok = false
		}
	}()
	lat, lon, err := tags.GetLatLong()
	if err != nil || math.IsNaN(lat) || math.IsNaN(lon) || math.Abs(lat) > 90 || math.Abs(lon) > 180 {
		return 0, 0, false
	}
	return lat, lon, true
}

func intValue(v any) (int, bool) {
	switch n := v.(type) {
	case uint8:
		return int(n), true
	case uint16:
		return int(n), true
	case uint32:
		return int(n), true
	case int:
		return n, true
	case int32:
		return int(n), true
	case int64:
		return int(n), true
	}
	return 0, false
}

func stringValue(v any) string {
	switch s := v.(type) {
	case string:
		return strings.TrimSpace(s)
	case []byte:
		return strings.TrimSpace(strings.TrimRight(string(s), "\x00"))
	case nil:
		return ""
	}
	return strings.TrimSpace(fmt.Sprint(v))
}
