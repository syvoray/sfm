// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package pipeline

import (
	"math"
	"reflect"
	"testing"
	"time"
)

const ffprobeRotated = `{"streams":[
 {"codec_type":"video","codec_name":"mpeg4","width":120,"height":80,"avg_frame_rate":"10/1",
  "disposition":{"attached_pic":0},"side_data_list":[{"side_data_type":"Display Matrix","rotation":-90}]},
 {"codec_type":"audio","codec_name":"aac","sample_rate":"44100","channels":1,"avg_frame_rate":"0/0","disposition":{"attached_pic":0}},
 {"codec_type":"video","codec_name":"mjpeg","width":600,"height":600,"disposition":{"attached_pic":1}}],
 "format":{"format_name":"mov,mp4,m4a,3gp,3g2,mj2","duration":"2.000000","bit_rate":"87492",
  "tags":{"creation_time":"2024-05-06T07:08:09.000000Z","location":"+37.3349-122.0090/","TITLE":"Clip"}}}`

func TestParseFFprobe(t *testing.T) {
	m, err := parseFFprobe([]byte(ffprobeRotated))
	if err != nil {
		t.Fatal(err)
	}
	if *m.DurationMS != 2000 || *m.Width != 80 || *m.Height != 120 || m.Rotation != 270 || !m.HasVideo || !m.HasAudio {
		t.Errorf("media = %+v", m)
	}
	if !m.CapturedAt.Equal(time.Date(2024, 5, 6, 7, 8, 9, 0, time.UTC)) || math.Abs(*m.Latitude-37.3349) > 1e-6 || math.Abs(*m.Longitude+122.009) > 1e-6 {
		t.Errorf("when/where = %v %v %v", m.CapturedAt, *m.Latitude, *m.Longitude)
	}
	want := map[string]any{"format": "mov,mp4,m4a,3gp,3g2,mj2", "video_codec": "mpeg4", "audio_codec": "aac", "frame_rate": 10.0,
		"sample_rate": 44100, "channels": 1, "bit_rate": int64(87492), "rotation": 270, "title": "Clip"}
	if !reflect.DeepEqual(m.Extra, want) {
		t.Errorf("extra = %#v\nwant    %#v", m.Extra, want)
	}
	if _, err := parseFFprobe([]byte(`{}`)); err != nil {
		t.Errorf("empty output must parse: %v", err)
	}
}

const pdfinfoOutput = `Title:           Sample title
Author:          Sample author
CreationDate:    2024-05-06T07:08:09Z
Tagged:          no
UserProperties:  no
Suspects:        no
Form:            none
JavaScript:      no
Pages:           3
Encrypted:       no
Page size:       612 x 792 pts (letter)
Page rot:        0
File size:       1251 bytes
Optimized:       no
PDF version:     1.4
`

func TestParsePDFInfo(t *testing.T) {
	got := parsePDFInfo(pdfinfoOutput)
	want := pdfInfo{Pages: 3, Title: "Sample title", Author: "Sample author", Created: "2024-05-06T07:08:09Z"}
	if got != want {
		t.Errorf("got %+v\nwant %+v", got, want)
	}
	if enc := parsePDFInfo("Pages: 1\nEncrypted:       yes (print:yes copy:no change:no addNotes:no algorithm:AES)\n"); !enc.Encrypted || enc.Pages != 1 {
		t.Errorf("encrypted = %+v", enc)
	}
}

func TestParseISO6709(t *testing.T) {
	cases := []struct {
		in       string
		lat, lon float64
		ok       bool
	}{
		{"+37.3349-122.0090/", 37.3349, -122.009, true},
		{"-23.5505-046.6333+760.000/", -23.5505, -46.6333, true},
		{"+48.8577+002.2950/", 48.8577, 2.295, true},
		{"somewhere", 0, 0, false},
		{"+91.0000+000.0000/", 0, 0, false},
	}
	for _, c := range cases {
		lat, lon, ok := parseISO6709(c.in)
		if ok != c.ok || (ok && (math.Abs(lat-c.lat) > 1e-6 || math.Abs(lon-c.lon) > 1e-6)) {
			t.Errorf("%q: %v %v %v", c.in, lat, lon, ok)
		}
	}
}
