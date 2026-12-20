// Package idempotency implements the Idempotency-Key header for POST requests.
//
// The first request with a given key runs normally and its response is cached
// in a kv.Store (Redis, or memory in the single binary) for 24 hours. Repeats with the same key and identical body replay the
// cached response. A repeat with a different body is rejected (422); a repeat
// while the first is still running is rejected (409). Server errors (5xx) are
// not cached, so the client may retry.
//
// Keys are scoped to the caller (tenant + user when authenticated) and to the
// method and path.
package idempotency

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"time"

	"github.com/sourcei/ringi/backend/internal/platform/authz"
	"github.com/sourcei/ringi/backend/internal/platform/kv"
	"github.com/sourcei/ringi/backend/internal/platform/problem"
)

// Header is the request header name.
const Header = "Idempotency-Key"

const (
	ttl       = 24 * time.Hour
	lockTTL   = 60 * time.Second
	maxBody   = 1 << 20
	maxKeyLen = 255
	minKeyLen = 8
)

var (
	errInProgress = problem.New(http.StatusConflict, "idempotency_in_progress", "A request with this Idempotency-Key is still being processed")
	errMismatch   = problem.New(http.StatusUnprocessableEntity, "idempotency_key_reused", "This Idempotency-Key was used with a different request")
	errBadKey     = problem.New(http.StatusBadRequest, "idempotency_key_invalid", "Idempotency-Key must be 8 to 255 characters")
)

type record struct {
	State   string      `json:"state"` // "running" or "done"
	ReqHash string      `json:"req_hash"`
	Status  int         `json:"status,omitempty"`
	Header  http.Header `json:"header,omitempty"`
	Body    []byte      `json:"body,omitempty"`
}

// Middleware returns the idempotency middleware. Requests for which exempt
// returns true are skipped (credential exchanges whose responses must never be
// cached).
func Middleware(store kv.Store, exempt func(*http.Request) bool) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			key := r.Header.Get(Header)
			if r.Method != http.MethodPost || key == "" || exempt(r) {
				next.ServeHTTP(w, r)
				return
			}
			if len(key) < minKeyLen || len(key) > maxKeyLen {
				problem.Write(w, r, errBadKey)
				return
			}
			body, err := io.ReadAll(io.LimitReader(r.Body, maxBody+1))
			if err != nil || len(body) > maxBody {
				problem.Write(w, r, problem.ErrBadRequest.WithDetail("request body too large or unreadable"))
				return
			}
			r.Body = io.NopCloser(bytes.NewReader(body))

			ctx := r.Context()
			rk := storeKey(ctx, r, key)
			reqHash := hashBytes(body)

			running, _ := json.Marshal(record{State: "running", ReqHash: reqHash})
			ok, err := store.SetNX(ctx, rk, running, lockTTL)
			if err != nil {
				problem.Write(w, r, problem.ErrInternal.Wrap(err))
				return
			}
			if !ok {
				replay(w, r, store, rk, reqHash)
				return
			}

			rec := &capture{ResponseWriter: w, status: http.StatusOK}
			defer func() {
				// Use a fresh context: the request context may already be cancelled.
				bg, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Second)
				defer cancel()
				if rec.status >= 500 {
					_ = store.Del(bg, rk)
					return
				}
				done, _ := json.Marshal(record{State: "done", ReqHash: reqHash, Status: rec.status, Header: replayHeaders(w.Header()), Body: rec.buf.Bytes()})
				if err := store.Set(bg, rk, done, ttl); err != nil {
					slog.WarnContext(bg, "idempotency: store response", "err", err)
				}
			}()
			next.ServeHTTP(rec, r)
		})
	}
}

func replay(w http.ResponseWriter, r *http.Request, store kv.Store, rk, reqHash string) {
	raw, found, err := store.Get(r.Context(), rk)
	if err != nil {
		problem.Write(w, r, problem.ErrInternal.Wrap(err))
		return
	}
	if !found {
		// Expired between SETNX and GET; ask the client to retry.
		problem.Write(w, r, errInProgress)
		return
	}
	var rec record
	if err := json.Unmarshal(raw, &rec); err != nil {
		problem.Write(w, r, problem.ErrInternal.Wrap(err))
		return
	}
	switch {
	case rec.ReqHash != reqHash:
		problem.Write(w, r, errMismatch)
	case rec.State != "done":
		problem.Write(w, r, errInProgress)
	default:
		for k, vs := range rec.Header {
			for _, v := range vs {
				w.Header().Add(k, v)
			}
		}
		w.Header().Set("Idempotent-Replayed", "true")
		w.WriteHeader(rec.Status)
		_, _ = w.Write(rec.Body)
	}
}

func storeKey(ctx context.Context, r *http.Request, key string) string {
	scope := "anon"
	if p, ok := authz.FromContext(ctx); ok {
		scope = p.TenantID.String() + ":" + p.UserID.String()
	}
	return "idem:" + scope + ":" + r.Method + ":" + r.URL.Path + ":" + hashBytes([]byte(key))
}

func hashBytes(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

func replayHeaders(h http.Header) http.Header {
	out := http.Header{}
	for _, k := range []string{"Content-Type", "Location"} {
		if v := h.Values(k); len(v) > 0 {
			out[k] = v
		}
	}
	return out
}

type capture struct {
	http.ResponseWriter
	status int
	buf    bytes.Buffer
}

func (c *capture) WriteHeader(code int) {
	c.status = code
	c.ResponseWriter.WriteHeader(code)
}

func (c *capture) Write(b []byte) (int, error) {
	c.buf.Write(b)
	return c.ResponseWriter.Write(b)
}
