// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package httpapi

import "github.com/syvoray/sfm/server/internal/httpapi/gen"

// API implements gen.StrictServerInterface by embedding one struct per area. A route that the
// contract declares and no area implements breaks the build.
type API struct {
	System
	Auth
	Admin
	AdminQueue
	Nodes
	Files
	Tags
	AI
	Insights
	Notes
	Taxonomy
	Search
	IndexAdmin
}

var _ gen.StrictServerInterface = API{}
