// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package ai

import (
	"context"
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/syvoray/sfm/server/internal/ai/catalog"
	"github.com/syvoray/sfm/server/internal/ai/netguard"
	"github.com/syvoray/sfm/server/internal/store/db"
)

// Timeouts and sizes of the capability tests.
const (
	probeTimeout        = 120 * time.Second
	probeContextTimeout = 300 * time.Second
	probeMaxWindow      = 32768
	probeWindowMargin   = 256
	probeCutoffShare    = 0.2 // spec §13.2: the cut-off sits this far from the irrelevant scores
	probeDetailBytes    = 200
)

// The texts of the capability tests (spec §9.5).
const (
	probeCitySystem  = "You answer with data about cities."
	probeCityRequest = "Give the capital of France, its country and its population in millions."
	probeCitySchema  = `{"type":"object","additionalProperties":false,"required":["city","country","population_millions"],` +
		`"properties":{"city":{"type":"string","minLength":1},"country":{"type":"string","minLength":1},` +
		`"population_millions":{"type":"number","minimum":0}}}`
	probeContextHead     = "The access code is 731902. Remember it.\n\n"
	probeContextFiller   = "Rivers carry water from the hills to the sea. Along the way they shape valleys, feed farms and give towns their names. "
	probeContextTail     = "\n\nWhat is the access code given at the very start of this message? Reply with only the code."
	probeContextCode     = "731902"
	probeImageQuestion   = "What number is written in this image? Reply with only the number."
	probeEmbedQuery      = "The cat is sleeping on the sofa."
	probeEmbedSimilar    = "A cat sleeps on the couch."
	probeEmbedUnrelated  = "Quarterly revenue grew twelve percent in Brazil."
	probeRerankQuery     = "capital of France"
	probeWordsNeeded     = 4
	probeContextFailure  = "the model did not see the start of a prompt of about %d tokens: the runtime cut it; raise the runtime's context window or set chat.context_tokens in the manual profile to the real window"
	probeDenyExternalMsg = "the connection is outside the local network and SFM_AI_EXTERNAL is deny"
)

var (
	probeRerankDocs = []string{"Bananas are rich in potassium.", "Paris is the capital of France.", "My bicycle has a flat tire."}
	probeRerankSets = []struct{ query, relevant, irrelevant string }{
		{"capital of France", "Paris is the capital of France.", "My bicycle has a flat tire."},
		{"boiling point of water", "The boiling point of water is 100 degrees Celsius at sea level.", "The meeting was moved to Thursday afternoon."},
		{"author of Dom Casmurro", "Dom Casmurro is a novel by Machado de Assis, the author of several Brazilian classics.", "Bananas are rich in potassium."},
	}
	probeSpeechWords = []string{"weather", "sunny", "today", "train", "arrives", "noon"}
	probeTiers       = []string{catalog.TierJSONSchema, catalog.TierJSONObject, catalog.TierPrompt}
)

