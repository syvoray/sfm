// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

// Package samples generates the files the worker tests inspect: pictures whose quadrants show
// how they were turned, JPEGs with EXIF, PDFs, and (with ffmpeg) video and audio. Nothing is
// downloaded.
package samples

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"math"
	"strings"
	"testing"
)

// Quadrant colours of the test picture: top-left red, top-right green, bottom-left blue, bottom-right white.
var (
	Red   = color.RGBA{R: 255, A: 255}
	Green = color.RGBA{G: 255, A: 255}
	Blue  = color.RGBA{B: 255, A: 255}
	White = color.RGBA{R: 255, G: 255, B: 255, A: 255}
)

// Quadrants draws the test picture.
func Quadrants(w, h int) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			var c color.RGBA
			switch {
			case x < w/2 && y < h/2:
				c = Red
			case y < h/2:
				c = Green
			case x < w/2:
				c = Blue
			default:
				c = White
			}
			img.SetRGBA(x, y, c)
		}
	}
	return img
}

// PNG is the test picture as PNG.
func PNG(w, h int) []byte { return encodePNG(Quadrants(w, h)) }

// TransparentPNG is fully transparent except for an opaque red top-left quadrant.
func TransparentPNG(w, h int) []byte {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h/2; y++ {
		for x := 0; x < w/2; x++ {
			img.SetRGBA(x, y, Red)
		}
	}
	return encodePNG(img)
}

// JPEG is the test picture as JPEG, quality 95.
func JPEG(w, h int) []byte {
	var b bytes.Buffer
	if err := jpeg.Encode(&b, Quadrants(w, h), &jpeg.Options{Quality: 95}); err != nil {
		panic("samples: encode JPEG: " + err.Error())
	}
	return b.Bytes()
}

func encodePNG(img image.Image) []byte {
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		panic("samples: encode PNG: " + err.Error())
	}
	return b.Bytes()
}

// EXIF is what JPEGWithEXIF writes into an APP1 segment right after SOI. Zero fields are left out.
type EXIF struct {
	Orientation        int // 1..8
	Make, Model        string
	DateTimeOriginal   string // "2024:05:06 07:08:09"
	OffsetTimeOriginal string // "-03:00"
	HasGPS             bool
	Latitude           float64 // negative is south
	Longitude          float64 // negative is west
}

// JPEGWithEXIF is JPEG(w, h) with e as an EXIF segment.
func JPEGWithEXIF(w, h int, e EXIF) []byte {
	tiff := exifTIFF(e)
	seg := make([]byte, 0, 4+6+len(tiff))
	seg = append(seg, 0xFF, 0xE1)
	seg = binary.BigEndian.AppendUint16(seg, uint16(2+6+len(tiff)))
	seg = append(seg, "Exif\x00\x00"...)
	seg = append(seg, tiff...)
	j := JPEG(w, h)
	out := make([]byte, 0, len(j)+len(seg))
	out = append(out, j[:2]...) // SOI
	out = append(out, seg...)
	return append(out, j[2:]...)
}

// TIFF field types.
const (
	typeASCII    = 2
	typeShort    = 3
	typeLong     = 4
	typeRational = 5
)

type tiffEntry struct {
	tag, typ uint16
	count    uint32
	data     []byte // the value, little-endian; inline when 4 bytes or less
}

func ascii(tag uint16, s string) tiffEntry {
	return tiffEntry{tag: tag, typ: typeASCII, count: uint32(len(s) + 1), data: append([]byte(s), 0)}
}

func long(tag uint16, v uint32) tiffEntry {
	return tiffEntry{tag: tag, typ: typeLong, count: 1, data: binary.LittleEndian.AppendUint32(nil, v)}
}

