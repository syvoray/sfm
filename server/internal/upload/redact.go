// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package upload

import "regexp"

// secretInPath finds an upload secret where it shows: in the data files' paths
// (<dir>/uploads/<secret>, <secret>.info) and in upload URLs (/v1/uploads/<secret>).
var secretInPath = regexp.MustCompile(`uploads/[A-Za-z0-9_-]{43}`)

// redact replaces every upload secret in s with the route's wildcard.
func redact(s string) string { return secretInPath.ReplaceAllString(s, "uploads/{upload_id}") }

// redactedError reads as its cause with the upload secrets taken out. errors.Is and errors.As
// still see the cause.
type redactedError struct{ err error }

func (e redactedError) Error() string { return redact(e.err.Error()) }

func (e redactedError) Unwrap() error { return e.err }

// redactErr is how every error leaves this package: the API logs what it returns.
func redactErr(err error) error {
	if err == nil {
		return nil
	}
	return redactedError{err}
}
