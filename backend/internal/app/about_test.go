package app_test

import (
	"net/http"
	"testing"
)

// TestAbout: anyone can read the version and source address, signed in or
// not, so every page (including sign-in) can offer the source code.
//
// The endpoint holds no tenant data, so there is nothing for another tenant
// to read or change; the cross-tenant check is that every organisation, and
// anonymous visitors, get the same server-wide answer.
func TestAbout(t *testing.T) {
	h := newHarness(t)
	anon := h.expect(h.do("GET", "/api/v1/about", "", nil), http.StatusOK)
	if anon.Body["source_url"] != "https://git.example.com/acme/ringi" || anon.Body["version"] == "" {
		t.Fatalf("about: %s", anon.Raw)
	}
	a, b := h.register("abouta"), h.register("aboutb")
	for _, acc := range []account{a, b} {
		tok, _ := h.login(acc)
		r := h.expect(h.do("GET", "/api/v1/about", tok, nil), http.StatusOK)
		if string(r.Raw) != string(anon.Raw) {
			t.Fatalf("%s sees %s, anonymous sees %s", acc.slug, r.Raw, anon.Raw)
		}
	}
}
