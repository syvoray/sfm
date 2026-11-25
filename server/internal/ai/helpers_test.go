// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package ai_test

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/netip"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/syvoray/sfm/server/internal/ai"
	"github.com/syvoray/sfm/server/internal/ai/adapters"
	"github.com/syvoray/sfm/server/internal/ai/catalog"
	"github.com/syvoray/sfm/server/internal/apperr"
	"github.com/syvoray/sfm/server/internal/events"
	"github.com/syvoray/sfm/server/internal/fakeai"
	"github.com/syvoray/sfm/server/internal/secrets"
	"github.com/syvoray/sfm/server/internal/store"
	"github.com/syvoray/sfm/server/internal/testutil/pgtest"
)

type fakeHub struct {
	mu     sync.Mutex
	events []events.Event
}

func (h *fakeHub) Publish(e events.Event) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.events = append(h.events, e)
}

func (h *fakeHub) Events() []events.Event {
	h.mu.Lock()
	defer h.mu.Unlock()
	return slices.Clone(h.events)
}

type fakeQueue struct {
	mu       sync.Mutex
	released []string
	every    map[string]func(context.Context) error
}

func (q *fakeQueue) Release(_ context.Context, reason string) (int, error) {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.released = append(q.released, reason)
	return 0, nil
}

func (q *fakeQueue) Every(name string, _ time.Duration, fn func(context.Context) error) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.every == nil {
		q.every = map[string]func(context.Context) error{}
	}
	q.every[name] = fn
}

func (q *fakeQueue) Released() []string {
	q.mu.Lock()
	defer q.mu.Unlock()
	return slices.Clone(q.released)
}

func (q *fakeQueue) Reset() {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.released = nil
}

type fakeResolver struct {
	mu    sync.Mutex
	hosts map[string]string
}

func (r *fakeResolver) Set(host, ip string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.hosts[host] = ip
}

func (r *fakeResolver) LookupNetIP(_ context.Context, _, host string) ([]netip.Addr, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	ip, ok := r.hosts[host]
	if !ok {
		return nil, &net.DNSError{Err: "no such host", Name: host, IsNotFound: true}
	}
	return []netip.Addr{netip.MustParseAddr(ip)}, nil
}

// env is a service over a fresh database with a fake provider. Host names resolve through res; a dial
// to anything but 127.0.0.1 lands on the fake provider and is counted; refuse makes every dial fail.
type env struct {
	t      *testing.T
	st     *store.Store
	svc    *ai.Service
	fake   *fakeai.Server
	hub    *fakeHub
	queue  *fakeQueue
	res    *fakeResolver
	refuse atomic.Bool
	dials  atomic.Int32
	cfg    ai.Config
	deps   ai.Deps
}

