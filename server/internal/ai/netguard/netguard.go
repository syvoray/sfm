// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

// Package netguard decides whether an AI endpoint is local or external, and builds the only kind of
// HTTP client that may talk to one: it resolves names itself and checks every address before it dials.
package netguard

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"regexp"
	"strings"
	"time"
)

// Locality says whether an endpoint stays on the local network.
type Locality string

// The two localities.
const (
	Local    Locality = "local"
	External Locality = "external"
)

var (
	// ErrExternalAddress: a dial to an address that is not local, on a client that only allows local ones.
	ErrExternalAddress = errors.New("netguard: connection to an external address refused")
	// ErrCrossHostRedirect: a redirect to another scheme, host or port.
	ErrCrossHostRedirect = errors.New("netguard: redirect to another host refused")
)

// Resolver is the part of *net.Resolver the guard uses; tests inject a fake.
type Resolver interface {
	LookupNetIP(ctx context.Context, network, host string) ([]netip.Addr, error)
}

// LocalHosts is SFM_AI_LOCAL_HOSTS parsed: host names, IP addresses and CIDR prefixes that count as local.
type LocalHosts struct {
	names    map[string]bool
	prefixes []netip.Prefix
}

// hostName is a DNS name in lower case: dot-separated labels of letters, digits and inner hyphens.
var hostName = regexp.MustCompile(`^([a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?)(\.[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?)*$`)

// ParseLocalHosts parses a comma-separated list; blank means none. Names are compared without case.
// The errors never repeat the list, which comes from the environment.
func ParseLocalHosts(s string) (LocalHosts, error) {
	var lh LocalHosts
	if strings.TrimSpace(s) == "" {
		return lh, nil
	}
	for i, item := range strings.Split(s, ",") {
		item = strings.TrimSpace(item)
		switch {
		case item == "":
			return LocalHosts{}, fmt.Errorf("netguard: item %d of the local host list is empty", i+1)
		case strings.Contains(item, "/"):
			p, err := netip.ParsePrefix(item)
			if err != nil {
				return LocalHosts{}, fmt.Errorf("netguard: item %d of the local host list is not a CIDR prefix", i+1)
			}
			lh.prefixes = append(lh.prefixes, unmapPrefix(p.Masked()))
		default:
			if a, err := netip.ParseAddr(item); err == nil {
				a = a.Unmap().WithZone("")
				lh.prefixes = append(lh.prefixes, netip.PrefixFrom(a, a.BitLen()))
				continue
			}
			name := strings.ToLower(item)
			if !hostName.MatchString(name) {
				return LocalHosts{}, fmt.Errorf("netguard: item %d of the local host list is not a host name, "+
					"an IP address or a CIDR prefix", i+1)
			}
			if lh.names == nil {
				lh.names = map[string]bool{}
			}
			lh.names[name] = true
		}
	}
	return lh, nil
}

// unmapPrefix turns a prefix of IPv4-mapped IPv6 addresses into the IPv4 prefix it covers, because
// IsLocalAddr unmaps the address before it compares.
func unmapPrefix(p netip.Prefix) netip.Prefix {
	if a := p.Addr(); a.Is4In6() && p.Bits() >= 96 {
		return netip.PrefixFrom(a.Unmap(), p.Bits()-96)
	}
	return p
}

// HasName reports whether host is one of the names in the list, compared without case.
func (lh LocalHosts) HasName(host string) bool {
	return lh.names[strings.ToLower(host)]
}

// Policy is the network policy for AI calls.
type Policy struct {
	DenyExternal bool       // SFM_AI_EXTERNAL=deny
	LocalHosts   LocalHosts // SFM_AI_LOCAL_HOSTS
	Resolver     Resolver   // nil means net.DefaultResolver
	// Dial opens the TCP connection to an already resolved and approved "ip:port"; nil means a
	// net.Dialer with ClientOptions.DialTimeout. Only tests set it.
	Dial func(ctx context.Context, network, address string) (net.Conn, error)
}

// IsLocalAddr: loopback, private (RFC 1918 and fc00::/7), link-local, unspecified, or inside a prefix
// of LocalHosts. IPv4-mapped IPv6 addresses are unmapped first.
func (p Policy) IsLocalAddr(a netip.Addr) bool {
	a = a.Unmap().WithZone("")
	if !a.IsValid() {
		return false
	}
	if a.IsLoopback() || a.IsPrivate() || a.IsLinkLocalUnicast() || a.IsUnspecified() {
		return true
	}
	for _, prefix := range p.LocalHosts.prefixes {
		if prefix.Contains(a) {
			return true
		}
	}
	return false
}

// Classify resolves the host of rawURL: Local when the host name is in LocalHosts or every resolved
// address is local, External otherwise. A host that does not resolve is an error.
func (p Policy) Classify(ctx context.Context, rawURL string) (Locality, error) {
	u, err := url.Parse(rawURL)
	if err != nil || !u.IsAbs() || u.Hostname() == "" {
		// The URL is not repeated: it may carry a user name and a password.
		return "", errors.New("netguard: the endpoint must be an absolute URL that names a host")
	}
	host := u.Hostname()
	if p.LocalHosts.HasName(host) {
		return Local, nil
	}
	addrs, err := p.resolve(ctx, host)
	if err != nil {
		return "", err
	}
	for _, a := range addrs {
		if !p.IsLocalAddr(a) {
			return External, nil
		}
	}
	return Local, nil
}