// Probe runs the capability test of role against model now, stores the result, updates the probe
// layer of the model's profile and returns the result (spec §9.5). A failed test is a Probe with
// Outcome failed or error, not an error; the error is for an unknown model (NotFound, not_found), a
// role the model does not have (Invalid, role_not_served), or ctx ending before the test did, which
// stores nothing (the role stays as it was). Probes ignore budgets and confirmations (they send only
// the embedded test data), not SFM_AI_EXTERNAL=deny; their usage is metered as interactive.
func (s *Service) Probe(ctx context.Context, model uuid.UUID, role Role) (Probe, error) {
	ms := s.snap.Load().modelByID[model]
	if ms == nil {
		return Probe{}, notFound("model")
	}
	if !slices.Contains(ms.row.Roles, role) {
		return Probe{}, invalid("role_not_served", fmt.Sprintf("the model does not have the %s role", role))
	}
	start := time.Now()
	p := Probe{ID: uuid.Must(uuid.NewV7()), ModelID: model, Role: role,
		Fingerprint: probeFingerprint(ms.conn.row, ms.row, role, ms.adapters[role])}
	if ms.conn.row.Locality == netguard.External && s.policy.DenyExternal {
		p.Outcome, p.Error = ProbeError, probeDenyExternalMsg
	} else {
		pr := &prober{s: s, ms: ms, role: role, gate: s.connGate(ms.conn), base: s.retryBaseNow()}
		checks, measured, err := pr.run(ctx)
		if ctx.Err() != nil {
			return Probe{}, ctx.Err() // the caller gave up: that says nothing about the model
		}
		p.Checks, p.Measured = checks, measured
		switch {
		case err != nil:
			p.Outcome, p.Error = ProbeError, cutUTF8(err.Error(), maxProbeError)
		case slices.IndexFunc(checks, func(c Check) bool { return !c.OK }) >= 0:
			p.Outcome = ProbeFailed
			p.Error = cutUTF8(checks[slices.IndexFunc(checks, func(c Check) bool { return !c.OK })].Detail, maxProbeError)
		default:
			p.Outcome = ProbePassed
		}
	}
	p.LatencyMS = int(time.Since(start).Milliseconds())
	wctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), writeTimeout)
	defer cancel()
	var stored Probe
	err := s.store.InTx(wctx, func(_ pgx.Tx, q *db.Queries) error {
		var err error
		if stored, err = insertProbe(wctx, q, p); err != nil {
			return err
		}
		return storeProbeLayer(wctx, q, model)
	})
	if err != nil {
		return Probe{}, err
	}
	if err := s.reload(wctx, true); err != nil {
		return Probe{}, err
	}
	return stored, nil
}

// storeProbeLayer makes the probe layer of the model the overlay, in the order of Roles, of what the
// latest passed test of each role measured, as stored: under the model's row lock, so that two tests
// of one model, in this process or another, never drop each other's measurement.
func storeProbeLayer(ctx context.Context, q *db.Queries, model uuid.UUID) error {
	if _, err := q.LockAIModel(ctx, model); err != nil {
		return fmt.Errorf("ai: lock model: %w", err)
	}
	rows, err := q.LatestAIProbesForModel(ctx, model)
	if err != nil {
		return fmt.Errorf("ai: latest probes: %w", err)
	}
	byRole := map[Role]Probe{}
	for _, r := range rows {
		p, err := probeFromDB(r)
		if err != nil {
			return err
		}
		byRole[p.Role] = p
	}
	var layers []catalog.Layer
	for _, r := range Roles {
		if p, ok := byRole[r]; ok && p.Outcome == ProbePassed {
			layers = append(layers, catalog.Layer{Source: catalog.SourceProbe, Profile: p.Measured})
		}
	}
	merged, _ := catalog.Overlay(layers...)
	raw, err := document(merged)
	if err != nil {
		return err
	}
	return q.SetAIModelProbed(ctx, db.SetAIModelProbedParams{ID: model, ProfileProbed: raw})
}

// prober runs the checks of one capability test with the model's own protocols, through the
// connection's gate and the retries, and no role semaphore nor budget.
type prober struct {
	s    *Service
	ms   *modelSnap
	role Role
	gate *gate
	base time.Duration
}

func (pr *prober) run(ctx context.Context) ([]Check, catalog.Profile, error) {
	switch pr.role {
	case RoleChat:
		return pr.chat(ctx)
	case RoleVision:
		return pr.vision(ctx)
	case RoleEmbed:
		return pr.embed(ctx)
	case RoleRerank:
		return pr.rerank(ctx)
	case RoleASR:
		return pr.asr(ctx)
	}
	return nil, catalog.Profile{}, fmt.Errorf("ai: no capability test for role %q", pr.role)
}

func (pr *prober) do(ctx context.Context, fn func(context.Context) error) error {
	return retry(ctx, pr.gate, true, pr.base, fn)
}

// timeout is limit, or the cold start of a load-on-demand preset when longer.
func (pr *prober) timeout(ctx context.Context, limit time.Duration) (context.Context, context.CancelFunc) {
	var cold time.Duration
	if p := pr.ms.conn.preset; p.LoadOnDemand {
		cold = time.Duration(p.ColdStartSeconds) * time.Second
	}
	return context.WithTimeout(ctx, pr.s.warmth.timeout(pr.ms.row.ID, limit, cold))
}

