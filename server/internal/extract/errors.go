// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

// Package extract turns stored files into what the ingestion stages read: text, audio windows,
// images and frames. Tools run through toolrun; Tika over HTTP.
package extract

import "errors"

var (
	// ErrUnparseable marks a file a tool cannot read at all: corrupt, encrypted, empty, binary or
	// not what its name says. Running the tool again will not help.
	ErrUnparseable = errors.New("extract: the file cannot be parsed")
	// ErrUnsupported marks a format the extractor does not handle.
	ErrUnsupported = errors.New("extract: the format is not supported")
	// ErrTooLarge marks a file above an extraction size limit.
	ErrTooLarge = errors.New("extract: the file is too large")
	// ErrNoAudio is returned when a media file has no audio stream to decode.
	ErrNoAudio = errors.New("extract: the file has no audio stream")
)
