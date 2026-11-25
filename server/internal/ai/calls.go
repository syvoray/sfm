// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package ai

import (
	"context"
	"errors"
	"fmt"
	"os"
	"slices"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/syvoray/sfm/server/internal/ai/catalog"
	"github.com/syvoray/sfm/server/internal/ai/netguard"
	"github.com/syvoray/sfm/server/internal/store/db"
)

// Timeouts and defaults of the calls.
const (
	embedTimeout         = 60 * time.Second  // per batch
	rerankTimeout        = 30 * time.Second  // per batch
	asrTimeout           = 300 * time.Second // per clip
	writeTimeout         = 10 * time.Second  // recording a failure or the usage
	rerankLLMBatch       = 30                // adapters.RerankLLMBatch; package ai cannot import adapters
	defaultRerankMaxDocs = 64
	defaultASRMaxClip    = 30
	defaultASRMaxBytes   = 26214400
	defaultEmbedBatch    = 32
	defaultRoleSlots     = 2
	maxFailureMessage    = 500
)

// providerFailures are the statuses that mark the model failing.
var providerFailures = []int{404, 408, 425, 500, 502, 503, 504, 529}

// attempt runs one provider request through the connection's gate, with the retries of retry.
type attempt func(ctx context.Context, fn func(context.Context) error) error

// answered is what a call body reports: whether the provider answered, and what that used.
type answered struct {
	usage Usage
	cost  *float64
	ok    bool
}

// boundModel is the model bound to role, checked for availability without any request.
func (s *Service) boundModel(role Role) (*modelSnap, roleRow, error) {
	sn := s.snap.Load()
	rr := sn.roles[role]
	if rr.ModelID == nil || sn.modelByID[*rr.ModelID] == nil {
		return nil, rr, fmt.Errorf("%w: %s", ErrNoModel, role)
	}
	ms := sn.modelByID[*rr.ModelID]
	if st := sn.status[role]; !st.Available {
		s.metrics.outcome(role, ms.conn.row.Name, outcomeUnavailable)
		return nil, rr, fmt.Errorf("%w: %s (%s)", ErrUnavailable, role, st.Reason)
	}
	return ms, rr, nil
}

// run is the common path of every call: the budget of background work, the role's slots, the
// timeout (longer for a cold model of a load-on-demand preset), the body, which makes its requests
// through do, then the usage, the metrics and the classification of a failure.
func (s *Service) run(ctx context.Context, ms *modelSnap, role Role, background bool, timeout time.Duration,
	body func(ctx context.Context, do attempt) (answered, error)) error {
	cs := ms.conn
	conn := cs.row.Name
	if background {
		if err := s.checkBudget(ctx, ms, role); err != nil {
			if errors.Is(err, ErrBudget) {
				s.metrics.outcome(role, conn, outcomeBudget)
			}
			return err
		}
	}
	release, err := s.roleGate(role).acquire(ctx, !background)
	if err != nil {
		return err
	}
	defer release()
	g, base := s.connGate(cs), s.retryBaseNow()
	do := func(ctx context.Context, fn func(context.Context) error) error {
		return retry(ctx, g, !background, base, fn)
	}
	var cold time.Duration
	if cs.preset.LoadOnDemand {
		cold = time.Duration(cs.preset.ColdStartSeconds) * time.Second
	}
	cctx, cancel := context.WithTimeout(ctx, s.warmth.timeout(ms.row.ID, timeout, cold))
	defer cancel()
	start := time.Now()
	a, err := body(cctx, do)
	if a.ok {
		s.warmth.touch(ms.row.ID)
		s.metrics.took(role, conn, time.Since(start))
		cost := costOf(role, a.usage, a.cost, ms.profile.Price)
		s.metrics.metered(role, conn, a.usage, cost)
		wctx, wcancel := context.WithTimeout(context.WithoutCancel(ctx), writeTimeout)
		if merr := s.meter.record(wctx, cs.row.ID, ms.row.ID, role, background, a.usage, cost); merr != nil {
			s.log.Warn("ai: metering a call failed", "role", role, "err", merr)
		}
		wcancel()
	}
	if err == nil {
		s.metrics.outcome(role, conn, outcomeOK)
		return nil
	}
	err = s.classify(ctx, cctx, ms, role, background, err)
	if errors.Is(err, ErrUnavailable) {
		s.metrics.outcome(role, conn, outcomeUnavailable)
	} else {
		s.metrics.outcome(role, conn, outcomeError)
	}
	return err
}