// metered records what an answered request used, as interactive work.
func (pr *prober) metered(u Usage, cost *float64) {
	pr.s.warmth.touch(pr.ms.row.ID)
	c := costOf(pr.role, u, cost, pr.ms.profile.Price)
	wctx, cancel := context.WithTimeout(context.Background(), writeTimeout)
	defer cancel()
	if err := pr.s.meter.record(wctx, pr.ms.conn.row.ID, pr.ms.row.ID, pr.role, false, u, c); err != nil {
		pr.s.log.Warn("ai: metering a capability test failed", "err", err)
	}
}

// declared is the profile without the layer of the tests themselves: catalog, discovery and manual.
func (pr *prober) declared() catalog.Profile {
	var family catalog.Profile
	if f, ok := pr.s.catalog.Match(pr.ms.row.Name); ok {
		family = f.Profile
	}
	p, _ := catalog.Overlay(
		catalog.Layer{Source: catalog.SourceCatalog, Profile: family},
		catalog.Layer{Source: catalog.SourceDiscovery, Profile: pr.ms.row.Discovered},
		catalog.Layer{Source: catalog.SourceManual, Profile: pr.ms.row.Manual},
	)
	return p
}

func (pr *prober) chatProtocol() (*guardedChat, error) {
	proto, err := pr.s.protocols.Chat(pr.ms.adapters[pr.role], pr.ms.conn.endpoint)
	if err != nil {
		return nil, err
	}
	return &guardedChat{inner: proto, do: pr.do}, nil
}

func (pr *prober) chat(ctx context.Context) ([]Check, catalog.Profile, error) {
	var measured catalog.Profile
	so, tier, err := pr.structuredOutput(ctx)
	if err != nil {
		return nil, measured, err
	}
	checks := []Check{so}
	if so.OK {
		measured.Chat = &catalog.ChatProfile{StructuredOutput: ptrTo(tier)}
	}
	window, cc, err := pr.context(ctx)
	if err != nil {
		return checks, measured, err
	}
	checks = append(checks, cc)
	if cc.OK {
		if measured.Chat == nil {
			measured.Chat = &catalog.ChatProfile{}
		}
		measured.Chat.ContextTokens = ptrTo(window)
	}
	return checks, measured, nil
}

func (pr *prober) vision(ctx context.Context) ([]Check, catalog.Profile, error) {
	var measured catalog.Profile
	g, err := pr.chatProtocol()
	if err != nil {
		return nil, measured, err
	}
	cctx, cancel := pr.timeout(ctx, probeTimeout)
	res, err := g.Chat(cctx, ChatCall{Model: pr.ms.row.Name, MaxTokens: 64, Extra: reasoningFragment(pr.ms, "off"),
		Messages: []Message{{Role: "user", Parts: []Part{{Text: probeImageQuestion}, {ImageJPEG: ProbeImageJPEG()}}}}})
	cancel()
	if err != nil {
		return nil, measured, err
	}
	pr.metered(res.Usage, res.Cost)
	answer := answerText(res)
	digits := strings.Map(func(r rune) rune {
		if unicode.IsDigit(r) {
			return r
		}
		return -1
	}, answer)
	image := Check{Name: "image_number", OK: strings.Contains(digits, ProbeImageNumber)}
	if image.OK {
		measured.Chat = &catalog.ChatProfile{Images: ptrTo(true)}
	} else {
		image.Detail = cutUTF8(fmt.Sprintf("expected %s, the model answered: %s", ProbeImageNumber, answer), probeDetailBytes)
	}
	so, tier, err := pr.structuredOutput(ctx)
	if err != nil {
		return []Check{image}, measured, err
	}
	if so.OK {
		if measured.Chat == nil {
			measured.Chat = &catalog.ChatProfile{}
		}
		measured.Chat.StructuredOutput = ptrTo(tier)
	}
	return []Check{image, so}, measured, nil
}