// dms is a coordinate as three RATIONALs: degrees, minutes and seconds (in hundredths).
func dms(tag uint16, deg float64) tiffEntry {
	deg = math.Abs(deg)
	d := math.Floor(deg)
	m := math.Floor((deg - d) * 60)
	s := ((deg-d)*60 - m) * 60
	var b []byte
	for _, r := range [][2]uint32{{uint32(d), 1}, {uint32(m), 1}, {uint32(math.Round(s * 100)), 100}} {
		b = binary.LittleEndian.AppendUint32(b, r[0])
		b = binary.LittleEndian.AppendUint32(b, r[1])
	}
	return tiffEntry{tag: tag, typ: typeRational, count: 3, data: b}
}

// exifTIFF lays out a little-endian TIFF: IFD0, then the Exif IFD, then the GPS IFD.
func exifTIFF(e EXIF) []byte {
	var exifIFD, gpsIFD []tiffEntry
	if e.DateTimeOriginal != "" {
		exifIFD = append(exifIFD, ascii(0x9003, e.DateTimeOriginal))
	}
	if e.OffsetTimeOriginal != "" {
		exifIFD = append(exifIFD, ascii(0x9011, e.OffsetTimeOriginal))
	}
	if e.HasGPS {
		latRef, lonRef := "N", "E"
		if e.Latitude < 0 {
			latRef = "S"
		}
		if e.Longitude < 0 {
			lonRef = "W"
		}
		gpsIFD = []tiffEntry{ascii(1, latRef), dms(2, e.Latitude), ascii(3, lonRef), dms(4, e.Longitude)}
	}
	ifd0 := func(exifAt, gpsAt uint32) []tiffEntry {
		var es []tiffEntry
		if e.Make != "" {
			es = append(es, ascii(0x010F, e.Make))
		}
		if e.Model != "" {
			es = append(es, ascii(0x0110, e.Model))
		}
		if e.Orientation != 0 {
			es = append(es, tiffEntry{tag: 0x0112, typ: typeShort, count: 1, data: binary.LittleEndian.AppendUint16(nil, uint16(e.Orientation))})
		}
		if len(exifIFD) > 0 {
			es = append(es, long(0x8769, exifAt))
		}
		if len(gpsIFD) > 0 {
			es = append(es, long(0x8825, gpsAt))
		}
		return es
	}
	// The pointers are inline LONGs, so IFD0's length does not depend on their values.
	const ifd0At = 8
	exifAt := uint32(ifd0At + len(ifdBytes(ifd0At, ifd0(0, 0))))
	gpsAt := exifAt
	if len(exifIFD) > 0 {
		gpsAt += uint32(len(ifdBytes(exifAt, exifIFD)))
	}
	out := []byte{'I', 'I', 42, 0}
	out = binary.LittleEndian.AppendUint32(out, ifd0At)
	out = append(out, ifdBytes(ifd0At, ifd0(exifAt, gpsAt))...)
	if len(exifIFD) > 0 {
		out = append(out, ifdBytes(exifAt, exifIFD)...)
	}
	if len(gpsIFD) > 0 {
		out = append(out, ifdBytes(gpsAt, gpsIFD)...)
	}
	return out
}

// ifdBytes is one IFD at absolute offset at: the entry table, a zero next-IFD offset, and the
// values longer than 4 bytes after it, each at an even offset.
func ifdBytes(at uint32, entries []tiffEntry) []byte {
	dataAt := at + uint32(2+12*len(entries)+4)
	table := binary.LittleEndian.AppendUint16(nil, uint16(len(entries)))
	var data []byte
	for _, e := range entries {
		table = binary.LittleEndian.AppendUint16(table, e.tag)
		table = binary.LittleEndian.AppendUint16(table, e.typ)
		table = binary.LittleEndian.AppendUint32(table, e.count)
		if len(e.data) <= 4 {
			v := make([]byte, 4)
			copy(v, e.data)
			table = append(table, v...)
			continue
		}
		table = binary.LittleEndian.AppendUint32(table, dataAt+uint32(len(data)))
		data = append(data, e.data...)
		if len(data)%2 == 1 {
			data = append(data, 0)
		}
	}
	table = binary.LittleEndian.AppendUint32(table, 0)
	return append(table, data...)
}

