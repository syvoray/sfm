// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package cli

import (
	"context"
	"flag"
	"io"
	"net"
	"net/http"
	"time"
)

const healthcheckUsage = "Usage: sfm healthcheck [--metrics]\n"

// healthcheck asks the local server for /healthz, on SFM_HTTP_ADDR, or with --metrics on
// SFM_METRICS_ADDR (sfm worker answers there).
func healthcheck(ctx context.Context, args []string, getenv func(string) string, stderr io.Writer) int {
	fs := flag.NewFlagSet("healthcheck", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.Usage = func() { say(stderr, healthcheckUsage) }
	onMetrics := fs.Bool("metrics", false, "check SFM_METRICS_ADDR instead of SFM_HTTP_ADDR")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if fs.NArg() > 0 {
		sayf(stderr, "sfm: unexpected argument %q\n\n%s", fs.Arg(0), healthcheckUsage)
		return 2
	}
	key, addr := "SFM_HTTP_ADDR", getenv("SFM_HTTP_ADDR")
	if *onMetrics {
		key, addr = "SFM_METRICS_ADDR", getenv("SFM_METRICS_ADDR")
		if addr == "" {
			say(stderr, "sfm: SFM_METRICS_ADDR is not set\n")
			return 1
		}
	} else if addr == "" {
		addr = ":8080"
	}
	url, err := healthzURL(addr)
	if err != nil {
		sayf(stderr, "sfm: invalid configuration: %s: must be host:port, such as :8080 or 127.0.0.1:8080\n", key)
		return 2
	}

	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		sayf(stderr, "sfm: healthcheck: %v\n", err)
		return 1
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		sayf(stderr, "sfm: healthcheck: %v\n", err)
		return 1
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		sayf(stderr, "sfm: healthcheck: status %d\n", resp.StatusCode)
		return 1
	}
	return 0
}

// healthzURL is the /healthz URL of a listen address, with an empty, 0.0.0.0 or :: host
// asked on 127.0.0.1.
func healthzURL(addr string) (string, error) {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return "", err
	}
	if host == "" || host == "0.0.0.0" || host == "::" {
		host = "127.0.0.1"
	}
	return "http://" + net.JoinHostPort(host, port) + "/healthz", nil
}