// structuredOutput tries the tiers from the declared one down, until one gives valid JSON.
func (pr *prober) structuredOutput(ctx context.Context) (Check, string, error) {
	schema, err := CompileSchema([]byte(probeCitySchema))
	if err != nil {
		return Check{}, "", err
	}
	start := catalog.TierJSONSchema
	if c := pr.declared().Chat; c != nil && c.StructuredOutput != nil && slices.Contains(probeTiers, *c.StructuredOutput) {
		start = *c.StructuredOutput
	} else if t := pr.ms.conn.settings.Chat.StructuredOutput; slices.Contains(probeTiers, t) {
		start = t
	}
	g, err := pr.chatProtocol()
	if err != nil {
		return Check{}, "", err
	}
	var last error
	for _, tier := range probeTiers[slices.Index(probeTiers, start):] {
		call := ChatCall{Model: pr.ms.row.Name, System: probeCitySystem, MaxTokens: 512, Extra: reasoningFragment(pr.ms, "off"),
			Messages: []Message{{Role: "user", Parts: []Part{{Text: probeCityRequest}}}}}
		cctx, cancel := pr.timeout(ctx, probeTimeout)
		g.answered = false
		_, res, err := StructuredChat(cctx, g, call, schema, tier)
		cancel()
		if g.answered {
			pr.metered(res.Usage, res.Cost)
		}
		if err == nil {
			return Check{Name: "structured_output", OK: true, Detail: tier}, tier, nil
		}
		var pe *ProviderError
		refused := errors.As(err, &pe) && (pe.Status == 400 || pe.Status == 422)
		if !refused && !errors.Is(err, ErrInvalidOutput) {
			return Check{}, "", err
		}
		last = err
	}
	return Check{Name: "structured_output", Detail: cutUTF8("no structured output tier worked: "+last.Error(), probeDetailBytes)}, "", nil
}

// context checks that the model sees the start of a prompt that fills its declared window.
func (pr *prober) context(ctx context.Context) (int, Check, error) {
	window := probeMaxWindow
	if c := pr.declared().Chat; c != nil && c.ContextTokens != nil && *c.ContextTokens > 0 {
		window = min(*c.ContextTokens, probeMaxWindow)
	}
	prompt := contextPrompt(window - probeWindowMargin)
	g, err := pr.chatProtocol()
	if err != nil {
		return 0, Check{}, err
	}
	cctx, cancel := pr.timeout(ctx, probeContextTimeout)
	defer cancel()
	res, err := g.Chat(cctx, ChatCall{Model: pr.ms.row.Name, MaxTokens: 32, Extra: reasoningFragment(pr.ms, "off"),
		Messages: []Message{{Role: "user", Parts: []Part{{Text: prompt}}}}})
	var pe *ProviderError
	if errors.As(err, &pe) && (pe.Status == 400 || pe.Status == 413 || pe.Status == 422) {
		return 0, Check{Name: "context", Detail: cutUTF8(pe.Message, maxProbeError)}, nil
	}
	if err != nil {
		return 0, Check{}, err
	}
	pr.metered(res.Usage, res.Cost)
	counted := res.Usage.InputTokens == 0 || res.Usage.InputTokens*8 >= len(prompt)
	if !strings.Contains(answerText(res), probeContextCode) || !counted {
		return 0, Check{Name: "context", Detail: fmt.Sprintf(probeContextFailure, window)}, nil
	}
	return window, Check{Name: "context", OK: true, Detail: fmt.Sprintf("%d tokens", window)}, nil
}

// contextPrompt is the code, the filler repeated and the question, at most budget tokens by
// EstimatePrompt.
func contextPrompt(budget int) string {
	build := func(n int) string {
		return probeContextHead + strings.Repeat(probeContextFiller, n) + probeContextTail
	}
	estimate := func(text string) int {
		return EstimatePrompt(ChatRequest{Messages: []Message{{Role: "user", Parts: []Part{{Text: text}}}}})
	}
	n := max((3*budget-len(probeContextHead)-len(probeContextTail))/len(probeContextFiller), 0)
	for n > 0 && estimate(build(n)) > budget {
		n--
	}
	return build(n)
}

