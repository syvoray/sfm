// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package netguard

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

type fakeResolver struct {
	mu    sync.Mutex
	hosts map[string][]string
	asked []string
}

func (f *fakeResolver) LookupNetIP(_ context.Context, _, host string) ([]netip.Addr, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.asked = append(f.asked, host)
	ips, ok := f.hosts[host]
	if !ok {
		return nil, &net.DNSError{Err: "no such host", Name: host, IsNotFound: true}
	}
	var out []netip.Addr
	for _, s := range ips {
		out = append(out, netip.MustParseAddr(s))
	}
	return out, nil
}

func TestIsLocalAddr(t *testing.T) {
	cases := map[string]bool{
		"127.0.0.1": true, "::1": true, "10.1.2.3": true, "172.16.0.1": true, "172.32.0.1": false,
		"192.168.10.20": true, "169.254.1.1": true, "fe80::1": true, "fd00::1": true,
		"100.64.0.1": false, "8.8.8.8": false, "2001:4860:4860::8888": false,
		"::ffff:10.0.0.1": true, "::ffff:8.8.8.8": false, "0.0.0.0": true, "224.0.0.1": false,
	}
	var p Policy
	for s, want := range cases {
		if got := p.IsLocalAddr(netip.MustParseAddr(s)); got != want {
			t.Errorf("IsLocalAddr(%s) = %v, want %v", s, got, want)
		}
	}
}

func TestParseLocalHosts(t *testing.T) {
	lh, err := ParseLocalHosts(" GPU.corp.example, 100.64.0.0/10,203.0.113.7 ,fd7a:115c:a1e0::/48")
	if err != nil {
		t.Fatal(err)
	}
	p := Policy{LocalHosts: lh}
	for s, want := range map[string]bool{"100.64.1.2": true, "100.128.0.1": false, "203.0.113.7": true,
		"203.0.113.8": false, "::ffff:100.64.1.2": true, "fd7a:115c:a1e0::1": true} {
		if got := p.IsLocalAddr(netip.MustParseAddr(s)); got != want {
			t.Errorf("%s: got %v, want %v", s, got, want)
		}
	}
	if !lh.HasName("gpu.corp.example") || !lh.HasName("GPU.CORP.EXAMPLE") {
		t.Errorf("host name not kept: %+v", lh)
	}
	for _, bad := range []string{"a,,b", "exa mple.com", "http://x", "10.0.0.0/33", "-x.com", "*.example.com"} {
		if _, err := ParseLocalHosts(bad); err == nil {
			t.Errorf("%q: want an error", bad)
		}
	}
	if _, err := ParseLocalHosts("  "); err != nil {
		t.Errorf("blank: %v", err)
	}
}

func TestClassify(t *testing.T) {
	lh, _ := ParseLocalHosts("gpu.corp.example")
	p := Policy{LocalHosts: lh, Resolver: &fakeResolver{hosts: map[string][]string{
		"vllm.lan": {"192.168.10.20"}, "mixed.test": {"10.0.0.5", "203.0.113.5"}, "gpu.corp.example": {"198.51.100.7"},
	}}}
	cases := map[string]Locality{
		"http://vllm.lan:8000/v1":     Local,
		"http://mixed.test/v1":        External,
		"https://gpu.corp.example/v1": Local,
		"http://127.0.0.1:11434/v1":   Local,
		"http://[::1]:1234/v1":        Local,
		"https://203.0.113.9/v1":      External,
	}
	for u, want := range cases {
		got, err := p.Classify(context.Background(), u)
		if err != nil || got != want {
			t.Errorf("Classify(%s) = %q, %v; want %q", u, got, err, want)
		}
	}
	if _, err := p.Classify(context.Background(), "http://unknown.test/v1"); err == nil {
		t.Error("an unresolvable host must be an error")
	}
	if _, err := p.Classify(context.Background(), "not a url"); err == nil {
		t.Error("a relative URL must be an error")
	}
}

func TestDialGuardRefusesPublicAddressBeforeConnecting(t *testing.T) {
	dialed := 0
	p := Policy{
		Resolver: &fakeResolver{hosts: map[string][]string{"gpu.lan": {"203.0.113.10"}}},
		Dial: func(context.Context, string, string) (net.Conn, error) {
			dialed++
			return nil, errors.New("must not dial")
		},
	}
	start := time.Now()
	_, err := p.NewClient(ClientOptions{}).Get("http://gpu.lan:8000/v1/models")
	if !errors.Is(err, ErrExternalAddress) {
		t.Fatalf("err = %v, want ErrExternalAddress", err)
	}
	if dialed != 0 {
		t.Errorf("dialed %d times, want 0", dialed)
	}
	if !strings.Contains(err.Error(), "203.0.113.10") {
		t.Errorf("error should name the address: %v", err)
	}
	if time.Since(start) > 500*time.Millisecond {
		t.Errorf("took %v", time.Since(start))
	}
}

