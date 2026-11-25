// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package config

import (
	"net/netip"
	"strconv"
	"strings"
)

// Proxies is the validated SFM_TRUSTED_PROXIES: canonical prefixes joined by commas, "" for none.
// It is a string so that Config stays comparable.
type Proxies string

// Prefixes returns the trusted proxies; a single address is a /32 or /128 prefix.
func (p Proxies) Prefixes() []netip.Prefix {
	if p == "" {
		return nil
	}
	items := strings.Split(string(p), ",")
	out := make([]netip.Prefix, 0, len(items))
	for _, item := range items {
		out = append(out, netip.MustParsePrefix(item))
	}
	return out
}

// trustedProxies parses a comma-separated list of IP addresses and CIDR prefixes. Items are
// trimmed and empty items are ignored. The error names the item by position, never by value.
func trustedProxies(v string) (Proxies, error) {
	const key = "SFM_TRUSTED_PROXIES"
	var canonical []string
	position := 0
	for _, item := range strings.Split(v, ",") {
		item = strings.TrimSpace(item)
		if item == "" {
			continue
		}
		position++
		prefix, ok := parseProxy(item)
		if !ok {
			return "", &Error{Var: key, Reason: "item " + strconv.Itoa(position) + " is not an IP address or a CIDR prefix"}
		}
		canonical = append(canonical, prefix.String())
	}
	return Proxies(strings.Join(canonical, ",")), nil
}

func parseProxy(item string) (netip.Prefix, bool) {
	if strings.Contains(item, "/") {
		p, err := netip.ParsePrefix(item)
		if err != nil {
			return netip.Prefix{}, false
		}
		return p.Masked(), true
	}
	a, err := netip.ParseAddr(item)
	if err != nil {
		return netip.Prefix{}, false
	}
	a = a.Unmap()
	return netip.PrefixFrom(a, a.BitLen()), true
}
