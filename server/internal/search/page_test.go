// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package search

import (
	"encoding/base64"
	"testing"
)

func TestCursorRoundTrip(t *testing.T) {
	c := encodeCursor("0f1e2d3c4b5a69788796a5b4c3d2e1f0", 40)
	id, off, err := decodeCursor(c)
	if err != nil || id != "0f1e2d3c4b5a69788796a5b4c3d2e1f0" || off != 40 {
		t.Errorf("decode = %q, %d, %v", id, off, err)
	}
	for _, bad := range []string{"", "not base64!", base64.RawURLEncoding.EncodeToString([]byte(`{"p":"x","o":-1}`))} {
		if _, _, err := decodeCursor(bad); err == nil {
			t.Errorf("decodeCursor(%q) must fail", bad)
		}
	}
}
