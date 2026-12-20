package web

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
)

func testFiles() fstest.MapFS {
	return fstest.MapFS{
		"index.html":               {Data: []byte("<!doctype html><title>Ringi</title>")},
		"assets/app-abc123.js":     {Data: []byte("console.log(1)")},
		"sw.js":                    {Data: []byte("self.addEventListener('fetch',()=>{})")},
		"manifest.webmanifest":     {Data: []byte(`{"name":"Ringi"}`)},
		".keep":                    {Data: nil},
		"icons/icon-192.png":       {Data: []byte("png")},
		"assets/nested/font.woff2": {Data: []byte("woff")},
	}
}

func get(t *testing.T, h http.Handler, method, path string) *httptest.ResponseRecorder {
	t.Helper()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(method, path, nil))
	return rec
}

func TestRoutesAPIAndHealthToAPI(t *testing.T) {
	api := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusTeapot) })
	h := Handler(api, testFiles())
	for _, p := range []string{"/api/v1/auth/session", "/api", "/healthz", "/readyz"} {
		if rec := get(t, h, http.MethodGet, p); rec.Code != http.StatusTeapot {
			t.Errorf("%s went to the web app (%d), want the API", p, rec.Code)
		}
		if rec := get(t, h, http.MethodPost, p); rec.Code != http.StatusTeapot {
			t.Errorf("POST %s went to the web app (%d), want the API", p, rec.Code)
		}
	}
	// A path that only starts with "api" is a web route.
	if rec := get(t, h, http.MethodGet, "/apiary"); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "Ringi") {
		t.Errorf("/apiary = %d, want index.html", rec.Code)
	}
}

func TestServesFilesWithCacheRules(t *testing.T) {
	h := Handler(http.NotFoundHandler(), testFiles())
	cases := []struct{ path, cache, ctype string }{
		{"/assets/app-abc123.js", "public, max-age=31536000, immutable", "javascript"},
		{"/sw.js", "no-cache", "javascript"},
		{"/", "no-cache", "text/html"},
		{"/index.html", "no-cache", "text/html"},
		{"/manifest.webmanifest", "", "application/manifest+json"},
	}
	for _, c := range cases {
		rec := get(t, h, http.MethodGet, c.path)
		if rec.Code != http.StatusOK {
			t.Fatalf("%s = %d", c.path, rec.Code)
		}
		if c.cache != "" && rec.Header().Get("Cache-Control") != c.cache {
			t.Errorf("%s Cache-Control = %q, want %q", c.path, rec.Header().Get("Cache-Control"), c.cache)
		}
		if !strings.Contains(rec.Header().Get("Content-Type"), c.ctype) {
			t.Errorf("%s Content-Type = %q", c.path, rec.Header().Get("Content-Type"))
		}
		if rec.Header().Get("Content-Security-Policy") != CSP || rec.Header().Get("X-Frame-Options") != "DENY" {
			t.Errorf("%s is missing security headers", c.path)
		}
	}
}

func TestClientRoutesFallBackToIndex(t *testing.T) {
	h := Handler(http.NotFoundHandler(), testFiles())
	for _, p := range []string{"/attendance", "/login/acme", "/approvals/123", "/assets/missing.js", "/.keep", "/icons"} {
		rec := get(t, h, http.MethodGet, p)
		if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "<title>Ringi</title>") {
			t.Errorf("%s = %d %q, want index.html", p, rec.Code, rec.Body.String())
		}
	}
}

func TestRejectsWritesToStaticPaths(t *testing.T) {
	h := Handler(http.NotFoundHandler(), testFiles())
	if rec := get(t, h, http.MethodPost, "/attendance"); rec.Code != http.StatusMethodNotAllowed {
		t.Errorf("POST /attendance = %d, want 405", rec.Code)
	}
}

func TestCompressesText(t *testing.T) {
	h := Handler(http.NotFoundHandler(), testFiles())
	req := httptest.NewRequest(http.MethodGet, "/assets/app-abc123.js", nil)
	req.Header.Set("Accept-Encoding", "gzip")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Header().Get("Content-Encoding") != "gzip" {
		t.Errorf("Content-Encoding = %q, want gzip", rec.Header().Get("Content-Encoding"))
	}
}

func TestWithoutWebBuild(t *testing.T) {
	h := Handler(http.NotFoundHandler(), fstest.MapFS{".keep": {}})
	rec := get(t, h, http.MethodGet, "/")
	if rec.Code != http.StatusServiceUnavailable || !strings.Contains(rec.Body.String(), "make build") {
		t.Errorf("/ without a build = %d %q", rec.Code, rec.Body.String())
	}
}

func TestEmbeddedPlaceholderCompiles(t *testing.T) {
	// The source tree carries only a placeholder, so Files works even
	// before the web app is built.
	_ = Included(Files())
}
