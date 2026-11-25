// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package search

import (
	"regexp"
	"slices"
	"strconv"
)

// askCitationMarker is a citation marker: "[", one to three digits, optionally more numbers after
// commas (white space around them allowed), and "]". So "[1]", "[2][5]" and "[3, 1]" cite, while
// "[1-3]", "[ 1 ]", "[1234]" and "arr[a]" do not.
var askCitationMarker = regexp.MustCompile(`\[(\d{1,3}(?:\s*,\s*\d{1,3})*)\]`)

// askNumber is one number of a citation marker.
var askNumber = regexp.MustCompile(`\d{1,3}`)

// askCitations reads the citation markers of an answer. valid holds the cited numbers that are
// source numbers (1..sources), ascending and without repeats; unknown counts the cited numbers
// that are not, once per occurrence.
//
// The answer reaches the client as the model wrote it, delta by delta: a marker can be split
// between two deltas, so nothing is rewritten in transit. The sources event tells the client which
// numbers exist, and done.citations, computed here with the same grammar, which of them the answer
// cites.
func askCitations(answer string, sources int) (valid []int, unknown int) {
	for _, m := range askCitationMarker.FindAllStringSubmatch(answer, -1) {
		for _, digits := range askNumber.FindAllString(m[1], -1) {
			n, err := strconv.Atoi(digits)
			switch {
			case err != nil || n < 1 || n > sources:
				unknown++
			case !slices.Contains(valid, n):
				valid = append(valid, n)
			}
		}
	}
	slices.Sort(valid)
	return valid, unknown
}
