// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package pipeline

import (
	"strconv"
	"strings"
)

// pdfInfo is what pdfinfo told about a PDF.
type pdfInfo struct {
	Pages                                     int
	Title, Author, Creator, Producer, Created string
	Encrypted                                 bool
}

// parsePDFInfo reads the "Key: value" lines of pdfinfo -isodates.
func parsePDFInfo(out string) pdfInfo {
	var p pdfInfo
	for _, line := range strings.Split(out, "\n") {
		key, value, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		value = strings.TrimSpace(value)
		switch strings.TrimSpace(key) {
		case "Pages":
			if n, err := strconv.Atoi(value); err == nil {
				p.Pages = n
			}
		case "Title":
			p.Title = value
		case "Author":
			p.Author = value
		case "Creator":
			p.Creator = value
		case "Producer":
			p.Producer = value
		case "CreationDate":
			p.Created = value
		case "Encrypted":
			p.Encrypted = strings.HasPrefix(value, "yes")
		}
	}
	return p
}
