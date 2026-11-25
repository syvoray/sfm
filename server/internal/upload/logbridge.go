// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package upload

import (
	"context"
	"log/slog"

	xslog "golang.org/x/exp/slog"
)

// secretAttrs are the tusd log attributes that carry the upload id, which is the credential.
var secretAttrs = map[string]bool{"id": true, "path": true, "url": true}

// logBridge is the golang.org/x/exp/slog handler tusd needs, writing to the server's log/slog
// handler. It drops the attributes that carry the upload secret, and takes the secret out of the
// others: tusd logs filesystem errors, which name the data file, as "message" and "body".
type logBridge struct{ h slog.Handler }

// bridged converts a tusd attribute, with any upload secret in its text taken out.
func bridged(a xslog.Attr) slog.Attr {
	v := a.Value.Resolve()
	if v.Kind() == xslog.KindString {
		return slog.String(a.Key, redact(v.String()))
	}
	if err, ok := v.Any().(error); ok {
		return slog.String(a.Key, redact(err.Error()))
	}
	return slog.Any(a.Key, v.Any())
}

var _ xslog.Handler = logBridge{}

func (b logBridge) Enabled(ctx context.Context, level xslog.Level) bool {
	return b.h.Enabled(ctx, slog.Level(level))
}

func (b logBridge) Handle(ctx context.Context, r xslog.Record) error {
	out := slog.NewRecord(r.Time, slog.Level(r.Level), redact(r.Message), r.PC)
	r.Attrs(func(a xslog.Attr) bool {
		if !secretAttrs[a.Key] {
			out.AddAttrs(bridged(a))
		}
		return true
	})
	return b.h.Handle(ctx, out)
}

func (b logBridge) WithAttrs(attrs []xslog.Attr) xslog.Handler {
	kept := make([]slog.Attr, 0, len(attrs))
	for _, a := range attrs {
		if !secretAttrs[a.Key] {
			kept = append(kept, bridged(a))
		}
	}
	return logBridge{h: b.h.WithAttrs(kept)}
}

func (b logBridge) WithGroup(name string) xslog.Handler {
	return logBridge{h: b.h.WithGroup(name)}
}