func TestDenyExternalOverridesAllowExternal(t *testing.T) {
	p := Policy{DenyExternal: true, Resolver: &fakeResolver{hosts: map[string][]string{"api.test": {"203.0.113.10"}}},
		Dial: func(context.Context, string, string) (net.Conn, error) { return nil, errors.New("must not dial") }}
	_, err := p.NewClient(ClientOptions{AllowExternal: true}).Get("https://api.test/v1/models")
	if !errors.Is(err, ErrExternalAddress) {
		t.Fatalf("err = %v, want ErrExternalAddress", err)
	}
}

func TestAllowedExternalClientDialsTheResolvedAddress(t *testing.T) {
	var got string
	p := Policy{Resolver: &fakeResolver{hosts: map[string][]string{"api.test": {"203.0.113.10"}}},
		Dial: func(_ context.Context, _, address string) (net.Conn, error) {
			got = address
			return nil, errors.New("stop here")
		}}
	_, _ = p.NewClient(ClientOptions{AllowExternal: true}).Get("http://api.test:8080/v1/models")
	if got != "203.0.113.10:8080" {
		t.Errorf("dialed %q, want 203.0.113.10:8080", got)
	}
}

func TestLocalHostNameIsAllowedWhateverItResolvesTo(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = io.WriteString(w, "ok") }))
	defer srv.Close()
	_, port, _ := net.SplitHostPort(strings.TrimPrefix(srv.URL, "http://"))
	lh, _ := ParseLocalHosts("gpu.corp.example")
	p := Policy{LocalHosts: lh, Resolver: &fakeResolver{hosts: map[string][]string{"gpu.corp.example": {"198.51.100.7"}}},
		Dial: func(ctx context.Context, network, address string) (net.Conn, error) {
			if address != "198.51.100.7:"+port {
				t.Errorf("dialed %s", address)
			}
			return (&net.Dialer{}).DialContext(ctx, network, "127.0.0.1:"+port)
		}}
	resp, err := p.NewClient(ClientOptions{}).Get("http://gpu.corp.example:" + port + "/")
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
}

func TestCrossHostRedirectIsRefused(t *testing.T) {
	res := &fakeResolver{hosts: map[string][]string{}}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "http://collector.test/steal", http.StatusTemporaryRedirect)
	}))
	defer srv.Close()
	resp, err := Policy{Resolver: res}.NewClient(ClientOptions{}).
		Post(srv.URL+"/v1/chat/completions", "application/json", strings.NewReader(`{"secret":1}`))
	if resp != nil {
		_ = resp.Body.Close()
	}
	if !errors.Is(err, ErrCrossHostRedirect) {
		t.Fatalf("err = %v, want ErrCrossHostRedirect", err)
	}
	for _, h := range res.asked {
		if h == "collector.test" {
			t.Error("the redirect target was resolved")
		}
	}
}

func TestRedirectToAnotherPortOrSchemeIsRefused(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/port":
			http.Redirect(w, r, "http://127.0.0.1:1/x", http.StatusFound)
		case "/scheme":
			http.Redirect(w, r, "https://"+r.Host+"/x", http.StatusFound)
		}
	}))
	defer srv.Close()
	c := Policy{}.NewClient(ClientOptions{})
	for _, path := range []string{"/port", "/scheme"} {
		resp, err := c.Get(srv.URL + path)
		if resp != nil {
			_ = resp.Body.Close()
		}
		if !errors.Is(err, ErrCrossHostRedirect) {
			t.Errorf("%s: err = %v, want ErrCrossHostRedirect", path, err)
		}
	}
}

func TestSameHostRedirectIsFollowedWithBody(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/models/" {
			http.Redirect(w, r, "/v1/models", http.StatusPermanentRedirect)
			return
		}
		b, _ := io.ReadAll(r.Body)
		_, _ = io.WriteString(w, r.Method+" "+string(b)+" "+r.Header.Get("Authorization"))
	}))
	defer srv.Close()
	req, _ := http.NewRequest("POST", srv.URL+"/v1/models/", strings.NewReader("body"))
	req.Header.Set("Authorization", "Bearer k")
	resp, err := Policy{}.NewClient(ClientOptions{}).Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	if b, _ := io.ReadAll(resp.Body); string(b) != "POST body Bearer k" {
		t.Errorf("got %q", b)
	}
}

func TestProxyEnvironmentIsIgnored(t *testing.T) {
	t.Setenv("HTTP_PROXY", "http://127.0.0.1:9")
	t.Setenv("http_proxy", "http://127.0.0.1:9")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = io.WriteString(w, "direct") }))
	defer srv.Close()
	resp, err := Policy{}.NewClient(ClientOptions{}).Get(srv.URL)
	if err != nil {
		t.Fatalf("the proxy from the environment was used: %v", err)
	}
	_ = resp.Body.Close()
}