func (pr *prober) embed(ctx context.Context) ([]Check, catalog.Profile, error) {
	var measured catalog.Profile
	proto, err := pr.s.protocols.Embed(pr.ms.adapters[RoleEmbed], pr.ms.conn.endpoint)
	if err != nil {
		return nil, measured, err
	}
	var e catalog.EmbedProfile
	if pr.ms.profile.Embed != nil {
		e = *pr.ms.profile.Embed
	}
	call := func(kind EmbedKind, texts ...string) ([][]float32, error) {
		inputs := make([]string, len(texts))
		for i, t := range texts {
			inputs[i] = e.Format(string(kind), t)
		}
		params := e.DocumentParams
		if kind == EmbedQuery {
			params = e.QueryParams
		}
		cctx, cancel := pr.timeout(ctx, probeTimeout)
		defer cancel()
		var res EmbedResult
		err := pr.do(cctx, func(ctx context.Context) error {
			r, err := proto.Embed(ctx, EmbedCall{Model: pr.ms.row.Name, Inputs: inputs, Params: params})
			if err == nil {
				res = r
			}
			return err
		})
		if err != nil {
			return nil, err
		}
		pr.metered(res.Usage, res.Cost)
		return res.Vectors, nil
	}
	q, err := call(EmbedQuery, probeEmbedQuery)
	if err != nil {
		return nil, measured, err
	}
	docs, err := call(EmbedDocument, probeEmbedSimilar, probeEmbedUnrelated)
	if err != nil {
		return nil, measured, err
	}
	vectors := append(q, docs...)
	dim := len(vectors[0])
	same := dim > 0 && len(vectors) == 3
	for _, v := range vectors {
		same = same && len(v) == dim
	}
	dimension := Check{Name: "dimension", OK: same, Detail: fmt.Sprintf("%d", dim)}
	if !same {
		dimension.Detail = "the vectors do not all have the same positive size"
	} else {
		measured.Embed = &catalog.EmbedProfile{Dimension: ptrTo(dim)}
	}
	nonZero := Check{Name: "non_zero", OK: true}
	for _, v := range vectors {
		if norm(v) == 0 {
			nonZero = Check{Name: "non_zero", Detail: "a vector is all zeros"}
		}
	}
	closer := Check{Name: "similar_closer"}
	if same && nonZero.OK {
		near, far := cosine(vectors[0], vectors[1]), cosine(vectors[0], vectors[2])
		closer.OK = near > far
		closer.Detail = fmt.Sprintf("similar %.3f, unrelated %.3f", near, far)
	} else {
		closer.Detail = "not measured"
	}
	return []Check{dimension, nonZero, closer}, measured, nil
}

func norm(v []float32) float64 {
	var s float64
	for _, x := range v {
		s += float64(x) * float64(x)
	}
	return math.Sqrt(s)
}

func cosine(a, b []float32) float64 {
	var dot float64
	for i := range a {
		dot += float64(a[i]) * float64(b[i])
	}
	return dot / (norm(a) * norm(b))
}

