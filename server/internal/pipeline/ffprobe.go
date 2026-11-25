// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package pipeline

import (
	"encoding/json"
	"math"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// mediaInfo is what ffprobe told about a file.
type mediaInfo struct {
	DurationMS          *int64
	Width, Height       *int // as displayed (swapped for 90 and 270)
	Rotation            int  // 0, 90, 180 or 270, counter-clockwise
	HasAudio, HasVideo  bool // attached pictures (cover art) are not video
	CapturedAt          *time.Time
	Latitude, Longitude *float64
	Extra               map[string]any
}

type ffprobeStream struct {
	CodecType    string `json:"codec_type"`
	CodecName    string `json:"codec_name"`
	Width        int    `json:"width"`
	Height       int    `json:"height"`
	AvgFrameRate string `json:"avg_frame_rate"`
	SampleRate   string `json:"sample_rate"`
	Channels     int    `json:"channels"`
	Disposition  struct {
		AttachedPic int `json:"attached_pic"`
	} `json:"disposition"`
	SideDataList []struct {
		SideDataType string   `json:"side_data_type"`
		Rotation     *float64 `json:"rotation"`
	} `json:"side_data_list"`
	Tags map[string]string `json:"tags"`
}

type ffprobeOutput struct {
	Streams []ffprobeStream `json:"streams"`
	Format  struct {
		FormatName string            `json:"format_name"`
		Duration   string            `json:"duration"`
		BitRate    string            `json:"bit_rate"`
		Tags       map[string]string `json:"tags"`
	} `json:"format"`
}

// parseFFprobe reads the output of ffprobe -print_format json -show_format -show_streams.
func parseFFprobe(raw []byte) (mediaInfo, error) {
	var out ffprobeOutput
	if err := json.Unmarshal(raw, &out); err != nil {
		return mediaInfo{}, err
	}
	m := mediaInfo{Extra: map[string]any{}}
	var video, audio *ffprobeStream
	for i := range out.Streams {
		s := &out.Streams[i]
		switch {
		case s.CodecType == "video" && s.Disposition.AttachedPic == 0:
			m.HasVideo = true
			if video == nil {
				video = s
			}
		case s.CodecType == "audio":
			m.HasAudio = true
			if audio == nil {
				audio = s
			}
		}
	}
	if out.Format.FormatName != "" {
		m.Extra["format"] = out.Format.FormatName
	}
	if d, err := strconv.ParseFloat(out.Format.Duration, 64); err == nil && d >= 0 && !math.IsInf(d, 0) {
		ms := int64(math.Round(d * 1000))
		m.DurationMS = &ms
	}
	if b, err := strconv.ParseInt(out.Format.BitRate, 10, 64); err == nil && b > 0 {
		m.Extra["bit_rate"] = b
	}
	if video != nil {
		if video.CodecName != "" {
			m.Extra["video_codec"] = video.CodecName
		}
		if fps, ok := frameRate(video.AvgFrameRate); ok {
			m.Extra["frame_rate"] = fps
		}
		m.Rotation = rotation(video)
		if m.Rotation != 0 {
			m.Extra["rotation"] = m.Rotation
		}
		if video.Width > 0 && video.Height > 0 {
			w, h := video.Width, video.Height
			if m.Rotation == 90 || m.Rotation == 270 {
				w, h = h, w
			}
			m.Width, m.Height = &w, &h
		}
	}
	if audio != nil {
		if audio.CodecName != "" {
			m.Extra["audio_codec"] = audio.CodecName
		}
		if rate, err := strconv.Atoi(audio.SampleRate); err == nil && rate > 0 {
			m.Extra["sample_rate"] = rate
		}
		if audio.Channels > 0 {
			m.Extra["channels"] = audio.Channels
		}
	}
	tag := func(names ...string) string {
		maps := []map[string]string{out.Format.Tags}
		for i := range out.Streams {
			maps = append(maps, out.Streams[i].Tags)
		}
		for _, tags := range maps {
			for k, v := range tags {
				for _, name := range names {
					if strings.EqualFold(k, name) && strings.TrimSpace(v) != "" {
						return strings.TrimSpace(v)
					}
				}
			}
		}
		return ""
	}
	for _, key := range []string{"title", "artist", "album"} {
		if v := tag(key); v != "" {
			m.Extra[key] = v
		}
	}
	if t, err := time.Parse(time.RFC3339Nano, tag("creation_time")); err == nil {
		t = t.UTC()
		m.CapturedAt = &t
	}
	if lat, lon, ok := parseISO6709(tag("location", "com.apple.quicktime.location.ISO6709")); ok {
		m.Latitude, m.Longitude = &lat, &lon
	}
	return m, nil
}

// frameRate reads "30000/1001".
func frameRate(s string) (float64, bool) {
	num, den, ok := strings.Cut(s, "/")
	if !ok {
		return 0, false
	}
	n, err1 := strconv.ParseFloat(num, 64)
	d, err2 := strconv.ParseFloat(den, 64)
	if err1 != nil || err2 != nil || n <= 0 || d <= 0 {
		return 0, false
	}
	return n / d, true
}

// rotation is the display rotation of a video stream, counter-clockwise, rounded to a quarter turn.
func rotation(s *ffprobeStream) int {
	for _, sd := range s.SideDataList {
		if sd.Rotation != nil {
			quarter := int(math.Round(*sd.Rotation / 90))
			return ((quarter%4 + 4) % 4) * 90
		}
	}
	return 0
}

var iso6709 = regexp.MustCompile(`^([+-]\d+(?:\.\d+)?)([+-]\d+(?:\.\d+)?)`)

// parseISO6709 reads the position at the start of "+37.3349-122.0090/" (decimal degrees).
func parseISO6709(s string) (lat, lon float64, ok bool) {
	g := iso6709.FindStringSubmatch(s)
	if g == nil {
		return 0, 0, false
	}
	lat, err1 := strconv.ParseFloat(g[1], 64)
	lon, err2 := strconv.ParseFloat(g[2], 64)
	if err1 != nil || err2 != nil || math.Abs(lat) > 90 || math.Abs(lon) > 180 {
		return 0, 0, false
	}
	return lat, lon, true
}
