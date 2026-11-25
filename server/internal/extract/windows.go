// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package extract

import (
	"bufio"
	"math"
	"sort"
	"strconv"
	"strings"
)

// Interval is a time range in milliseconds, end exclusive.
type Interval struct {
	StartMS int64
	EndMS   int64
}

// DefaultClipMS is the window length when the bound transcription model does not say how long a
// clip it accepts (spec §10: 30 s).
const DefaultClipMS = 30_000

// silenceSlack is how far a window may reach past a silence and still lie inside it.
const silenceSlack = 50

// MinTailMS is the shortest last window kept after another one: providers refuse clips of a tenth
// of a second, and one so short holds no word. (The window before it is already as long as the
// model takes, or the planner would not have cut.)
const MinTailMS = 500

// PlanAudioWindows cuts [0, durationMS) into consecutive windows no longer than maxMS (0 means
// DefaultClipMS). A window ends in the middle of the last silence that fits in it, or exactly at
// maxMS when none does. Windows that lie inside one silence (50 ms of slack) are dropped, and so
// is a last window shorter than MinTailMS that follows another.
func PlanAudioWindows(durationMS int64, silences []Interval, maxMS int64) []Interval {
	if maxMS <= 0 {
		maxMS = DefaultClipMS
	}
	var out []Interval
	for cur := int64(0); cur < durationMS; {
		end := cur + maxMS
		if end >= durationMS {
			end = durationMS
		} else {
			for _, s := range silences { // the last silence whose middle fits wins
				if mid := (s.StartMS + s.EndMS) / 2; mid > cur && mid <= cur+maxMS {
					end = mid
				}
			}
		}
		if w := (Interval{cur, end}); !insideSilence(w, silences) {
			out = append(out, w)
		}
		cur = end
	}
	if n := len(out); n > 1 && out[n-1].EndMS == durationMS && out[n-1].EndMS-out[n-1].StartMS < MinTailMS {
		out = out[:n-1]
	}
	return out
}

// insideSilence: w lies inside one silence, with silenceSlack on each side.
func insideSilence(w Interval, silences []Interval) bool {
	for _, s := range silences {
		if s.StartMS-silenceSlack <= w.StartMS && w.EndMS <= s.EndMS+silenceSlack {
			return true
		}
	}
	return false
}

// SceneChange is a frame where the picture changes abruptly.
type SceneChange struct {
	AtMS  int64
	Score float64 // ffmpeg's scene score, 0 to 1
}

const (
	VideoWindowMS   = 60_000 // spec §10: 60 s windows
	MaxVideoWindows = 60     // vision calls per video; longer videos get longer windows
	MaxWindowFrames = 8      // spec §10: up to 8 frames per window
)

// shortTailMS is the shortest last video window that stays on its own.
const shortTailMS = 5_000

// PlanVideoWindows cuts [0, durationMS) into windows of baseMS; when that takes more than maxWindows
// windows, the window grows to the next multiple of baseMS that fits. A last window shorter than
// 5 s joins the one before it.
func PlanVideoWindows(durationMS, baseMS int64, maxWindows int) []Interval {
	if durationMS <= 0 {
		return nil
	}
	size := baseMS
	if n := (durationMS + baseMS - 1) / baseMS; n > int64(maxWindows) {
		per := (durationMS + int64(maxWindows) - 1) / int64(maxWindows)
		size = (per + baseMS - 1) / baseMS * baseMS
	}
	var out []Interval
	for cur := int64(0); cur < durationMS; cur += size {
		out = append(out, Interval{cur, min(cur+size, durationMS)})
	}
	if n := len(out); n > 1 && out[n-1].EndMS-out[n-1].StartMS < shortTailMS {
		out[n-2].EndMS = out[n-1].EndMS
		out = out[:n-1]
	}
	return out
}

// framePerMS is the least window time per chosen frame.
const framePerMS = 2_000

// PickFrames chooses up to maxFrames timestamps inside w, never more than one per 2 s of window:
// the strongest scene changes first, then evenly spaced frames not too close to one already
// chosen. The result is ascending.
func PickFrames(w Interval, scenes []SceneChange, maxFrames int) []int64 {
	length := w.EndMS - w.StartMS
	if length <= 0 || maxFrames <= 0 {
		return nil
	}
	n := int(min(int64(maxFrames), max(1, length/framePerMS)))
	var inside []SceneChange
	for _, s := range scenes {
		if s.AtMS >= w.StartMS && s.AtMS < w.EndMS {
			inside = append(inside, s)
		}
	}
	sort.SliceStable(inside, func(a, b int) bool { return inside[a].Score > inside[b].Score })
	var picked []int64
	for _, s := range inside {
		if len(picked) == n {
			break
		}
		picked = append(picked, s.AtMS)
	}
	step := length / int64(n)
	for i := 0; i < n && len(picked) < n; i++ {
		at := w.StartMS + step/2 + int64(i)*step
		far := true
		for _, p := range picked {
			if d := p - at; d < step/2 && d > -step/2 {
				far = false
				break
			}
		}
		if far {
			picked = append(picked, at)
		}
	}
	sort.Slice(picked, func(a, b int) bool { return picked[a] < picked[b] })
	return picked
}

// parseSilences reads the lavfi.silence_start= and lavfi.silence_end= pairs that silencedetect
// prints through ametadata; a start without an end runs to durationMS.
func parseSilences(out string, durationMS int64) []Interval {
	var silences []Interval
	start := int64(-1)
	sc := bufio.NewScanner(strings.NewReader(out))
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		switch {
		case strings.HasPrefix(line, "lavfi.silence_start="):
			if ms, ok := seconds(strings.TrimPrefix(line, "lavfi.silence_start=")); ok {
				start = max(ms, 0)
			}
		case strings.HasPrefix(line, "lavfi.silence_end="):
			if ms, ok := seconds(strings.TrimPrefix(line, "lavfi.silence_end=")); ok && start >= 0 {
				silences = append(silences, Interval{start, max(start, min(ms, durationMS))})
				start = -1
			}
		}
	}
	if start >= 0 {
		silences = append(silences, Interval{start, durationMS})
	}
	return silences
}

// parseScenes reads the pts_time of every frame: line that a lavfi.scene_score= line follows.
func parseScenes(out string) []SceneChange {
	var scenes []SceneChange
	var at int64
	framed := false // a frame: line with a time came last
	sc := bufio.NewScanner(strings.NewReader(out))
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		switch {
		case strings.HasPrefix(line, "frame:"):
			framed = false
			if _, rest, found := strings.Cut(line, "pts_time:"); found {
				if f := strings.Fields(rest); len(f) > 0 {
					at, framed = seconds(f[0])
				}
			}
		case strings.HasPrefix(line, "lavfi.scene_score=") && framed:
			if score, err := strconv.ParseFloat(strings.TrimPrefix(line, "lavfi.scene_score="), 64); err == nil {
				scenes = append(scenes, SceneChange{AtMS: max(at, 0), Score: score})
			}
			framed = false
		}
	}
	return scenes
}

// seconds reads a number of seconds as milliseconds, rounded.
func seconds(s string) (int64, bool) {
	f, err := strconv.ParseFloat(strings.TrimSpace(s), 64)
	if err != nil || math.IsNaN(f) || math.IsInf(f, 0) {
		return 0, false
	}
	return int64(math.Round(f * 1000)), true
}
