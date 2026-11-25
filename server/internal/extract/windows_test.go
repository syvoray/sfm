// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package extract

import (
	"reflect"
	"testing"
)

func TestPlanAudioWindowsCutsAtSilences(t *testing.T) {
	silences := []Interval{{4017, 5016}, {12004, 12608}, {40008, 42005}}
	got := PlanAudioWindows(50000, silences, 30000)
	want := []Interval{{0, 12306}, {12306, 41006}, {41006, 50000}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %v\nwant %v", got, want)
	}
}

func TestPlanAudioWindowsHardCutsWithoutSilence(t *testing.T) {
	got := PlanAudioWindows(70000, nil, 30000)
	want := []Interval{{0, 30000}, {30000, 60000}, {60000, 70000}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %v\nwant %v", got, want)
	}
}

func TestPlanAudioWindowsDropsSilentWindows(t *testing.T) {
	got := PlanAudioWindows(200000, []Interval{{10000, 130000}}, 30000)
	want := []Interval{{0, 30000}, {130000, 160000}, {160000, 190000}, {190000, 200000}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %v\nwant %v", got, want)
	}
	if got := PlanAudioWindows(10000, []Interval{{0, 10000}}, 30000); len(got) != 0 {
		t.Errorf("a silent file must give no windows, got %v", got)
	}
}

func TestPlanAudioWindowsEdges(t *testing.T) {
	if got := PlanAudioWindows(0, nil, 30000); got != nil {
		t.Errorf("empty audio: got %v", got)
	}
	if got, want := PlanAudioWindows(5000, nil, 30000), []Interval{{0, 5000}}; !reflect.DeepEqual(got, want) {
		t.Errorf("short audio: got %v, want %v", got, want)
	}
	if got := PlanAudioWindows(25000, nil, 10000); len(got) != 3 || got[0].EndMS != 10000 {
		t.Errorf("10 s clips: got %v", got)
	}
	if got := PlanAudioWindows(45000, nil, 0); len(got) != 2 || got[0].EndMS != 30000 {
		t.Errorf("default clip: got %v", got)
	}
	for _, w := range PlanAudioWindows(3_600_000, []Interval{{29000, 29400}, {61000, 61900}}, 30000) {
		if w.EndMS-w.StartMS > 30000 || w.EndMS <= w.StartMS {
			t.Fatalf("window %v breaks the 30 s bound", w)
		}
	}
}

func TestParseSilences(t *testing.T) {
	out := "frame:67   pts:68608   pts_time:4.288\nlavfi.silence_start=4.016938\n" +
		"frame:78   pts:79872   pts_time:4.992\nlavfi.silence_end=5.0155\nlavfi.silence_duration=0.998563\n" +
		"frame:629  pts:644096  pts_time:40.256\nlavfi.silence_start=40.007875\n"
	got := parseSilences(out, 50000)
	want := []Interval{{4017, 5016}, {40008, 50000}} // the last one never closed: it runs to the end
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %v\nwant %v", got, want)
	}
	if got := parseSilences("", 1000); got != nil {
		t.Errorf("no output: got %v", got)
	}
}

func TestParseScenes(t *testing.T) {
	out := "frame:0    pts:71680   pts_time:7\nlavfi.scene_score=0.400000\n" +
		"frame:1    pts:153600  pts_time:15.5\nlavfi.scene_score=0.637798\n"
	got := parseScenes(out)
	want := []SceneChange{{AtMS: 7000, Score: 0.4}, {AtMS: 15500, Score: 0.637798}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %v\nwant %v", got, want)
	}
}

func TestPlanVideoWindows(t *testing.T) {
	cases := []struct {
		name     string
		duration int64
		want     []Interval
	}{
		{"empty", 0, nil},
		{"short clip", 9000, []Interval{{0, 9000}}},
		{"two and a bit", 130000, []Interval{{0, 60000}, {60000, 120000}, {120000, 130000}}},
		{"tiny tail is merged", 60500, []Interval{{0, 60500}}},
	}
	for _, tc := range cases {
		if got := PlanVideoWindows(tc.duration, VideoWindowMS, MaxVideoWindows); !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%s: got %v, want %v", tc.name, got, tc.want)
		}
	}
}

