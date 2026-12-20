package app_test

import (
	"net/http"
	"testing"

	"github.com/sourcei/ringi/backend/internal/app"
)

func TestSignInOrganisation(t *testing.T) {
	h := newHarness(t)
	a := h.register("signin")

	// No default and no subdomain: the page has to ask.
	h.expectProblem(h.do("GET", "/api/v1/auth/organisation", "", nil), http.StatusNotFound, "not_found")
	r := h.expect(h.do("GET", "/api/v1/auth/organisation?slug="+a.slug, "", nil), http.StatusOK)
	if r.Body["name"] != "Org signin" || r.Body["slug"] != a.slug || r.Body["implied"] != false {
		t.Fatalf("by slug: %s", r.Raw)
	}
	h.expectProblem(h.do("GET", "/api/v1/auth/organisation?slug=no-such-org", "", nil), http.StatusNotFound, "not_found")

	// With a default organisation the page needn't ask, and sign-in works
	// without naming it.
	d := newHarnessWith(t, func(deps *app.Deps) { deps.Config.DefaultTenant = a.slug })
	r = d.expect(d.do("GET", "/api/v1/auth/organisation", "", nil), http.StatusOK)
	if r.Body["slug"] != a.slug || r.Body["implied"] != true {
		t.Fatalf("default: %s", r.Raw)
	}
	d.expect(d.do("POST", "/api/v1/auth/login", "", map[string]any{"email": a.email, "password": a.password}), http.StatusOK)
}
