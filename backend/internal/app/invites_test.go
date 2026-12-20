package app_test

import (
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestOrganisationInviteRequired(t *testing.T) {
	h := newHarness(t)
	body := func(invite, email string) map[string]any {
		return map[string]any{
			"invite_token": invite,
			"tenant":       map[string]any{"name": "Inv", "slug": uniqueSlug("inv")},
			"admin":        map[string]any{"email": email, "password": "a-long-password-123", "full_name": "Ivy"},
		}
	}
	// No or unknown invitation: refused.
	h.expectProblem(h.do("POST", "/api/v1/auth/register", "", body("not-a-real-invite", "ivy@inv.example.com")), http.StatusNotFound, "invalid_invite")

	inv := h.orgInvite("Ivy@Inv.example.com")
	look := h.expect(h.do("POST", "/api/v1/auth/organisation-invites/lookup", "", map[string]any{"token": inv}), http.StatusOK)
	if look.Body["email"] != "ivy@inv.example.com" {
		t.Fatalf("lookup: %s", look.Raw)
	}
	// The invitation is for one address.
	h.expectProblem(h.do("POST", "/api/v1/auth/register", "", body(inv, "someone@else.example.com")), http.StatusUnprocessableEntity, "validation_failed")
	h.expect(h.do("POST", "/api/v1/auth/register", "", body(inv, "ivy@inv.example.com")), http.StatusCreated)
	// It works once.
	h.expectProblem(h.do("POST", "/api/v1/auth/register", "", body(inv, "ivy@inv.example.com")), http.StatusNotFound, "invalid_invite")
	h.expectProblem(h.do("POST", "/api/v1/auth/organisation-invites/lookup", "", map[string]any{"token": inv}), http.StatusNotFound, "invalid_invite")

	// And expires.
	old := h.orgInvite("late@inv.example.com")
	h.clock.Advance(15 * 24 * time.Hour)
	h.expectProblem(h.do("POST", "/api/v1/auth/register", "", body(old, "late@inv.example.com")), http.StatusNotFound, "invalid_invite")
}

func TestEmployeeInvite(t *testing.T) {
	h := newHarness(t)
	a := h.register("einv")
	admin, _ := h.login(a)
	f := h.setupOrg(admin)
	emp := h.createEmployee(admin, f, "I1", "Iris", "")
	id := emp["id"].(string)

	r := h.expect(h.do("POST", "/api/v1/employees/"+id+"/invite", admin, map[string]any{}), http.StatusOK)
	if r.Body["account"].(map[string]any)["status"] != "invited" {
		t.Fatalf("account after invite: %s", r.Raw)
	}
	// No password yet, so no sign-in.
	h.expectProblem(h.do("POST", "/api/v1/auth/login", "", map[string]any{"tenant": a.slug, "email": "iris@example.com", "password": "anything-long-enough"}),
		http.StatusUnauthorized, "invalid_credentials")
	first := h.linkToken("iris@example.com")
	if h.links.kinds["iris@example.com"] != "auth.invite" {
		t.Fatalf("email kind %q", h.links.kinds["iris@example.com"])
	}
	// Sending again replaces the first link.
	h.expect(h.do("POST", "/api/v1/employees/"+id+"/invite", admin, map[string]any{}), http.StatusOK)
	second := h.linkToken("iris@example.com")
	h.expectProblem(h.do("POST", "/api/v1/auth/links/lookup", "", map[string]any{"token": first}), http.StatusNotFound, "invalid_link")

	info := h.expect(h.do("POST", "/api/v1/auth/links/lookup", "", map[string]any{"token": second}), http.StatusOK)
	if info.Body["purpose"] != "invite" || info.Body["email"] != "iris@example.com" || info.Body["organisation_slug"] != a.slug {
		t.Fatalf("lookup: %s", info.Raw)
	}
	h.expectProblem(h.do("POST", "/api/v1/auth/links/set-password", "", map[string]any{"token": second, "password": "short"}), http.StatusUnprocessableEntity, "validation_failed")
	h.expect(h.do("POST", "/api/v1/auth/links/set-password", "", map[string]any{"token": second, "password": "iris-own-password"}), http.StatusNoContent)
	h.expect(h.do("POST", "/api/v1/auth/login", "", map[string]any{"tenant": a.slug, "email": "iris@example.com", "password": "iris-own-password"}), http.StatusOK)
	// The link is used up, and inviting an active person is refused.
	h.expectProblem(h.do("POST", "/api/v1/auth/links/set-password", "", map[string]any{"token": second, "password": "another-password-1"}), http.StatusNotFound, "invalid_link")
	h.expectProblem(h.do("POST", "/api/v1/employees/"+id+"/invite", admin, map[string]any{}), http.StatusConflict, "already_active")

	// A link's tenant is part of the token; pointing it at another tenant fails.
	b := h.register("einvb")
	_, secret, _ := strings.Cut(second, ".")
	h.expectProblem(h.do("POST", "/api/v1/auth/links/lookup", "", map[string]any{"token": b.tenantID + "." + secret}), http.StatusNotFound, "invalid_link")

	// Employees can't invite anyone.
	other := h.createEmployee(admin, f, "I2", "Ines", "")
	h.giveLogin(admin, other["id"].(string))
	ines := h.loginAs(a.slug, "ines@example.com")
	third := h.createEmployee(admin, f, "I3", "Ida", "")
	h.expect(h.do("POST", "/api/v1/employees/"+third["id"].(string)+"/invite", ines, map[string]any{}), http.StatusForbidden)
}

func TestPasswordReset(t *testing.T) {
	h := newHarness(t)
	a := h.register("reset")
	_, oldRefresh := h.login(a)

	// Unknown accounts get the same answer and no email.
	h.expect(h.do("POST", "/api/v1/auth/password-reset", "", map[string]any{"tenant": a.slug, "email": "nobody@reset.example.com"}), http.StatusAccepted)
	h.expect(h.do("POST", "/api/v1/auth/password-reset", "", map[string]any{"tenant": "no-such-org", "email": a.email}), http.StatusAccepted)
	h.sendLinks()
	if _, ok := h.links.urls["nobody@reset.example.com"]; ok {
		t.Fatal("reset email sent for an unknown account")
	}

	h.expect(h.do("POST", "/api/v1/auth/password-reset", "", map[string]any{"tenant": a.slug, "email": strings.ToUpper(a.email)}), http.StatusAccepted)
	tok := h.linkToken(a.email)
	if h.links.kinds[a.email] != "auth.password_reset" {
		t.Fatalf("email kind %q", h.links.kinds[a.email])
	}
	h.expect(h.do("POST", "/api/v1/auth/links/set-password", "", map[string]any{"token": tok, "password": "brand-new-password-9"}), http.StatusNoContent)

	// The old password and every existing session stop working.
	h.expectProblem(h.do("POST", "/api/v1/auth/login", "", map[string]any{"tenant": a.slug, "email": a.email, "password": a.password}), http.StatusUnauthorized, "invalid_credentials")
	h.expectProblem(h.do("POST", "/api/v1/auth/refresh", "", map[string]any{"refresh_token": oldRefresh}), http.StatusUnauthorized, "invalid_refresh_token")
	h.expect(h.do("POST", "/api/v1/auth/login", "", map[string]any{"tenant": a.slug, "email": a.email, "password": "brand-new-password-9"}), http.StatusOK)
	if !contains(h.auditActions(a.tenantID), "user.password_reset") {
		t.Fatal("no user.password_reset audit event")
	}

	// Reset links last an hour.
	h.expect(h.do("POST", "/api/v1/auth/password-reset", "", map[string]any{"tenant": a.slug, "email": a.email}), http.StatusAccepted)
	late := h.linkToken(a.email)
	h.clock.Advance(61 * time.Minute)
	h.expectProblem(h.do("POST", "/api/v1/auth/links/set-password", "", map[string]any{"token": late, "password": "too-late-password-1"}), http.StatusNotFound, "invalid_link")

	// Someone invited but not yet signed up gets no reset email.
	admin, _ := h.login(account{slug: a.slug, email: a.email, password: "brand-new-password-9"})
	f := h.setupOrg(admin)
	emp := h.createEmployee(admin, f, "R1", "Rui", "")
	h.expect(h.do("POST", "/api/v1/employees/"+emp["id"].(string)+"/invite", admin, map[string]any{}), http.StatusOK)
	h.sendLinks()
	delete(h.links.urls, "rui@example.com")
	h.expect(h.do("POST", "/api/v1/auth/password-reset", "", map[string]any{"tenant": a.slug, "email": "rui@example.com"}), http.StatusAccepted)
	h.sendLinks()
	if _, ok := h.links.urls["rui@example.com"]; ok {
		t.Fatal("reset email sent to an invited person with no password")
	}
}