func newEnv(t *testing.T, opts ...func(*ai.Config)) *env {
	t.Helper()
	ctx := context.Background()
	dsn := pgtest.NewDatabase(t)
	if _, err := store.Migrate(ctx, dsn); err != nil {
		t.Fatal(err)
	}
	st, err := store.Open(ctx, dsn, 10*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(st.Close)
	kr, err := secrets.New(bytes.Repeat([]byte{7}, 32))
	if err != nil {
		t.Fatal(err)
	}
	e := &env{t: t, st: st, fake: fakeai.New(), hub: &fakeHub{}, queue: &fakeQueue{}, res: &fakeResolver{hosts: map[string]string{}}}
	t.Cleanup(e.fake.Close)
	e.cfg = ai.Config{External: "allow", HealthInterval: time.Hour}
	for _, o := range opts {
		o(&e.cfg)
	}
	fakeAddr := strings.TrimSuffix(strings.TrimPrefix(e.fake.URL(), "http://"), "/v1")
	e.deps = ai.Deps{Store: st, Keyring: kr, Protocols: adapters.New(), Events: e.hub, Resolver: e.res,
		Logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
		Dial: func(ctx context.Context, network, address string) (net.Conn, error) {
			if !strings.HasPrefix(address, "127.0.0.1:") {
				e.dials.Add(1)
				address = fakeAddr
			}
			if e.refuse.Load() {
				return nil, &net.OpError{Op: "dial", Net: network, Err: syscall.ECONNREFUSED}
			}
			return (&net.Dialer{}).DialContext(ctx, network, address)
		}}
	e.svc = e.start(e.cfg)
	return e
}

// start builds another service over the same database: another process.
func (e *env) start(cfg ai.Config) *ai.Service {
	e.t.Helper()
	s, err := ai.New(cfg, e.deps)
	if err != nil {
		e.t.Fatal(err)
	}
	s.AttachQueue(e.queue)
	ai.SetRetryBaseForTest(s, time.Millisecond)
	return s
}

func ptr[T any](v T) *T { return &v }

func (e *env) fakeConn(name string) ai.Connection {
	e.t.Helper()
	c, err := e.svc.CreateConnection(context.Background(), ai.ConnectionInput{Name: ptr(name), Preset: "openai-compatible", BaseURL: ptr(e.fake.URL())})
	if err != nil {
		e.t.Fatal(err)
	}
	return c
}

func (e *env) model(conn uuid.UUID, name string, roles ...ai.Role) ai.Model {
	e.t.Helper()
	in := ai.ModelInput{ConnectionID: conn, Name: name, Roles: roles}
	if slices.Contains(roles, ai.RoleRerank) {
		in.Adapters = map[ai.Role]string{ai.RoleRerank: catalog.AdapterRerankHTTP}
	}
	m, err := e.svc.CreateModel(context.Background(), in)
	if err != nil {
		e.t.Fatal(err)
	}
	return m
}

// ready binds role to a model with a passed probe, without running the real test.
func (e *env) ready(role ai.Role, conn uuid.UUID, name string) ai.Model {
	e.t.Helper()
	m := e.model(conn, name, role)
	ai.BindForTest(e.t, e.svc, role, m.ID)
	ai.ProbeForTest(e.t, e.svc, m.ID, role, ai.ProbePassed)
	return m
}

func allBudgets(mode string) ai.Budgets {
	b := ai.Budgets{}
	for _, r := range ai.Roles {
		b[r] = ai.Budget{Mode: mode}
	}
	return b
}

func wantAppErr(t *testing.T, err error, kind apperr.Kind, code string) {
	t.Helper()
	var ae *apperr.Error
	if !errors.As(err, &ae) || ae.Kind != kind || ae.Code != code {
		t.Errorf("err = %v, want %s/%s", err, kind, code)
	}
}

// readyWith is ready with a manual profile set when the model is created.
func (e *env) readyWith(role ai.Role, conn uuid.UUID, name string, manual *catalog.Profile) ai.Model {
	e.t.Helper()
	in := ai.ModelInput{ConnectionID: conn, Name: name, Roles: []ai.Role{role}, Manual: manual}
	if role == ai.RoleRerank {
		in.Adapters = map[ai.Role]string{ai.RoleRerank: catalog.AdapterRerankHTTP}
	}
	m, err := e.svc.CreateModel(context.Background(), in)
	if err != nil {
		e.t.Fatal(err)
	}
	ai.BindForTest(e.t, e.svc, role, m.ID)
	ai.ProbeForTest(e.t, e.svc, m.ID, role, ai.ProbePassed)
	return m
}

// withProtocols is another service over the same database that builds its adapters with p.
func (e *env) withProtocols(p ai.Protocols) *ai.Service {
	e.t.Helper()
	d := e.deps
	d.Protocols = p
	s, err := ai.New(e.cfg, d)
	if err != nil {
		e.t.Fatal(err)
	}
	s.AttachQueue(e.queue)
	ai.SetRetryBaseForTest(s, time.Millisecond)
	return s
}

// recorder wraps the real adapters and keeps every chat and embedding call. When stream is set it
// replaces the adapter's ChatStream.
type recorder struct {
	ai.Protocols
	mu     sync.Mutex
	chats  []ai.ChatCall
	embeds []ai.EmbedCall
	stream func(ctx context.Context, onDelta func(string)) (ai.ChatResult, error)
}

func (r *recorder) Chat(adapter string, ep ai.Endpoint) (ai.ChatProtocol, error) {
	p, err := r.Protocols.Chat(adapter, ep)
	if err != nil {
		return nil, err
	}
	return &recChat{r: r, inner: p}, nil
}

func (r *recorder) Embed(adapter string, ep ai.Endpoint) (ai.EmbedProtocol, error) {
	p, err := r.Protocols.Embed(adapter, ep)
	if err != nil {
		return nil, err
	}
	return recEmbed{r: r, inner: p}, nil
}

func (r *recorder) lastChat() ai.ChatCall {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.chats[len(r.chats)-1]
}

func (r *recorder) count() (chats, embeds int) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.chats), len(r.embeds)
}

type recChat struct {
	r     *recorder
	inner ai.ChatProtocol
}

func (c *recChat) Chat(ctx context.Context, call ai.ChatCall) (ai.ChatResult, error) {
	c.r.mu.Lock()
	c.r.chats = append(c.r.chats, call)
	c.r.mu.Unlock()
	return c.inner.Chat(ctx, call)
}

func (c *recChat) ChatStream(ctx context.Context, call ai.ChatCall, onDelta func(string)) (ai.ChatResult, error) {
	c.r.mu.Lock()
	c.r.chats = append(c.r.chats, call)
	stream := c.r.stream
	c.r.mu.Unlock()
	if stream != nil {
		return stream(ctx, onDelta)
	}
	return c.inner.ChatStream(ctx, call, onDelta)
}

type recEmbed struct {
	r     *recorder
	inner ai.EmbedProtocol
}

func (e recEmbed) Embed(ctx context.Context, call ai.EmbedCall) (ai.EmbedResult, error) {
	e.r.mu.Lock()
	e.r.embeds = append(e.r.embeds, call)
	e.r.mu.Unlock()
	return e.inner.Embed(ctx, call)
}

func userText(texts ...string) []ai.Message {
	parts := make([]ai.Part, len(texts))
	for i, s := range texts {
		parts[i] = ai.Part{Text: s}
	}
	return []ai.Message{{Role: "user", Parts: parts}}
}

// makeWAV is silence: mono, 16 kHz, 16-bit PCM.
func makeWAV(seconds float64) []byte {
	data := int(seconds*16000) * 2
	b := make([]byte, 44+data)
	copy(b, "RIFF")
	binary.LittleEndian.PutUint32(b[4:], uint32(36+data))
	copy(b[8:], "WAVEfmt ")
	binary.LittleEndian.PutUint32(b[16:], 16)
	binary.LittleEndian.PutUint16(b[20:], 1)
	binary.LittleEndian.PutUint16(b[22:], 1)
	binary.LittleEndian.PutUint32(b[24:], 16000)
	binary.LittleEndian.PutUint32(b[28:], 32000)
	binary.LittleEndian.PutUint16(b[32:], 2)
	binary.LittleEndian.PutUint16(b[34:], 16)
	copy(b[36:], "data")
	binary.LittleEndian.PutUint32(b[40:], uint32(data))
	return b
}