// checkBudget refuses background work once the connection's budget for role is spent today (UTC),
// and under a budget in dollars that the model's price cannot measure.
func (s *Service) checkBudget(ctx context.Context, ms *modelSnap, role Role) error {
	cs := ms.conn
	b, ok := cs.row.Budgets[role]
	if !ok || b.Mode == "" || b.Mode == BudgetUnlimited {
		return nil
	}
	if unmeasurable(b, ms, role) {
		return fmt.Errorf("%w: the %s budget of %s is in US dollars and %s has no price", ErrBudget, role, cs.row.Name, ms.row.Name)
	}
	spentToday, err := s.meter.spentToday(ctx)
	if err != nil {
		return err
	}
	if b.exhausted(spentToday[budgetKey{Conn: cs.row.ID, Role: role}]) {
		return fmt.Errorf("%w: %s on %s", ErrBudget, role, cs.row.Name)
	}
	return nil
}

// classify records what a failure says about the connection or the model (Review Focus 1) and
// returns the error the caller sees.
func (s *Service) classify(caller, own context.Context, ms *modelSnap, role Role, background bool, err error) error {
	if caller.Err() != nil {
		return err // the caller gave up: nothing is wrong with the provider
	}
	cs := ms.conn
	msg := cutUTF8(err.Error(), maxFailureMessage)
	wctx, cancel := context.WithTimeout(context.WithoutCancel(caller), writeTimeout)
	defer cancel()
	q := s.store.Queries()
	var pe *ProviderError
	isProvider := errors.As(err, &pe)
	var na notAdmitted
	var write error
	switch {
	case errors.As(err, &na):
		return fmt.Errorf("%w: %s: %w", ErrUnavailable, role, err) // the provider was never asked
	case errors.Is(err, netguard.ErrExternalAddress) && cs.row.Locality == netguard.Local:
		// The name now resolves outside the local network: it must be confirmed as external.
		_, write = q.SetAIConnectionLocality(wctx, db.SetAIConnectionLocalityParams{
			ID: cs.row.ID, Locality: string(netguard.External), ExternalConfirmed: false, UpdatedAt: cs.row.UpdatedAt})
	case transportFailure(own, err) || isProvider && (pe.Status == 401 || pe.Status == 403):
		_, write = q.SetAIConnectionHealth(wctx, db.SetAIConnectionHealthParams{ID: cs.row.ID, Health: HealthDown, HealthError: msg,
			UpdatedAt: cs.row.UpdatedAt})
	case isProvider && slices.Contains(providerFailures, pe.Status):
		write = q.SetAIModelDown(wctx, db.SetAIModelDownParams{ID: ms.row.ID, DownError: msg})
	case errors.Is(err, context.DeadlineExceeded) && own.Err() != nil:
		if !background {
			return fmt.Errorf("%w: %s did not answer in time: %w", ErrUnavailable, role, err)
		}
		write = q.SetAIModelDown(wctx, db.SetAIModelDownParams{ID: ms.row.ID, DownError: "the model did not answer within the call's timeout"})
	case isProvider && pe.Status == 429:
		return fmt.Errorf("%w: %w", ErrUnavailable, err) // a lasting 429 records nothing
	case isProvider:
		return fmt.Errorf("ai: %w", err)
	default:
		return err
	}
	if write != nil {
		s.log.Warn("ai: recording a failure failed", "role", role, "err", write)
	}
	if rerr := s.reload(wctx, true); rerr != nil {
		s.log.Warn("ai: reload after a failure failed", "err", rerr)
	}
	return fmt.Errorf("%w: %w", ErrUnavailable, err)
}

