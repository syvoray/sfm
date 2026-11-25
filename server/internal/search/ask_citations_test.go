// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package search

import (
	"slices"
	"testing"
)

func TestAskCitations(t *testing.T) {
	cases := []struct {
		name    string
		answer  string
		sources int
		valid   []int
		unknown int
	}{
		{"one marker", "The rent follows the IGP-M [1].", 3, []int{1}, 0},
		{"adjacent markers", "Adjusted every year [2][3].", 3, []int{2, 3}, 0},
		{"comma list, any order", "Adjusted every year [3, 1].", 3, []int{1, 3}, 0},
		{"repeats are listed once", "A [2]. B [2]. C [1].", 3, []int{1, 2}, 0},
		{"numbers beyond the sources", "A [4] and B [12].", 3, nil, 2},
		{"zero is never a source", "arr[0] is empty [1].", 3, []int{1}, 1},
		{"mixed list", "A [1, 9].", 3, []int{1}, 1},
		{"no sources at all", "Nothing was found [1].", 0, nil, 1},
		{"not markers", "[a] [1a] [ 1 ] [1-3] [] [1.5] (1) 【1】 [1234]", 3, nil, 0},
		{"no markers", "The files do not answer the question.", 3, nil, 0},
	}
	for _, tc := range cases {
		valid, unknown := askCitations(tc.answer, tc.sources)
		if !slices.Equal(valid, tc.valid) || unknown != tc.unknown {
			t.Errorf("%s: askCitations(%q, %d) = %v, %d; want %v, %d",
				tc.name, tc.answer, tc.sources, valid, unknown, tc.valid, tc.unknown)
		}
	}
}
