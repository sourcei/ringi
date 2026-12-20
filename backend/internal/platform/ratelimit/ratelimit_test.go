package ratelimit

import (
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/sourcei/ringi/backend/internal/platform/kv"
)

func TestLimitsPerClientWithMemoryStore(t *testing.T) {
	now := time.Date(2026, 12, 17, 9, 0, 0, 0, time.UTC)
	l := New(kv.NewMemory(func() time.Time { return now }), slog.New(slog.NewTextHandler(io.Discard, nil)), true)
	ip := "203.0.113.7"
	h := Middleware(l, func(*http.Request) string { return ip },
		Rule{Name: "login", Method: http.MethodPost, Path: "/login", Limit: 2, Window: time.Minute},
	)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusNoContent) }))

	hit := func() *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/login", nil))
		return rec
	}
	for i := range 2 {
		if rec := hit(); rec.Code != http.StatusNoContent {
			t.Fatalf("request %d = %d", i+1, rec.Code)
		}
	}
	rec := hit()
	if rec.Code != http.StatusTooManyRequests || rec.Header().Get("Retry-After") != "60" {
		t.Fatalf("third request = %d, Retry-After %q", rec.Code, rec.Header().Get("Retry-After"))
	}
	// Another client has its own count.
	ip = "203.0.113.8"
	if rec := hit(); rec.Code != http.StatusNoContent {
		t.Fatalf("other client = %d", rec.Code)
	}
	// The window ends a minute after the first request.
	ip = "203.0.113.7"
	now = now.Add(time.Minute)
	if rec := hit(); rec.Code != http.StatusNoContent {
		t.Fatalf("after the window = %d", rec.Code)
	}
	l.Reset(t.Context(), "login:"+ip)
	if l.Count(t.Context(), "login:"+ip) != 0 {
		t.Fatal("Reset should clear the count")
	}
}
