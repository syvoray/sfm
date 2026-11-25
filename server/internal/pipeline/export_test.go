// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package pipeline

// Finish and Current expose to the tests the bookkeeping that the stage handlers use.
var (
	Finish        = (*Ingest).finish
	Current       = (*Ingest).current
	SpaceLanguage = (*Ingest).spaceLanguage
	FailedForGood = (*Ingest).failedForGood
)