// PDF is a minimal, valid PDF 1.4 with pages US Letter pages showing "Page N of M", and the
// Title, Author and CreationDate D:20240506070809Z in the information dictionary.
func PDF(pages int, title, author string) []byte {
	var objs []string
	kids := make([]string, pages)
	for i := range kids {
		kids[i] = fmt.Sprintf("%d 0 R", 4+2*i)
	}
	objs = append(objs,
		"<< /Type /Catalog /Pages 2 0 R >>",
		fmt.Sprintf("<< /Type /Pages /Kids [%s] /Count %d >>", strings.Join(kids, " "), pages),
		"<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>",
	)
	for i := 0; i < pages; i++ {
		content := fmt.Sprintf("BT /F1 24 Tf 72 700 Td (Page %d of %d) Tj ET", i+1, pages)
		objs = append(objs,
			fmt.Sprintf("<< /Type /Page /Parent 2 0 R /MediaBox [0 0 612 792] /Resources << /Font << /F1 3 0 R >> >> /Contents %d 0 R >>", 5+2*i),
			fmt.Sprintf("<< /Length %d >>\nstream\n%s\nendstream", len(content), content),
		)
	}
	info := len(objs) + 1
	objs = append(objs, fmt.Sprintf("<< /Title (%s) /Author (%s) /CreationDate (D:20240506070809Z) >>", title, author))
	var b bytes.Buffer
	b.WriteString("%PDF-1.4\n")
	offsets := make([]int, len(objs))
	for i, o := range objs {
		offsets[i] = b.Len()
		fmt.Fprintf(&b, "%d 0 obj\n%s\nendobj\n", i+1, o)
	}
	xref := b.Len()
	fmt.Fprintf(&b, "xref\n0 %d\n0000000000 65535 f \n", len(objs)+1)
	for _, off := range offsets {
		fmt.Fprintf(&b, "%010d 00000 n \n", off)
	}
	fmt.Fprintf(&b, "trailer\n<< /Size %d /Root 1 0 R /Info %d 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(objs)+1, info, xref)
	return b.Bytes()
}

// Corners decodes a PNG or JPEG and names the colour at the centre of each quadrant (TL, TR, BL,
// BR) as "red", "green", "blue", "white", "black", "transparent" or "rgb(r,g,b)".
func Corners(t testing.TB, img []byte) (w, h int, colours [4]string) {
	t.Helper()
	m, _, err := image.Decode(bytes.NewReader(img))
	if err != nil {
		t.Fatalf("samples: decode: %v", err)
	}
	b := m.Bounds()
	w, h = b.Dx(), b.Dy()
	points := [4][2]int{{w / 4, h / 4}, {3 * w / 4, h / 4}, {w / 4, 3 * h / 4}, {3 * w / 4, 3 * h / 4}}
	for i, p := range points {
		colours[i] = name(m.At(b.Min.X+p[0], b.Min.Y+p[1]))
	}
	return w, h, colours
}

func name(c color.Color) string {
	r16, g16, b16, a16 := c.RGBA()
	r, g, b, a := r16>>8, g16>>8, b16>>8, a16>>8
	if a < 30 {
		return "transparent"
	}
	hi := func(v uint32) bool { return v > 180 }
	lo := func(v uint32) bool { return v < 80 }
	switch {
	case hi(r) && lo(g) && lo(b):
		return "red"
	case lo(r) && hi(g) && lo(b):
		return "green"
	case lo(r) && lo(g) && hi(b):
		return "blue"
	case hi(r) && hi(g) && hi(b):
		return "white"
	case lo(r) && lo(g) && lo(b):
		return "black"
	}
	return fmt.Sprintf("rgb(%d,%d,%d)", r, g, b)
}
