package idempotency

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/sourcei/ringi/backend/internal/platform/kv"
)

func post(h http.Handler, key, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, "/api/v1/leave-requests", strings.NewReader(body))
	if key != "" {
		req.Header.Set(Header, key)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestReplaysWithMemoryStore(t *testing.T) {
	var calls atomic.Int32
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := calls.Add(1)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		_, _ = fmt.Fprintf(w, `{"n":%d}`, n)
	})
	h := Middleware(kv.NewMemory(time.Now), func(*http.Request) bool { return false })(next)

	first := post(h, "key-12345678", `{"a":1}`)
	again := post(h, "key-12345678", `{"a":1}`)
	if first.Code != http.StatusCreated || again.Code != http.StatusCreated {
		t.Fatalf("codes = %d, %d", first.Code, again.Code)
	}
	if calls.Load() != 1 {
		t.Fatalf("handler ran %d times, want 1", calls.Load())
	}
	if again.Body.String() != first.Body.String() || again.Header().Get("Idempotent-Replayed") != "true" {
		t.Fatalf("replay = %q (%v), want %q", again.Body.String(), again.Header(), first.Body.String())
	}
	if rec := post(h, "key-12345678", `{"a":2}`); rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("reused key with a different body = %d, want 422", rec.Code)
	}
	if post(h, "", `{"a":1}`); calls.Load() != 2 {
		t.Fatal("requests without a key are not cached")
	}
}

func TestServerErrorsAreNotCached(t *testing.T) {
	var calls atomic.Int32
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if calls.Add(1) == 1 {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		w.WriteHeader(http.StatusCreated)
	})
	h := Middleware(kv.NewMemory(time.Now), func(*http.Request) bool { return false })(next)
	_ = post(h, "key-abcdefgh", `{}`)
	if rec := post(h, "key-abcdefgh", `{}`); rec.Code != http.StatusCreated || calls.Load() != 2 {
		t.Fatalf("retry after a 5xx = %d with %d calls, want a fresh run", rec.Code, calls.Load())
	}
}
