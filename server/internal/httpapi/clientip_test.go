// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package httpapi_test

import (
	"net/http"
	"net/http/httptest"
	"net/netip"
	"testing"

	"github.com/syvoray/sfm/server/internal/httpapi"
)

// clientIPOf sends one request from remote, with the given X-Forwarded-For lines, through
// ResolveClientIP and returns what ClientIP saw.
func clientIPOf(trusted []netip.Prefix, remote string, forwardedFor ...string) string {
	var got string
	h := httpapi.ResolveClientIP(trusted)(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		got = httpapi.ClientIP(r)
	}))
	req := httptest.NewRequest("GET", "/", nil)
	req.RemoteAddr = remote
	for _, v := range forwardedFor {
		req.Header.Add("X-Forwarded-For", v)
	}
	h.ServeHTTP(httptest.NewRecorder(), req)
	return got
}

func TestClientIP(t *testing.T) {
	proxies := []netip.Prefix{netip.MustParsePrefix("10.0.0.0/8"), netip.MustParsePrefix("::1/128")}
	cases := []struct {
		name    string
		trusted []netip.Prefix
		remote  string
		xff     []string
		want    string
	}{
		{"no trusted proxies: the header is ignored", nil, "10.0.0.2:5000", []string{"198.51.100.1"}, "10.0.0.2"},
		{"untrusted peer: the header is ignored", proxies, "203.0.113.9:5000", []string{"198.51.100.1"}, "203.0.113.9"},
		{"trusted peer", proxies, "10.0.0.2:5000", []string{"198.51.100.1"}, "198.51.100.1"},
		{"trusted hops are skipped", proxies, "10.0.0.2:5000", []string{"198.51.100.1, 10.0.0.3"}, "198.51.100.1"},
		{"a forged left part does not count", proxies, "10.0.0.2:5000", []string{"6.6.6.6, 198.51.100.1"}, "198.51.100.1"},
		{"several header lines", proxies, "10.0.0.2:5000", []string{"198.51.100.1", "10.0.0.3"}, "198.51.100.1"},
		{"trusted peer without the header", proxies, "10.0.0.2:5000", nil, "10.0.0.2"},
		{"garbage in the header", proxies, "10.0.0.2:5000", []string{"unknown"}, "10.0.0.2"},
		{"every hop trusted", proxies, "10.0.0.2:5000", []string{"10.0.0.5, 10.0.0.3"}, "10.0.0.5"},
		{"IPv6 peer", proxies, "[::1]:5000", []string{"2001:db8::1"}, "2001:db8::1"},
	}
	for _, tc := range cases {
		if got := clientIPOf(tc.trusted, tc.remote, tc.xff...); got != tc.want {
			t.Errorf("%s: ClientIP = %q, want %q", tc.name, got, tc.want)
		}
	}
	// Outside ResolveClientIP, ClientIP is the host of RemoteAddr.
	req := httptest.NewRequest("GET", "/", nil)
	req.Header.Set("X-Forwarded-For", "198.51.100.1")
	if got := httpapi.ClientIP(req); got != "192.0.2.1" {
		t.Errorf("ClientIP without the middleware = %q, want 192.0.2.1", got)
	}
}