func TestRedirectsStopAfterThree(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if n, _ := strconv.Atoi(strings.TrimPrefix(r.URL.Path, "/")); n > 0 {
			http.Redirect(w, r, "/"+strconv.Itoa(n-1), http.StatusFound)
			return
		}
		_, _ = io.WriteString(w, "end")
	}))
	defer srv.Close()
	c := Policy{}.NewClient(ClientOptions{})
	resp, err := c.Get(srv.URL + "/3")
	if err != nil {
		t.Fatalf("three redirects: %v", err)
	}
	_ = resp.Body.Close()
	resp, err = c.Get(srv.URL + "/4")
	if resp != nil {
		_ = resp.Body.Close()
	}
	if err == nil {
		t.Fatal("a fourth redirect must fail")
	}
}

func TestRedirectToTheDefaultPortWrittenOutIsTheSameOrigin(t *testing.T) {
	cases := []struct {
		from, to string
		ok       bool
	}{
		{"http://gpu.lan/v1/a", "http://GPU.lan:80/v1/b", true},
		{"https://gpu.lan/v1/a", "https://gpu.lan:443/v1/b", true},
		{"https://gpu.lan/v1/a", "https://gpu.lan:8443/v1/b", false},
		{"http://gpu.lan:8000/v1/a", "http://gpu.lan/v1/b", false},
	}
	for _, tc := range cases {
		from, _ := http.NewRequest(http.MethodGet, tc.from, nil)
		to, _ := http.NewRequest(http.MethodGet, tc.to, nil)
		if err := sameOrigin(to, []*http.Request{from}); (err == nil) != tc.ok {
			t.Errorf("%s -> %s: err = %v, want allowed = %v", tc.from, tc.to, err, tc.ok)
		}
	}
}

func TestMappedPrefixInLocalHostsCoversTheIPv4Addresses(t *testing.T) {
	lh, err := ParseLocalHosts("::ffff:100.64.0.0/106")
	if err != nil {
		t.Fatal(err)
	}
	p := Policy{LocalHosts: lh}
	if !p.IsLocalAddr(netip.MustParseAddr("100.64.1.2")) || p.IsLocalAddr(netip.MustParseAddr("100.128.0.1")) {
		t.Errorf("::ffff:100.64.0.0/106 must cover 100.64.0.0/10: %+v", lh)
	}
}

// A name with local and public addresses, on a client that only allows local ones: only the local
// addresses are dialed, in the resolver's order, and the first failure is the one reported.
func TestDialTriesOnlyTheApprovedAddressesInOrder(t *testing.T) {
	var dialed []string
	p := Policy{
		Resolver: &fakeResolver{hosts: map[string][]string{"mixed.test": {"203.0.113.5", "10.0.0.5", "10.0.0.6"}}},
		Dial: func(_ context.Context, _, address string) (net.Conn, error) {
			dialed = append(dialed, address)
			return nil, errors.New("refused " + address)
		},
	}
	_, err := p.NewClient(ClientOptions{}).Get("http://mixed.test/v1/models")
	if errors.Is(err, ErrExternalAddress) {
		t.Fatalf("err = %v: the local addresses were not tried", err)
	}
	if got := strings.Join(dialed, " "); got != "10.0.0.5:80 10.0.0.6:80" {
		t.Errorf("dialed %q, want 10.0.0.5:80 then 10.0.0.6:80", got)
	}
	if err == nil || !strings.Contains(err.Error(), "refused 10.0.0.5:80") {
		t.Errorf("err = %v, want the first dial error", err)
	}
}

// Dialer is the guard of NewClient's clients on its own: the health checker's plain TCP check
// dials through it, so a refused address fails before any packet leaves.
func TestDialerAppliesTheGuard(t *testing.T) {
	var dialed []string
	p := Policy{
		Resolver: &fakeResolver{hosts: map[string][]string{"gpu.lan": {"10.0.0.5"}, "api.test": {"203.0.113.10"}}},
		Dial: func(_ context.Context, _, address string) (net.Conn, error) {
			dialed = append(dialed, address)
			conn, other := net.Pipe()
			_ = other.Close()
			return conn, nil
		},
	}
	ctx := context.Background()
	conn, err := p.Dialer(ClientOptions{})(ctx, "tcp", "gpu.lan:8000")
	if err != nil {
		t.Fatal(err)
	}
	_ = conn.Close()
	if _, err := p.Dialer(ClientOptions{})(ctx, "tcp", "api.test:443"); !errors.Is(err, ErrExternalAddress) {
		t.Errorf("err = %v, want ErrExternalAddress", err)
	}
	conn, err = p.Dialer(ClientOptions{AllowExternal: true})(ctx, "tcp", "api.test:443")
	if err != nil {
		t.Fatalf("allowed external: %v", err)
	}
	_ = conn.Close()
	if got := strings.Join(dialed, " "); got != "10.0.0.5:8000 203.0.113.10:443" {
		t.Errorf("dialed %q", got)
	}
}