// resolve returns the addresses of host, unmapped; an IP literal is its own answer.
func (p Policy) resolve(ctx context.Context, host string) ([]netip.Addr, error) {
	if a, err := netip.ParseAddr(host); err == nil {
		return []netip.Addr{a.Unmap()}, nil
	}
	r := p.Resolver
	if r == nil {
		r = net.DefaultResolver
	}
	addrs, err := r.LookupNetIP(ctx, "ip", host)
	if err != nil {
		return nil, fmt.Errorf("netguard: %w", err)
	}
	if len(addrs) == 0 {
		return nil, fmt.Errorf("netguard: %s has no address", host)
	}
	out := make([]netip.Addr, len(addrs))
	for i, a := range addrs {
		out[i] = a.Unmap()
	}
	return out, nil
}

// ClientOptions tune NewClient.
type ClientOptions struct {
	AllowExternal bool          // ignored (false) when DenyExternal
	DialTimeout   time.Duration // default 10s
}

const (
	defaultDialTimeout = 10 * time.Second
	maxRedirects       = 3
)

// NewClient returns the only kind of client allowed to talk to an AI provider: it ignores proxy
// variables, refuses redirects to another scheme, host or port (at most 3 redirects), resolves names
// itself and dials the resolved address only after checking it, so a non-local address fails with
// ErrExternalAddress before any packet leaves, unless AllowExternal or the name is in LocalHosts.
func (p Policy) NewClient(o ClientOptions) *http.Client {
	transport := &http.Transport{
		Proxy:                 nil, // never HTTP_PROXY and the like: the guard must see the real address
		DialContext:           p.Dialer(o),
		ForceAttemptHTTP2:     true,
		TLSHandshakeTimeout:   10 * time.Second,
		MaxIdleConnsPerHost:   16,
		IdleConnTimeout:       90 * time.Second,
		ExpectContinueTimeout: time.Second,
	}
	// No Timeout: every call carries its own context.
	return &http.Client{Transport: transport, CheckRedirect: sameOrigin}
}

// Dialer is the dial of NewClient's clients on its own, for a plain TCP check (the health checker's,
// when a preset has no health path): the same resolution, the same refusals, the same options.
func (p Policy) Dialer(o ClientOptions) func(ctx context.Context, network, address string) (net.Conn, error) {
	if o.DialTimeout <= 0 {
		o.DialTimeout = defaultDialTimeout
	}
	dial := p.Dial
	if dial == nil {
		dial = (&net.Dialer{Timeout: o.DialTimeout, KeepAlive: 30 * time.Second}).DialContext
	}
	return p.guardedDial(o.AllowExternal && !p.DenyExternal, dial)
}

// guardedDial resolves the host of address, drops every address the policy refuses and dials the
// others in order until one answers.
func (p Policy) guardedDial(allowExternal bool,
	dial func(ctx context.Context, network, address string) (net.Conn, error),
) func(ctx context.Context, network, address string) (net.Conn, error) {
	return func(ctx context.Context, network, address string) (net.Conn, error) {
		host, port, err := net.SplitHostPort(address)
		if err != nil {
			return nil, fmt.Errorf("netguard: %w", err)
		}
		addrs, err := p.resolve(ctx, host)
		if err != nil {
			return nil, err
		}
		trusted := allowExternal || p.LocalHosts.HasName(host)
		var approved, refused []string
		for _, a := range addrs {
			if trusted || p.IsLocalAddr(a) {
				approved = append(approved, a.String())
			} else {
				refused = append(refused, a.String())
			}
		}
		if len(approved) == 0 {
			if _, notIP := netip.ParseAddr(host); notIP == nil {
				return nil, fmt.Errorf("%w: %s", ErrExternalAddress, host)
			}
			return nil, fmt.Errorf("%w: %s resolves to %s", ErrExternalAddress, host, strings.Join(refused, ", "))
		}
		var firstErr error
		for _, ip := range approved {
			conn, err := dial(ctx, network, net.JoinHostPort(ip, port))
			if err == nil {
				return conn, nil
			}
			if firstErr == nil {
				firstErr = err
			}
			if ctx.Err() != nil {
				break
			}
		}
		return nil, firstErr
	}
}

// sameOrigin follows a redirect only to the scheme, host and port of the first request, at most
// maxRedirects times. It runs before the new request is sent, so a refused target is never resolved.
func sameOrigin(req *http.Request, via []*http.Request) error {
	if len(via) > maxRedirects {
		return fmt.Errorf("netguard: stopped after %d redirects", maxRedirects)
	}
	first := via[0].URL
	if req.URL.Scheme != first.Scheme || !strings.EqualFold(req.URL.Hostname(), first.Hostname()) ||
		portOf(req.URL) != portOf(first) {
		return ErrCrossHostRedirect
	}
	return nil
}

// portOf is the port of u, with the default port of its scheme when it names none.
func portOf(u *url.URL) string {
	if port := u.Port(); port != "" {
		return port
	}
	switch u.Scheme {
	case "http":
		return "80"
	case "https":
		return "443"
	}
	return ""
}
