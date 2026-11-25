// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package search

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/syvoray/sfm/server/internal/ai"
	"github.com/syvoray/sfm/server/internal/apperr"
	"github.com/syvoray/sfm/server/internal/auth"
)

const (
	AskPassageLimit             = 12 // spec §13.4: about 12 passages
	AskMaxQuestionRunes         = 2000
	AskMaxSpaceIDs              = 50 // same limit as SearchRequest.space_ids (P06)
	AskDefaultConcurrentPerUser = 2
	AskSearchQueryRunes         = 1000 // SearchRequest.query's bound (P06): a longer question is cut for the search
)

const (
	AskOutcomeAnswered  = "answered"
	AskOutcomeNoSources = "no_sources"
)

// Stable problem codes of Ask.
const (
	AskCodeQuestionRequired = "question_required"      // 422
	AskCodeQuestionTooLong  = "question_too_long"      // 422
	AskCodeLanguageInvalid  = "language_invalid"       // 422
	AskCodeTooManySpaces    = "too_many_spaces"        // 422
	AskCodeInProgress       = "ask_in_progress"        // 429
	AskCodeNotConfigured    = "chat_not_configured"    // 503
	AskCodeUnavailable      = "chat_unavailable"       // 503
	AskCodeContextTooSmall  = "chat_context_too_small" // 503; in an error event when the AI layer refuses the fitted prompt
	AskCodeFailed           = "chat_failed"            // 503, only after the stream started
	AskCodeEmptyAnswer      = "chat_empty_answer"      // 503, only after the stream started
)

// AskRequest is one question. There is no conversation state: every request stands alone.
type AskRequest struct {
	Question string
	SpaceIDs []uuid.UUID // empty means every space the principal can read
	Filters  Filters
	Language string // BCP 47 tag of the language to answer in; empty means the language of the question
}

// AskDone closes a successful answer.
type AskDone struct {
	Outcome   string // AskOutcomeAnswered | AskOutcomeNoSources
	Usage     ai.Usage
	Degraded  []Degraded
	Citations []int // source numbers cited in the answer, ascending, no repeats
}

// AskSink receives one answer, in this order: Sources once, Delta zero or more times, Done once.
// An error from any method means the client is gone; Ask then stops the model call.
type AskSink interface {
	Sources(sources []AskSource) error
	Delta(text string) error
	Done(done AskDone) error
}

// AskPassages is the part of *Service that Ask uses.
type AskPassages interface {
	Passages(ctx context.Context, p auth.Principal, query string, spaceIDs []uuid.UUID, filters Filters, limit int) ([]Passage, []Degraded, error)
}

// AskChat is the part of *ai.Service that Ask uses.
type AskChat interface {
	ChatStream(ctx context.Context, role ai.Role, req ai.ChatRequest, onDelta func(text string)) (ai.ChatResponse, error)
	Limits(role ai.Role) (ai.Limits, bool)
	Status(role ai.Role) ai.RoleStatus
}

var (
	_ AskPassages = (*Service)(nil)
	_ AskChat     = (*ai.Service)(nil)
)

// AskOptions tune an Asker.
type AskOptions struct {
	MaxConcurrentPerUser int           // 0 means AskDefaultConcurrentPerUser
	Nonce                func() string // marker of the source delimiters; nil means 16 random hex characters
	Metrics              *AskMetrics   // nil records nothing
}

// askLanguageTag is the shape of a BCP 47 tag the contract accepts.
var askLanguageTag = regexp.MustCompile(`^[A-Za-z]{2,3}(-[A-Za-z0-9]{1,8}){0,3}$`)

// Asker answers questions from the caller's files.
type Asker struct {
	passages AskPassages
	chat     AskChat
	most     int
	nonce    func() string
	metrics  *AskMetrics

	mu     sync.Mutex
	active map[uuid.UUID]int // questions being answered, by user
}

// NewAsker builds an Asker that searches through passages and answers through chat.
func NewAsker(passages AskPassages, chat AskChat, opts AskOptions) *Asker {
	if opts.MaxConcurrentPerUser <= 0 {
		opts.MaxConcurrentPerUser = AskDefaultConcurrentPerUser
	}
	if opts.Nonce == nil {
		opts.Nonce = askRandomNonce
	}
	return &Asker{
		passages: passages, chat: chat, most: opts.MaxConcurrentPerUser, nonce: opts.Nonce, metrics: opts.Metrics,
		active: map[uuid.UUID]int{},
	}
}

