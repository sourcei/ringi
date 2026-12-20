// Package web serves the built web app (the PWA) from files embedded in the
// binary, for the single ringi binary. The Docker setup serves the same files
// with Caddy instead (frontend/deploy/Caddyfile); the headers and cache rules
// here match it.
//
// `make build` copies frontend/apps/web/dist into ./dist before compiling.
// Without that step the binary still runs, and the web paths answer with a
// short page that says the web app wasn't included.
package web

import (
	"embed"
	"errors"
	"io/fs"
	"net/http"
	"path"
	"strings"

	"github.com/go-chi/chi/v5/middleware"
)

//go:embed all:dist
var embedded embed.FS

// CSP allows scripts, fonts and data only from this origin. Inline styles are
// allowed because components set CSS variables through style attributes.
const CSP = "default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data: blob:; font-src 'self'; connect-src 'self'; worker-src 'self'; manifest-src 'self'; frame-ancestors 'none'; base-uri 'self'; form-action 'self'; object-src 'none'"

// Files returns the embedded build, rooted at its top directory.
func Files() fs.FS {
	sub, err := fs.Sub(embedded, "dist")
	if err != nil {
		panic(err) // the directory is part of the source tree
	}
	return sub
}

// Included reports whether the binary carries a web build.
func Included(files fs.FS) bool {
	_, err := fs.Stat(files, "index.html")
	return err == nil
}

// Handler routes API and health paths to api and serves the web app for
// everything else: real files as they are, any other path as index.html so
// client-side routes work.
func Handler(api http.Handler, files fs.FS) http.Handler {
	static := middleware.Compress(5, "text/html", "text/css", "application/javascript", "text/javascript",
		"application/json", "application/manifest+json", "image/svg+xml")(securityHeaders(staticFiles(files)))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := r.URL.Path
		if p == "/api" || strings.HasPrefix(p, "/api/") || p == "/healthz" || p == "/readyz" {
			api.ServeHTTP(w, r)
			return
		}
		static.ServeHTTP(w, r)
	})
}

func staticFiles(files fs.FS) http.Handler {
	included := Included(files)
	server := http.FileServerFS(files)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.Header().Set("Allow", "GET, HEAD")
			http.Error(w, http.StatusText(http.StatusMethodNotAllowed), http.StatusMethodNotAllowed)
			return
		}
		if !included {
			w.Header().Set("Content-Type", "text/plain; charset=utf-8")
			w.Header().Set("Cache-Control", "no-store")
			w.WriteHeader(http.StatusServiceUnavailable)
			_, _ = w.Write([]byte("This ringi binary was built without the web app. Build it with `make build`, or use the API at /api/v1.\n"))
			return
		}
		name := strings.TrimPrefix(path.Clean("/"+r.URL.Path), "/")
		if name == "" || hidden(name) || !isFile(files, name) {
			serveIndex(w, r, files)
			return
		}
		h := w.Header()
		switch {
		case strings.HasPrefix(name, "assets/"):
			// Vite puts a content hash in every asset name.
			h.Set("Cache-Control", "public, max-age=31536000, immutable")
		case name == "sw.js" || name == "index.html":
			// The service worker and the page revalidate so a deploy is picked up.
			h.Set("Cache-Control", "no-cache")
		case name == "manifest.webmanifest":
			h.Set("Content-Type", "application/manifest+json")
		}
		if name == "index.html" {
			serveIndex(w, r, files)
			return
		}
		server.ServeHTTP(w, r)
	})
}

// serveIndex writes index.html directly (FileServer would redirect
// /index.html to /).
func serveIndex(w http.ResponseWriter, r *http.Request, files fs.FS) {
	b, err := fs.ReadFile(files, "index.html")
	if err != nil {
		http.Error(w, http.StatusText(http.StatusInternalServerError), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	if r.Method == http.MethodHead {
		return
	}
	_, _ = w.Write(b)
}

// hidden is true for dotfiles, such as the placeholder that keeps dist in git.
func hidden(name string) bool {
	for _, part := range strings.Split(name, "/") {
		if strings.HasPrefix(part, ".") {
			return true
		}
	}
	return false
}

func isFile(files fs.FS, name string) bool {
	st, err := fs.Stat(files, name)
	if errors.Is(err, fs.ErrNotExist) || err != nil {
		return false
	}
	return !st.IsDir()
}

func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "strict-origin-when-cross-origin")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Content-Security-Policy", CSP)
		h.Set("Permissions-Policy", "geolocation=(self), camera=(), microphone=(), payment=()")
		h.Set("Cross-Origin-Opener-Policy", "same-origin")
		// Browsers ignore HSTS over plain HTTP, so this only takes effect behind TLS.
		h.Set("Strict-Transport-Security", "max-age=31536000; includeSubDomains")
		next.ServeHTTP(w, r)
	})
}
