// Package ratelimit counts requests in fixed windows in a kv.Store: Redis when
// several API processes share limits, memory in the single binary. It fails
// open: if the store is down, requests pass and the error is logged, because
// locking everyone out is worse than a brief gap.
package ratelimit

import (
	"context"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/sourcei/ringi/backend/internal/platform/kv"
	"github.com/sourcei/ringi/backend/internal/platform/problem"
)

// ErrTooMany is the problem returned when a limit is hit.
var ErrTooMany = problem.New(http.StatusTooManyRequests, "rate_limited", "Too many requests")

// Limiter checks and counts requests.
type Limiter struct {
	store   kv.Store
	log     *slog.Logger
	enabled bool
}

// New returns a limiter. A disabled limiter allows everything.
func New(store kv.Store, log *slog.Logger, enabled bool) *Limiter {
	return &Limiter{store: store, log: log, enabled: enabled && store != nil}
}

// Enabled reports whether limits are enforced.
func (l *Limiter) Enabled() bool { return l != nil && l.enabled }

// Hit counts one event for key and reports whether it is within limit per
// window. retry is how long until the window resets.
func (l *Limiter) Hit(ctx context.Context, key string, limit int, window time.Duration) (ok bool, retry time.Duration) {
	if !l.Enabled() {
		return true, 0
	}
	n, left, err := l.store.Incr(ctx, "ringi:rl:"+key, window)
	if err != nil {
		l.log.WarnContext(ctx, "rate limit check failed; allowing", "err", err)
		return true, 0
	}
	return n <= int64(limit), left
}

// Count reports the current count for key without adding to it.
func (l *Limiter) Count(ctx context.Context, key string) int {
	if !l.Enabled() {
		return 0
	}
	n, err := l.store.Count(ctx, "ringi:rl:"+key)
	if err != nil {
		return 0
	}
	return int(n)
}

// Reset clears key (for example after a successful login).
func (l *Limiter) Reset(ctx context.Context, key string) {
	if l.Enabled() {
		_ = l.store.Del(ctx, "ringi:rl:"+key)
	}
}

// Rule limits requests matching Method and Path (exact) per client IP.
// An empty Path matches every request.
type Rule struct {
	Name   string
	Method string
	Path   string
	// PathPrefix matches every path under it instead of Path exactly.
	PathPrefix string
	Limit      int
	Window     time.Duration
}

// Middleware enforces rules per client IP, answering 429 with Retry-After.
func Middleware(l *Limiter, clientIP func(*http.Request) string, rules ...Rule) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		if !l.Enabled() {
			return next
		}
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			ip := clientIP(r)
			for _, rule := range rules {
				if rule.Path != "" && (r.Method != rule.Method || r.URL.Path != rule.Path) {
					continue
				}
				if rule.PathPrefix != "" && (r.Method != rule.Method || !strings.HasPrefix(r.URL.Path, rule.PathPrefix)) {
					continue
				}
				if ok, retry := l.Hit(r.Context(), rule.Name+":"+ip, rule.Limit, rule.Window); !ok {
					TooMany(w, r, retry)
					return
				}
			}
			next.ServeHTTP(w, r)
		})
	}
}

// TooMany writes a 429 problem with a Retry-After header.
func TooMany(w http.ResponseWriter, r *http.Request, retry time.Duration) {
	secs := int(retry.Round(time.Second) / time.Second)
	if secs < 1 {
		secs = 1
	}
	w.Header().Set("Retry-After", strconv.Itoa(secs))
	problem.Write(w, r, ErrTooMany)
}