// askRandomNonce is 16 random hex characters: a file cannot guess the marker of a question's
// delimiters, so it cannot forge the end of its own block.
func askRandomNonce() string {
	var b [8]byte
	_, _ = rand.Read(b[:]) // crypto/rand never returns an error
	return hex.EncodeToString(b[:])
}

// take reserves one of the user's question slots; false when they are all taken.
func (a *Asker) take(user uuid.UUID) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.active[user] >= a.most {
		return false
	}
	a.active[user]++
	return true
}

// release gives a slot back.
func (a *Asker) release(user uuid.UUID) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.active[user]--; a.active[user] <= 0 {
		delete(a.active, user)
	}
}

// Ask answers one question. An error returned before sink.Sources was called means nothing was
// sent. Client-visible failures are *apperr.Error; a client that went away yields an error that
// wraps context.Canceled.
//
// With no passage found the model is not called (an answer without a source could only be made
// up): the sources are an empty list and done says no_sources. A prompt that does not fit is
// refused before the stream; the AI layer measures with the same estimate, so it refuses the
// fitted prompt only when the chat binding changed meanwhile, and that becomes an error event.
func (a *Asker) Ask(ctx context.Context, p auth.Principal, req AskRequest, sink AskSink) (err error) {
	start := time.Now()
	started, done := false, "" // the sources were sent; the outcome of a call that ends in done
	defer func() { a.metrics.finish(start, askOutcome(err, started, done)) }()
	question := strings.TrimSpace(req.Question)
	if err := askValidate(question, req); err != nil {
		return err
	}
	// The status's Reason is never passed on: it can hold the connection's address.
	switch st := a.chat.Status(ai.RoleChat); {
	case !st.Bound:
		return apperr.New(apperr.Unavailable, AskCodeNotConfigured, "no chat model is configured")
	case !st.Available:
		return apperr.New(apperr.Unavailable, AskCodeUnavailable, "the chat model is unavailable")
	}
	if !a.take(p.UserID) {
		return apperr.New(apperr.RateLimited, AskCodeInProgress, "another question from this account is still being answered")
	}
	a.metrics.flight(1)
	defer func() {
		a.release(p.UserID)
		a.metrics.flight(-1)
	}()

	at := time.Now()
	passages, degraded, err := a.passages.Passages(ctx, p, askCutRunes(question, AskSearchQueryRunes), req.SpaceIDs, req.Filters, AskPassageLimit)
	if err != nil {
		if ctx.Err() != nil { // the client left: the search's own error (index_unavailable, search_degraded) says otherwise
			return fmt.Errorf("ask: %w", ctx.Err())
		}
		return err
	}
	a.metrics.phase("retrieval", at)
	if len(passages) == 0 {
		if err := sink.Sources(nil); err != nil {
			return askGone(err)
		}
		started = true
		if err := sink.Done(AskDone{Outcome: AskOutcomeNoSources, Degraded: degraded}); err != nil {
			return askGone(err)
		}
		done = AskOutcomeNoSources
		return nil
	}

	limits, ok := a.chat.Limits(ai.RoleChat)
	if !ok {
		return apperr.New(apperr.Unavailable, AskCodeNotConfigured, "no chat model is configured")
	}
	nonce := a.nonce()
	system := askSystemPrompt(nonce, req.Language)
	fixed := askPromptCost(system, askUserPrompt(nonce, nil, question))
	sources, fits := askFit(askRank(passages), nonce, askBudget(limits, fixed))
	a.metrics.droppedPassages(len(passages) - len(sources))
	if !fits {
		return apperr.New(apperr.Unavailable, AskCodeContextTooSmall, "the chat model's context window is too small for this question")
	}
	if err := sink.Sources(sources); err != nil {
		return askGone(err)
	}
	started = true
	if err := a.answer(ctx, start, askChatRequest(system, askUserPrompt(nonce, sources, question)), len(sources), degraded, sink); err != nil {
		return err
	}
	done = AskOutcomeAnswered
	return nil
}

