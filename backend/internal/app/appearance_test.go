package app_test

import (
	"net/http"
	"testing"
)

const appearancePath = "/api/v1/organisation/appearance"

func sessionPalette(h *harness, token string) any {
	h.t.Helper()
	s := h.expect(h.do("GET", "/api/v1/auth/session", token, nil), http.StatusOK)
	return s.Body["tenant"].(map[string]any)["palette"]
}

func TestOrganisationAppearance(t *testing.T) {
	h := newHarness(t)
	a := h.register("look")
	admin, _ := h.login(a)

	// New organisations start on Slate.
	r := h.expect(h.do("GET", appearancePath, admin, nil), http.StatusOK)
	if r.Body["palette"] != "slate" {
		t.Fatalf("default palette %v, want slate", r.Body["palette"])
	}
	if p := sessionPalette(h, admin); p != "slate" {
		t.Fatalf("session palette %v, want slate", p)
	}

	r = h.expect(h.do("PUT", appearancePath, admin, map[string]any{"palette": "paper"}), http.StatusOK)
	if r.Body["palette"] != "paper" {
		t.Fatalf("updated palette %v, want paper", r.Body["palette"])
	}
	if p := sessionPalette(h, admin); p != "paper" {
		t.Fatalf("session palette %v, want paper", p)
	}
	if !contains(h.auditActions(a.tenantID), "organisation.appearance.updated") {
		t.Fatal("no audit event for the palette change")
	}

	// Unknown palettes and extra fields are rejected by the request validator.
	h.expectProblem(h.do("PUT", appearancePath, admin, map[string]any{"palette": "neon"}), http.StatusUnprocessableEntity, "validation_failed")
	h.expectProblem(h.do("PUT", appearancePath, admin, map[string]any{"palette": "slate", "accent": "#fff"}), http.StatusUnprocessableEntity, "validation_failed")

	// Employees can read the organisation default but not change it.
	f := h.setupOrg(admin)
	emp := h.createEmployee(admin, f, "L1", "lena", "")
	h.expect(h.do("POST", "/api/v1/employees/"+emp["id"].(string)+"/account", admin, map[string]any{"password": "appearance-password-1"}), http.StatusCreated)
	lena, _ := h.login(account{slug: a.slug, email: "lena@example.com", password: "appearance-password-1"})
	r = h.expect(h.do("GET", appearancePath, lena, nil), http.StatusOK)
	if r.Body["palette"] != "paper" {
		t.Fatalf("employee sees %v, want paper", r.Body["palette"])
	}
	h.expectProblem(h.do("PUT", appearancePath, lena, map[string]any{"palette": "slate"}), http.StatusForbidden, "forbidden")
	if p := sessionPalette(h, admin); p != "paper" {
		t.Fatalf("palette changed by a forbidden request: %v", p)
	}
}

func TestOrganisationAppearanceCrossTenant(t *testing.T) {
	h := newHarness(t)
	a := h.register("looka")
	b := h.register("lookb")
	tokA, _ := h.login(a)
	tokB, _ := h.login(b)

	h.expect(h.do("PUT", appearancePath, tokA, map[string]any{"palette": "paper"}), http.StatusOK)
	if r := h.expect(h.do("GET", appearancePath, tokB, nil), http.StatusOK); r.Body["palette"] != "slate" {
		t.Fatalf("tenant B sees %v after A changed its palette", r.Body["palette"])
	}

	h.expect(h.do("PUT", appearancePath, tokB, map[string]any{"palette": "paper"}), http.StatusOK)
	h.expect(h.do("PUT", appearancePath, tokB, map[string]any{"palette": "slate"}), http.StatusOK)
	if r := h.expect(h.do("GET", appearancePath, tokA, nil), http.StatusOK); r.Body["palette"] != "paper" {
		t.Fatalf("tenant A sees %v after B changed its palette", r.Body["palette"])
	}

	n := 0
	for _, act := range h.auditActions(a.tenantID) {
		if act == "organisation.appearance.updated" {
			n++
		}
	}
	if n != 1 {
		t.Fatalf("tenant A has %d appearance audit events, want 1", n)
	}
}