func TestPlanVideoWindowsGrowsToCapCalls(t *testing.T) {
	if got := PlanVideoWindows(3_600_000, VideoWindowMS, MaxVideoWindows); len(got) != 60 || got[0].EndMS != 60000 {
		t.Errorf("1 h: %d windows, first %v", len(got), got[0])
	}
	got := PlanVideoWindows(3_660_000, VideoWindowMS, MaxVideoWindows)
	if len(got) != 31 || got[0].EndMS != 120000 || got[30] != (Interval{3_600_000, 3_660_000}) {
		t.Errorf("61 min: %d windows, first %v, last %v", len(got), got[0], got[len(got)-1])
	}
	if got := PlanVideoWindows(14_400_000, VideoWindowMS, MaxVideoWindows); len(got) != 60 || got[0].EndMS != 240000 {
		t.Errorf("4 h: %d windows, first %v", len(got), got[0])
	}
}

func TestPickFramesScenesFirstThenUniform(t *testing.T) {
	scenes := []SceneChange{{7000, 0.40}, {15000, 0.64}, {40000, 0.53}, {70000, 0.58}}
	got := PickFrames(Interval{0, 60000}, scenes, 8)
	want := []int64{7000, 11250, 15000, 18750, 26250, 33750, 40000, 48750}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %v\nwant %v", got, want)
	}
}

func TestPickFramesUniformWithoutScenes(t *testing.T) {
	got := PickFrames(Interval{60000, 120000}, nil, 8)
	want := []int64{63750, 71250, 78750, 86250, 93750, 101250, 108750, 116250}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %v\nwant %v", got, want)
	}
}

func TestPickFramesKeepsStrongestScenes(t *testing.T) {
	var scenes []SceneChange
	for i := 0; i < 12; i++ {
		scenes = append(scenes, SceneChange{AtMS: int64(i) * 5000, Score: 0.30 + float64(i)*0.05})
	}
	got := PickFrames(Interval{0, 60000}, scenes, 8)
	want := []int64{20000, 25000, 30000, 35000, 40000, 45000, 50000, 55000}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %v\nwant %v", got, want)
	}
}

func TestPickFramesRespectsModelLimitAndShortWindows(t *testing.T) {
	scenes := []SceneChange{{7000, 0.40}, {15000, 0.64}}
	if got, want := PickFrames(Interval{0, 60000}, scenes, 1), []int64{15000}; !reflect.DeepEqual(got, want) {
		t.Errorf("one image per call: got %v, want %v", got, want)
	}
	if got, want := PickFrames(Interval{0, 3000}, nil, 8), []int64{1500}; !reflect.DeepEqual(got, want) {
		t.Errorf("3 s window: got %v, want %v", got, want)
	}
	if got, want := PickFrames(Interval{0, 9000}, nil, 8), []int64{1125, 3375, 5625, 7875}; !reflect.DeepEqual(got, want) {
		t.Errorf("9 s window: got %v, want %v", got, want)
	}
	if got := PickFrames(Interval{5000, 5000}, nil, 8); got != nil {
		t.Errorf("empty window: got %v", got)
	}
}

func TestPlanAudioWindowsDropsATinyTail(t *testing.T) {
	for _, tc := range []struct {
		duration int64
		want     []Interval
	}{
		{30_001, []Interval{{0, 30000}}},
		{60_005, []Interval{{0, 30000}, {30000, 60000}}},
		{60_600, []Interval{{0, 30000}, {30000, 60000}, {60000, 60600}}}, // 600 ms is kept
		{300, []Interval{{0, 300}}},                                      // the only window stays
	} {
		if got := PlanAudioWindows(tc.duration, nil, 30000); !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%d ms: got %v, want %v", tc.duration, got, tc.want)
		}
	}
}
