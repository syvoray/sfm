// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package config

import "log/slog"

const redacted = "REDACTED"

// Secret holds a sensitive value. Every way of printing or encoding it gives "REDACTED";
// []byte(s) gives the value itself. It is a string so that Config stays comparable.
type Secret string

// String returns "REDACTED".
func (Secret) String() string { return redacted }

// GoString returns "REDACTED", for %#v.
func (Secret) GoString() string { return redacted }

// LogValue returns "REDACTED", for log/slog.
func (Secret) LogValue() slog.Value { return slog.StringValue(redacted) }

// MarshalText returns "REDACTED", for encoding/json and every other text encoder.
func (Secret) MarshalText() ([]byte, error) { return []byte(redacted), nil }