func (pr *prober) rerank(ctx context.Context) ([]Check, catalog.Profile, error) {
	var measured catalog.Profile
	score := func(query string, docs ...string) ([]float64, error) {
		cctx, cancel := pr.timeout(ctx, probeTimeout)
		defer cancel()
		call := RerankCall{Model: pr.ms.row.Name, Query: query, Documents: docs}
		adapter := pr.ms.adapters[RoleRerank]
		var res RerankScores
		if adapter == catalog.AdapterRerankLLM {
			ref, g, err := pr.s.chatRef(pr.ms, pr.do)
			if err != nil {
				return nil, err
			}
			proto, err := pr.s.protocols.Rerank(adapter, pr.ms.conn.endpoint, ref)
			if err != nil {
				return nil, err
			}
			res, err = proto.Rerank(cctx, call)
			if g.answered {
				pr.metered(res.Usage, res.Cost)
			}
			if err != nil {
				return nil, err
			}
		} else {
			proto, err := pr.s.protocols.Rerank(adapter, pr.ms.conn.endpoint, ChatRef{})
			if err != nil {
				return nil, err
			}
			if err := pr.do(cctx, func(ctx context.Context) error {
				r, err := proto.Rerank(ctx, call)
				if err == nil {
					res = r
				}
				return err
			}); err != nil {
				return nil, err
			}
			pr.metered(res.Usage, res.Cost)
		}
		if len(res.Scores) != len(docs) {
			return nil, fmt.Errorf("ai: the reranker returned %d scores for %d documents", len(res.Scores), len(docs))
		}
		return res.Scores, nil
	}
	scores, err := score(probeRerankQuery, probeRerankDocs...)
	if err != nil {
		return nil, measured, err
	}
	best := 0
	for i, sc := range scores {
		if sc > scores[best] {
			best = i
		}
	}
	first := Check{Name: "relevant_first", OK: best == 1 && scores[1] > scores[0] && scores[1] > scores[2],
		Detail: fmt.Sprintf("scores %v", scores)}
	minRelevant, maxIrrelevant := math.Inf(1), math.Inf(-1)
	for _, set := range probeRerankSets {
		sc, err := score(set.query, set.relevant, set.irrelevant)
		if err != nil {
			return nil, measured, err
		}
		minRelevant, maxIrrelevant = math.Min(minRelevant, sc[0]), math.Max(maxIrrelevant, sc[1])
	}
	separates := Check{Name: "separates", OK: minRelevant > maxIrrelevant,
		Detail: fmt.Sprintf("lowest relevant %.4g, highest irrelevant %.4g", minRelevant, maxIrrelevant)}
	if separates.OK {
		cutoff := maxIrrelevant + probeCutoffShare*(minRelevant-maxIrrelevant)
		cutoff = math.Round(cutoff*1e6) / 1e6
		measured.Rerank = &catalog.RerankProfile{Cutoff: &cutoff}
	}
	return []Check{first, separates}, measured, nil
}

func (pr *prober) asr(ctx context.Context) ([]Check, catalog.Profile, error) {
	var measured catalog.Profile
	cctx, cancel := pr.timeout(ctx, probeTimeout)
	defer cancel()
	call := ASRCall{Model: pr.ms.row.Name, WAV: ProbeSpeechWAV(), Language: "en"}
	adapter := pr.ms.adapters[RoleASR]
	var res ASRResult
	if adapter == catalog.AdapterASRChat {
		ref, g, err := pr.s.chatRef(pr.ms, pr.do)
		if err != nil {
			return nil, measured, err
		}
		proto, err := pr.s.protocols.ASR(adapter, pr.ms.conn.endpoint, ref)
		if err != nil {
			return nil, measured, err
		}
		res, err = proto.Transcribe(cctx, call)
		if g.answered {
			pr.metered(res.Usage, res.Cost)
		}
		if err != nil {
			return nil, measured, err
		}
	} else {
		proto, err := pr.s.protocols.ASR(adapter, pr.ms.conn.endpoint, ChatRef{})
		if err != nil {
			return nil, measured, err
		}
		if err := pr.do(cctx, func(ctx context.Context) error {
			r, err := proto.Transcribe(ctx, call)
			if err == nil {
				res = r
			}
			return err
		}); err != nil {
			return nil, measured, err
		}
		if res.Usage.AudioSeconds == 0 {
			if info, err := parseWAV(call.WAV); err == nil {
				res.Usage.AudioSeconds = info.Duration.Seconds()
			}
		}
		pr.metered(res.Usage, res.Cost)
	}
	heard := map[string]bool{}
	for _, w := range strings.FieldsFunc(strings.ToLower(res.Text), func(r rune) bool { return !unicode.IsLetter(r) }) {
		heard[w] = true
	}
	found := 0
	for _, w := range probeSpeechWords {
		if heard[w] {
			found++
		}
	}
	return []Check{{Name: "words", OK: found >= probeWordsNeeded, Detail: cutUTF8(res.Text, probeDetailBytes)}}, measured, nil
}