// askValidate checks a question (already trimmed) against the contract's bounds.
func askValidate(question string, req AskRequest) error {
	switch {
	case question == "":
		return apperr.New(apperr.Invalid, AskCodeQuestionRequired, "question must not be empty")
	case utf8.RuneCountInString(question) > AskMaxQuestionRunes:
		return apperr.New(apperr.Invalid, AskCodeQuestionTooLong, fmt.Sprintf("question must have at most %d characters", AskMaxQuestionRunes))
	case req.Language != "" && !askLanguageTag.MatchString(req.Language):
		return apperr.New(apperr.Invalid, AskCodeLanguageInvalid, "language must be a BCP 47 tag such as pt-BR")
	case len(req.SpaceIDs) > AskMaxSpaceIDs:
		return apperr.New(apperr.Invalid, AskCodeTooManySpaces, fmt.Sprintf("space_ids must have at most %d items", AskMaxSpaceIDs))
	}
	return nil
}

// answer streams the model's answer to sink and closes it with done. The model call runs in a
// context of its own, cancelled at the first error of the sink: the client is gone. start is when
// Ask began, for the time to the first piece of the answer.
func (a *Asker) answer(ctx context.Context, start time.Time, req ai.ChatRequest, sources int, degraded []Degraded, sink AskSink) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	// ChatStream calls onDelta in sequence on this goroutine (contract §4.10); the lock costs
	// nothing and keeps a double that does otherwise from racing.
	var (
		mu       sync.Mutex
		text     strings.Builder
		deltas   int
		sinkErr  error
		returned bool // ChatStream returned: a late piece goes nowhere
	)
	onDelta := func(piece string) {
		if piece == "" {
			return
		}
		mu.Lock()
		defer mu.Unlock()
		if sinkErr != nil || returned {
			return
		}
		if deltas == 0 {
			a.metrics.phase("first_delta", start)
		}
		text.WriteString(piece)
		deltas++
		if err := sink.Delta(piece); err != nil {
			sinkErr = err
			cancel()
		}
	}
	resp, err := a.chat.ChatStream(ctx, ai.RoleChat, req, onDelta)
	mu.Lock()
	returned = true
	gone, streamed, answer := sinkErr, deltas > 0, text.String()
	mu.Unlock()
	switch {
	case gone != nil:
		return askGone(gone)
	case err != nil:
		return askChatError(ctx, err)
	}
	if !streamed && resp.Text != "" { // a provider that did not stream
		answer = resp.Text
		a.metrics.phase("first_delta", start)
		if err := sink.Delta(answer); err != nil {
			return askGone(err)
		}
	}
	if strings.TrimSpace(answer) == "" {
		return apperr.New(apperr.Unavailable, AskCodeEmptyAnswer, "the chat model returned an empty answer")
	}
	valid, unknown := askCitations(answer, sources)
	a.metrics.citations(valid, unknown)
	if err := sink.Done(AskDone{Outcome: AskOutcomeAnswered, Usage: resp.Usage, Degraded: degraded, Citations: valid}); err != nil {
		return askGone(err)
	}
	return nil
}

// askCutRunes is s cut to at most n runes.
func askCutRunes(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	return string([]rune(s)[:n])
}

// askGone reports a client that went away.
func askGone(cause error) error {
	return fmt.Errorf("ask: client gone: %w: %w", context.Canceled, cause)
}

// askChatError maps a ChatStream failure to the error Ask returns.
func askChatError(ctx context.Context, err error) error {
	switch {
	case ctx.Err() != nil:
		return fmt.Errorf("ask: %w", ctx.Err())
	case errors.Is(err, ai.ErrPromptTooLong):
		return apperr.Wrap(apperr.Unavailable, AskCodeContextTooSmall, "the chat model's context window is too small for this question", err)
	case errors.Is(err, ai.ErrNoModel):
		return apperr.Wrap(apperr.Unavailable, AskCodeNotConfigured, "no chat model is configured", err)
	case errors.Is(err, ai.ErrUnavailable):
		return apperr.Wrap(apperr.Unavailable, AskCodeUnavailable, "the chat model is unavailable", err)
	}
	return apperr.Wrap(apperr.Unavailable, AskCodeFailed, "the chat model failed while answering", err)
}
