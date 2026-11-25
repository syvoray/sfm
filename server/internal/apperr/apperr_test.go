// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package apperr_test

import (
	"errors"
	"fmt"
	"testing"

	"github.com/syvoray/sfm/server/internal/apperr"
)

func TestErrorCarriesKindCodeDetailAndCause(t *testing.T) {
	cause := errors.New("duplicate key value")
	err := apperr.Wrap(apperr.Conflict, "name_conflict", "a sibling already has this name", cause)
	if err.Kind != apperr.Conflict || err.Code != "name_conflict" || err.Detail != "a sibling already has this name" {
		t.Errorf("fields = %+v", err)
	}
	if !errors.Is(err, cause) {
		t.Error("Unwrap must expose the cause")
	}
	var got *apperr.Error
	if !errors.As(fmt.Errorf("layer: %w", err), &got) || got != err {
		t.Error("errors.As must find the *Error through wrapping")
	}
	if msg := err.Error(); msg != "conflict: a sibling already has this name: duplicate key value" {
		t.Errorf("Error() = %q", msg)
	}
	if msg := apperr.New(apperr.NotFound, "", "").Error(); msg != "not_found" {
		t.Errorf("Error() without detail or cause = %q", msg)
	}
}
