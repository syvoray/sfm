// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package httpapi

import (
	"context"
	"errors"
	"math"
	"net/http"
	"net/netip"
	"strconv"
	"sync"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"golang.org/x/time/rate"

	"github.com/syvoray/sfm/server/internal/apperr"
	"github.com/syvoray/sfm/server/internal/httpapi/gen"
)

// limitedOps maps the operations under the credential rate limit to their op label in
// sfm_auth_attempts_total.
var limitedOps = map[string]string{
	"CreateFirstAdmin": "setup",
	"Login":            "login",
	"RefreshSession":   "refresh",
	"UpdateMe":         "me", // checks the current password: a stolen session must not test guesses freely
}

const (
	attemptBurst    = 3               // failed attempts allowed at once
	attemptEvery    = 6 * time.Second // then one more every 6 s
	clientIdleAfter = time.Hour       // a client unseen for this long is forgotten
	sweepEvery      = time.Minute
)

// authLimiter limits failed credential attempts per client address. A successful attempt gives
// its token back, so signing in many times in a row never trips the limit.
type authLimiter struct {
	now      func() time.Time
	attempts *prometheus.CounterVec

	mu        sync.Mutex
	clients   map[string]*clientBucket
	lastSweep time.Time
}

type clientBucket struct {
	lim  *rate.Limiter
	seen time.Time
}

func newAuthLimiter(attempts *prometheus.CounterVec) *authLimiter {
	return &authLimiter{now: time.Now, attempts: attempts, clients: map[string]*clientBucket{}}
}

func newAuthAttempts() *prometheus.CounterVec {
	return prometheus.NewCounterVec(prometheus.CounterOpts{
		Name: "sfm_auth_attempts_total",
		Help: "First-admin setup, sign-in and token refresh attempts, by operation and result (ok, rejected, limited, error).",
	}, []string{"op", "result"})
}

// middleware is the strict-server middleware that applies the limit to limitedOps.
func (l *authLimiter) middleware() gen.StrictMiddlewareFunc {
	return func(f gen.StrictHandlerFunc, operationID string) gen.StrictHandlerFunc {
		op, ok := limitedOps[operationID]
		if !ok {
			return f
		}
		return func(ctx context.Context, w http.ResponseWriter, r *http.Request, request any) (any, error) {
			res, at := l.reserve(limiterKey(ClientIP(r)))
			if delay := res.DelayFrom(at); delay > 0 {
				res.CancelAt(at)
				w.Header().Set("Retry-After", strconv.Itoa(int(math.Ceil(delay.Seconds()))))
				l.attempts.WithLabelValues(op, "limited").Inc()
				return nil, apperr.New(apperr.RateLimited, "", "too many attempts: try again later")
			}
			resp, err := f(ctx, w, r, request)
			l.attempts.WithLabelValues(op, resultOf(err)).Inc()
			if err == nil {
				// CancelAt must get the reservation's own time: a later one restores nothing.
				res.CancelAt(at)
			}
			return resp, err
		}
	}
}

func (l *authLimiter) reserve(key string) (*rate.Reservation, time.Time) {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	if now.Sub(l.lastSweep) >= sweepEvery {
		for k, c := range l.clients {
			if now.Sub(c.seen) > clientIdleAfter {
				delete(l.clients, k)
			}
		}
		l.lastSweep = now
	}
	c, ok := l.clients[key]
	if !ok {
		c = &clientBucket{lim: rate.NewLimiter(rate.Every(attemptEvery), attemptBurst)}
		l.clients[key] = c
	}
	c.seen = now
	return c.lim.ReserveN(now, 1), now
}

// limiterKey is the client the limit counts: its address, or for IPv6 its /64, which one
// client usually holds whole and could otherwise rotate through.
func limiterKey(ip string) string {
	a, err := netip.ParseAddr(ip)
	if err != nil || !a.Is6() || a.Is4In6() {
		return ip
	}
	return netip.PrefixFrom(a, 64).Masked().String()
}

func resultOf(err error) string {
	if err == nil {
		return "ok"
	}
	var ae *apperr.Error
	if errors.As(err, &ae) && StatusOf(ae.Kind) < http.StatusInternalServerError {
		return "rejected"
	}
	return "error"
}