// roleGate is the role's semaphore, sized by the binding's concurrency.
func (s *Service) roleGate(role Role) *gate {
	n := s.snap.Load().roles[role].Concurrency
	if n <= 0 {
		n = defaultRoleSlots
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	g := s.roleGates[role]
	if g == nil {
		g = newGate(n, 0)
		s.roleGates[role] = g
	} else {
		g.resize(n, 0)
	}
	return g
}

// connGate is the connection's gate, sized by its limits.
func (s *Service) connGate(cs *connSnap) *gate {
	s.mu.Lock()
	defer s.mu.Unlock()
	g := s.gates[cs.row.ID]
	if g == nil {
		g = newGate(cs.row.MaxConcurrency, cs.row.RequestsPerMinute)
		s.gates[cs.row.ID] = g
	} else {
		g.resize(cs.row.MaxConcurrency, cs.row.RequestsPerMinute)
	}
	return g
}

func (s *Service) retryBaseNow() time.Duration {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.retryBase
}

// guardedChat sends every request of a chat protocol through attempt, so the repairs of
// StructuredChat and the batches of rerank-llm each get the gate and the retries.
type guardedChat struct {
	inner    ChatProtocol
	do       attempt
	answered bool
}

func (g *guardedChat) Chat(ctx context.Context, call ChatCall) (ChatResult, error) {
	var res ChatResult
	err := g.do(ctx, func(ctx context.Context) error {
		r, err := g.inner.Chat(ctx, call)
		if err == nil {
			res = r
		}
		return err
	})
	if err == nil {
		g.answered = true
	}
	return res, err
}

func (g *guardedChat) ChatStream(ctx context.Context, call ChatCall, onDelta func(string)) (ChatResult, error) {
	var res ChatResult
	err := g.do(ctx, func(ctx context.Context) error {
		r, err := g.inner.ChatStream(ctx, call, onDelta)
		if err == nil {
			res = r
		}
		return err
	})
	if err == nil {
		g.answered = true
	}
	return res, err
}

// chatRef is how rerank-llm and asr-chat reach the chat protocol of ms.
func (s *Service) chatRef(ms *modelSnap, do attempt) (ChatRef, *guardedChat, error) {
	return s.chatRefOn(ms, ms.conn.endpoint, do)
}

// chatRefOn is chatRef over another endpoint of the same connection (the health checker's own).
func (s *Service) chatRefOn(ms *modelSnap, ep Endpoint, do attempt) (ChatRef, *guardedChat, error) {
	adapter := effectiveAdapter(ms.conn.preset, ms.row.Adapters, RoleChat)
	chat, err := s.protocols.Chat(adapter, ep)
	if err != nil {
		return ChatRef{}, nil, err
	}
	g := &guardedChat{inner: chat, do: do}
	return ChatRef{Chat: g, Tier: tierOf(ms), Extra: reasoningFragment(ms, "off")}, g, nil
}

// tierOf: the profile's structured output tier, else the preset's, else json_schema.
func tierOf(ms *modelSnap) string {
	if c := ms.profile.Chat; c != nil && c.StructuredOutput != nil && *c.StructuredOutput != "" {
		return *c.StructuredOutput
	}
	if t := ms.conn.settings.Chat.StructuredOutput; t != "" {
		return t
	}
	return catalog.TierJSONSchema
}

// reasoningFragment is the request fragment of a reasoning level: the profile's, else the preset's.
func reasoningFragment(ms *modelSnap, level string) map[string]any {
	if level == "" {
		return nil
	}
	if c := ms.profile.Chat; c != nil {
		if f, ok := c.Reasoning[level]; ok {
			return copyMap(f)
		}
	}
	if f, ok := ms.conn.settings.Chat.Reasoning[level]; ok {
		return copyMap(f)
	}
	return nil
}

func copyMap(m map[string]any) map[string]any {
	if m == nil {
		return nil
	}
	out := make(map[string]any, len(m))
	for k, v := range m {
		if sub, ok := v.(map[string]any); ok {
			out[k] = copyMap(sub)
		} else {
			out[k] = v
		}
	}
	return out
}

// prepareChat resolves the model and builds the chat call of req with the use's settings.
func (s *Service) prepareChat(role Role, req ChatRequest) (*modelSnap, ChatCall, time.Duration, error) {
	if role != RoleChat && role != RoleVision {
		return nil, ChatCall{}, 0, fmt.Errorf("ai: chat serves the chat and vision roles, not %s", role)
	}
	use, err := useOf(role, req.Use)
	if err != nil {
		return nil, ChatCall{}, 0, err
	}
	ms, rr, err := s.boundModel(role)
	if err != nil {
		return nil, ChatCall{}, 0, err
	}
	u := effectiveUse(use, rr.Uses)
	call := ChatCall{Model: ms.row.Name, System: req.System, Messages: req.Messages, Extra: reasoningFragment(ms, u.Reasoning)}
	p := ms.profile.Chat
	refuses := func(t *bool) bool { return t != nil && !*t }
	profileRefuses := p != nil && refuses(p.Temperature)
	if u.Temperature != nil && !profileRefuses && !refuses(ms.conn.settings.Chat.Temperature) {
		t := *u.Temperature
		call.Temperature = &t
	}
	maxTokens := u.MaxOutputTokens
	if p != nil && p.MaxOutputTokens != nil && *p.MaxOutputTokens < maxTokens {
		maxTokens = *p.MaxOutputTokens
	}
	if p != nil && p.ContextTokens != nil {
		if room := *p.ContextTokens - EstimatePrompt(req); room < maxTokens {
			maxTokens = room
		}
	}
	if maxTokens < MinOutputTokens {
		return nil, ChatCall{}, 0, ErrPromptTooLong
	}
	call.MaxTokens = maxTokens
	return ms, call, time.Duration(u.TimeoutMS) * time.Millisecond, nil
}

// answerText is the reply without its reasoning, or the refusal when nothing else came.
func answerText(res ChatResult) string {
	text := StripReasoning(res.Text)
	if text == "" && res.Refusal != "" {
		return res.Refusal
	}
	return text
}

func modelName(res ChatResult, ms *modelSnap) string {
	if res.Model != "" {
		return res.Model
	}
	return ms.row.Name
}

// role is RoleChat or RoleVision. Both cap the requested output to what the model's context
// window leaves after the prompt (and to the per-use maximum).
func (s *Service) Chat(ctx context.Context, role Role, req ChatRequest) (ChatResponse, error) {
	ms, call, timeout, err := s.prepareChat(role, req)
	if err != nil {
		return ChatResponse{}, err
	}
	var schema *Schema
	if len(req.Schema) > 0 {
		if schema, err = CompileSchema(req.Schema); err != nil {
			return ChatResponse{}, err
		}
	}
	proto, err := s.protocols.Chat(ms.adapters[role], ms.conn.endpoint)
	if err != nil {
		return ChatResponse{}, err
	}
	var out ChatResponse
	err = s.run(ctx, ms, role, req.Background, timeout, func(ctx context.Context, do attempt) (answered, error) {
		g := &guardedChat{inner: proto, do: do}
		if schema != nil {
			doc, res, err := StructuredChat(ctx, g, call, schema, tierOf(ms))
			a := answered{usage: res.Usage, cost: res.Cost, ok: g.answered}
			if err != nil {
				return a, err
			}
			out = ChatResponse{Text: string(doc), JSON: doc, Model: modelName(res, ms), Usage: res.Usage}
			return a, nil
		}
		res, err := g.Chat(ctx, call)
		if err != nil {
			return answered{}, err
		}
		out = ChatResponse{Text: answerText(res), Model: modelName(res, ms), Usage: res.Usage}
		return answered{usage: res.Usage, cost: res.Cost, ok: true}, nil
	})
	return out, err
}

// ChatStream calls onDelta with answer text only (reasoning blocks already removed, spec §9.8),
// sequentially on the calling goroutine, and never after it returns.
func (s *Service) ChatStream(ctx context.Context, role Role, req ChatRequest, onDelta func(text string)) (ChatResponse, error) {
	if len(req.Schema) > 0 {
		return ChatResponse{}, errors.New("ai: ChatStream takes no schema; use Chat for structured output")
	}
	ms, call, timeout, err := s.prepareChat(role, req)
	if err != nil {
		return ChatResponse{}, err
	}
	proto, err := s.protocols.Chat(ms.adapters[role], ms.conn.endpoint)
	if err != nil {
		return ChatResponse{}, err
	}
	var (
		mu        sync.Mutex // serialises onDelta, whatever goroutine the adapter calls it from
		delivered bool       // some answer text reached onDelta: a retry would repeat it
		out       ChatResponse
	)
	err = s.run(ctx, ms, role, req.Background, timeout, func(ctx context.Context, do attempt) (answered, error) {
		var res ChatResult
		err := do(ctx, func(ctx context.Context) error {
			filter := &ReasoningFilter{}
			closed := false // this attempt is over: later deltas of its adapter are dropped
			r, err := proto.ChatStream(ctx, call, func(d string) {
				mu.Lock()
				defer mu.Unlock()
				if closed {
					return
				}
				if v := filter.Write(d); v != "" {
					delivered = true
					onDelta(v)
				}
			})
			mu.Lock()
			if err == nil {
				if rest := filter.Flush(); rest != "" {
					delivered = true
					onDelta(rest)
				}
			}
			closed = true
			sent := delivered
			mu.Unlock()
			if err != nil {
				if sent {
					return stopRetry(err)
				}
				return err
			}
			res = r
			return nil
		})
		if err != nil {
			return answered{}, err
		}
		out = ChatResponse{Text: answerText(res), Model: modelName(res, ms), Usage: res.Usage}
		return answered{usage: res.Usage, cost: res.Cost, ok: true}, nil
	})
	return out, err
}

// EmbedModel identifies the embedding model bound to the embed role.
func (s *Service) EmbedModel(_ context.Context) (EmbedModel, bool) {
	sn := s.snap.Load()
	rr := sn.roles[RoleEmbed]
	if rr.ModelID == nil || sn.modelByID[*rr.ModelID] == nil {
		return EmbedModel{}, false
	}
	return embedIdentity(sn.modelByID[*rr.ModelID]), true
}

// EmbedModelByID identifies any registered model with the embed role.
func (s *Service) EmbedModelByID(_ context.Context, id uuid.UUID) (EmbedModel, bool) {
	ms := s.snap.Load().modelByID[id]
	if ms == nil || !slices.Contains(ms.row.Roles, RoleEmbed) {
		return EmbedModel{}, false
	}
	return embedIdentity(ms), true
}

func embedIdentity(ms *modelSnap) EmbedModel {
	var e catalog.EmbedProfile
	if ms.profile.Embed != nil {
		e = *ms.profile.Embed
	}
	m := EmbedModel{ID: ms.row.ID, Family: ms.family, FormatVersion: e.FormatVersion()}
	if m.Family == "" {
		m.Family = ms.row.Name
	}
	switch {
	case e.OutputDimension != nil:
		m.Dimension = *e.OutputDimension
	case e.Dimension != nil:
		m.Dimension = *e.Dimension
	}
	return m
}

// Embed returns L2-normalised vectors already reduced to the model's configured dimension.
// model is an ai_models id, so that an index target can keep using the model it was built with.
func (s *Service) Embed(ctx context.Context, model uuid.UUID, kind EmbedKind, texts []string, background bool) ([][]float32, error) {
	if len(texts) == 0 {
		return [][]float32{}, nil
	}
	ms := s.snap.Load().modelByID[model]
	if ms == nil || !slices.Contains(ms.row.Roles, RoleEmbed) {
		return nil, fmt.Errorf("%w: model %s is not a registered embedding model", ErrNoModel, model)
	}
	if reason := s.modelReason(ms, RoleEmbed); reason != "" {
		s.metrics.outcome(RoleEmbed, ms.conn.row.Name, outcomeUnavailable)
		return nil, fmt.Errorf("%w: embed (%s)", ErrUnavailable, reason)
	}
	var e catalog.EmbedProfile
	if ms.profile.Embed != nil {
		e = *ms.profile.Embed
	}
	params := e.DocumentParams
	if kind == EmbedQuery {
		params = e.QueryParams
	}
	batch := ms.conn.settings.Embed.MaxBatch
	if e.MaxBatch != nil && *e.MaxBatch > 0 {
		batch = *e.MaxBatch
	}
	if batch <= 0 {
		batch = defaultEmbedBatch
	}
	want := embedIdentity(ms).Dimension
	vectors := make([][]float32, 0, len(texts))
	proto, err := s.protocols.Embed(ms.adapters[RoleEmbed], ms.conn.endpoint)
	if err != nil {
		return nil, err
	}
	for start := 0; start < len(texts); start += batch {
		inputs := make([]string, 0, batch)
		for _, t := range texts[start:min(start+batch, len(texts))] {
			inputs = append(inputs, e.Format(string(kind), t))
		}
		err := s.run(ctx, ms, RoleEmbed, background, embedTimeout, func(ctx context.Context, do attempt) (answered, error) {
			var res EmbedResult
			if err := do(ctx, func(ctx context.Context) error {
				r, err := proto.Embed(ctx, EmbedCall{Model: ms.row.Name, Inputs: inputs, Params: params})
				if err == nil {
					res = r
				}
				return err
			}); err != nil {
				return answered{}, err
			}
			a := answered{usage: res.Usage, cost: res.Cost, ok: true}
			for _, v := range res.Vectors {
				if want > 0 && len(v) < want {
					return a, fmt.Errorf("ai: the model returned %d dimensions, fewer than the %d configured", len(v), want)
				}
				r, err := reduce(v, want)
				if err != nil {
					return a, err
				}
				vectors = append(vectors, r)
			}
			return a, nil
		})
		if err != nil {
			return nil, err
		}
	}
	return vectors, nil
}

// Rerank scores docs against query with the bound reranker, in batches of its RerankMaxDocs.
func (s *Service) Rerank(ctx context.Context, query string, docs []string) (RerankResult, error) {
	ms, _, err := s.boundModel(RoleRerank)
	if err != nil {
		return RerankResult{}, err
	}
	out := RerankResult{Scores: make([]float64, 0, len(docs))}
	if r := ms.profile.Rerank; r != nil && r.Cutoff != nil {
		out.Cutoff = *r.Cutoff
	}
	size := max(limitsOf(ms, RoleRerank).RerankMaxDocs, 1)
	adapter := ms.adapters[RoleRerank]
	for start := 0; start < len(docs); start += size {
		batch := docs[start:min(start+size, len(docs))]
		call := RerankCall{Model: ms.row.Name, Query: query, Documents: batch}
		err := s.run(ctx, ms, RoleRerank, false, rerankTimeout, func(ctx context.Context, do attempt) (answered, error) {
			var res RerankScores
			if adapter == catalog.AdapterRerankLLM {
				ref, g, err := s.chatRef(ms, do)
				if err != nil {
					return answered{}, err
				}
				proto, err := s.protocols.Rerank(adapter, ms.conn.endpoint, ref)
				if err != nil {
					return answered{}, err
				}
				res, err = proto.Rerank(ctx, call)
				a := answered{usage: res.Usage, cost: res.Cost, ok: g.answered}
				if err != nil {
					return a, err
				}
			} else {
				proto, err := s.protocols.Rerank(adapter, ms.conn.endpoint, ChatRef{})
				if err != nil {
					return answered{}, err
				}
				if err := do(ctx, func(ctx context.Context) error {
					r, err := proto.Rerank(ctx, call)
					if err == nil {
						res = r
					}
					return err
				}); err != nil {
					return answered{}, err
				}
			}
			if len(res.Scores) != len(batch) {
				return answered{usage: res.Usage, cost: res.Cost, ok: true},
					fmt.Errorf("ai: the reranker returned %d scores for %d documents", len(res.Scores), len(batch))
			}
			out.Scores = append(out.Scores, res.Scores...)
			return answered{usage: res.Usage, cost: res.Cost, ok: true}, nil
		})
		if err != nil {
			return RerankResult{}, err
		}
	}
	return out, nil
}

// Transcribe takes a mono 16 kHz WAV file no longer than Limits(RoleASR).ASRMaxClipSeconds.
func (s *Service) Transcribe(ctx context.Context, wavPath, languageHint string, background bool) (text, language string, err error) {
	ms, _, err := s.boundModel(RoleASR)
	if err != nil {
		return "", "", err
	}
	limits := limitsOf(ms, RoleASR)
	maxBytes := ms.conn.settings.ASR.MaxBytes
	if maxBytes <= 0 {
		maxBytes = defaultASRMaxBytes
	}
	fi, err := os.Stat(wavPath)
	if err != nil {
		return "", "", fmt.Errorf("ai: %w", err)
	}
	if fi.Size() > int64(maxBytes) {
		return "", "", fmt.Errorf("ai: the clip has %d bytes; the transcription model takes at most %d", fi.Size(), maxBytes)
	}
	wav, err := os.ReadFile(wavPath)
	if err != nil {
		return "", "", fmt.Errorf("ai: %w", err)
	}
	info, err := parseWAV(wav)
	if err != nil {
		return "", "", fmt.Errorf("ai: %s cannot be transcribed: %w", fi.Name(), err)
	}
	if info.Duration > time.Duration(limits.ASRMaxClipSeconds)*time.Second {
		return "", "", fmt.Errorf("ai: the clip lasts %v; the transcription model takes at most %d s", info.Duration, limits.ASRMaxClipSeconds)
	}
	adapter := ms.adapters[RoleASR]
	call := ASRCall{Model: ms.row.Name, WAV: wav, Language: languageHint}
	var res ASRResult
	err = s.run(ctx, ms, RoleASR, background, asrTimeout, func(ctx context.Context, do attempt) (answered, error) {
		ok := false
		if adapter == catalog.AdapterASRChat {
			ref, g, err := s.chatRef(ms, do)
			if err != nil {
				return answered{}, err
			}
			proto, err := s.protocols.ASR(adapter, ms.conn.endpoint, ref)
			if err != nil {
				return answered{}, err
			}
			res, err = proto.Transcribe(ctx, call)
			if err != nil {
				return answered{usage: res.Usage, cost: res.Cost, ok: g.answered}, err
			}
			ok = true
		} else {
			proto, err := s.protocols.ASR(adapter, ms.conn.endpoint, ChatRef{})
			if err != nil {
				return answered{}, err
			}
			if err := do(ctx, func(ctx context.Context) error {
				r, err := proto.Transcribe(ctx, call)
				if err == nil {
					res = r
				}
				return err
			}); err != nil {
				return answered{}, err
			}
			ok = true
		}
		if res.Usage.AudioSeconds == 0 {
			res.Usage.AudioSeconds = info.Duration.Seconds()
		}
		return answered{usage: res.Usage, cost: res.Cost, ok: ok}, nil
	})
	if err != nil {
		return "", "", err
	}
	language = res.Language
	if language == "" {
		language = languageHint
	}
	return res.Text, language, nil
}

// Limits reports the bound model's limits. For a reranker bound through the rerank-llm adapter,
// RerankMaxDocs is 30 unless the model's profile says less (spec §13.2); search uses it as the
// number of rerank candidates.
func (s *Service) Limits(role Role) (Limits, bool) {
	sn := s.snap.Load()
	rr := sn.roles[role]
	if rr.ModelID == nil || sn.modelByID[*rr.ModelID] == nil {
		return Limits{}, false
	}
	return limitsOf(sn.modelByID[*rr.ModelID], role), true
}

// limitsOf is Limits for ms, so that a call reads them from the snapshot it resolved its model in.
func limitsOf(ms *modelSnap, role Role) Limits {
	p := ms.profile
	val := func(n *int) int {
		if n == nil {
			return 0
		}
		return *n
	}
	var l Limits
	switch role {
	case RoleChat, RoleVision:
		if c := p.Chat; c != nil {
			l.ContextTokens, l.MaxOutputTokens = val(c.ContextTokens), val(c.MaxOutputTokens)
			l.MaxImages, l.MaxImageEdge = val(c.MaxImages), val(c.MaxImageEdge)
		}
	case RoleEmbed:
		if e := p.Embed; e != nil {
			l.EmbedMaxInputTokens = val(e.MaxInputTokens)
		}
	case RoleRerank:
		var maxDocs *int
		if p.Rerank != nil {
			maxDocs = p.Rerank.MaxDocs
		}
		if ms.adapters[RoleRerank] == catalog.AdapterRerankLLM {
			l.RerankMaxDocs = rerankLLMBatch
			if maxDocs != nil && *maxDocs > 0 && *maxDocs < rerankLLMBatch {
				l.RerankMaxDocs = *maxDocs
			}
		} else {
			switch {
			case maxDocs != nil && *maxDocs > 0:
				l.RerankMaxDocs = *maxDocs
			case ms.conn.settings.Rerank.MaxDocs > 0:
				l.RerankMaxDocs = ms.conn.settings.Rerank.MaxDocs
			default:
				l.RerankMaxDocs = defaultRerankMaxDocs
			}
		}
	case RoleASR:
		switch {
		case p.ASR != nil && p.ASR.MaxClipSeconds != nil && *p.ASR.MaxClipSeconds > 0:
			l.ASRMaxClipSeconds = *p.ASR.MaxClipSeconds
		case ms.conn.settings.ASR.MaxClipSeconds > 0:
			l.ASRMaxClipSeconds = ms.conn.settings.ASR.MaxClipSeconds
		default:
			l.ASRMaxClipSeconds = defaultASRMaxClip
		}
	}
	return l
}
