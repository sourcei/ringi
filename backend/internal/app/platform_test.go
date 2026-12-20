package app_test

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/sourcei/ringi/backend/internal/auth"
)

// grantPlatformAdmin does what `api grant-platform-admin` does.
func (h *harness) grantPlatformAdmin(a account) {
	h.t.Helper()
	pool, err := pgxpool.New(context.Background(), h.env.OwnerURL)
	if err != nil {
		h.t.Fatal(err)
	}
	defer pool.Close()
	if err := auth.GrantPlatformAdmin(context.Background(), pool, a.slug, a.email, h.clock.Now()); err != nil {
		h.t.Fatal(err)
	}
}

func TestPlatformAdminInvitesOrganisations(t *testing.T) {
	h := newHarness(t)
	ops := h.register("plat")
	h.grantPlatformAdmin(ops)
	admin, _ := h.login(ops)

	sess := h.expect(h.do("GET", "/api/v1/auth/session", admin, nil), http.StatusOK)
	if !strings.Contains(string(sess.Raw), "platform_admin") {
		t.Fatalf("session roles: %s", sess.Raw)
	}

	created := h.expect(h.do("POST", "/api/v1/platform/organisation-invites", admin, map[string]any{"email": "New.Owner@Example.com"}), http.StatusCreated)
	link := created.Body["link"].(string)
	inv := created.Body["invite"].(map[string]any)
	if !strings.HasPrefix(link, "http") || !strings.Contains(link, "/register#invite=") || inv["status"] != "pending" || inv["email"] != "new.owner@example.com" {
		t.Fatalf("created: %s", created.Raw)
	}
	raw := link[strings.Index(link, "#invite=")+len("#invite="):]

	// The listing never shows the link again.
	list := h.expect(h.do("GET", "/api/v1/platform/organisation-invites", admin, nil), http.StatusOK)
	if strings.Contains(string(list.Raw), raw) || !strings.Contains(string(list.Raw), "new.owner@example.com") {
		t.Fatalf("list: %s", list.Raw)
	}

	// The link creates an organisation, after which it shows as used.
	h.expect(h.do("POST", "/api/v1/auth/register", "", map[string]any{
		"invite_token": raw,
		"tenant":       map[string]any{"name": "New Org", "slug": uniqueSlug("neworg")},
		"admin":        map[string]any{"email": "new.owner@example.com", "password": "a-long-password-123", "full_name": "Nia"},
	}), http.StatusCreated)
	list = h.expect(h.do("GET", "/api/v1/platform/organisation-invites?limit=1", admin, nil), http.StatusOK)
	if items := list.Body["items"].([]any); items[0].(map[string]any)["status"] != "used" || list.Body["next_cursor"] == nil {
		t.Fatalf("list after use: %s", list.Raw)
	}
	// Used invitations can't be revoked.
	h.expectProblem(h.do("POST", "/api/v1/platform/organisation-invites/"+inv["id"].(string)+"/revoke", admin, nil), http.StatusNotFound, "not_found")

	// A revoked invitation stops working.
	second := h.expect(h.do("POST", "/api/v1/platform/organisation-invites", admin, map[string]any{"email": "later@example.com"}), http.StatusCreated)
	secondLink := second.Body["link"].(string)
	secondRaw := secondLink[strings.Index(secondLink, "#invite=")+len("#invite="):]
	rev := h.expect(h.do("POST", "/api/v1/platform/organisation-invites/"+second.Body["invite"].(map[string]any)["id"].(string)+"/revoke", admin, nil), http.StatusOK)
	if rev.Body["status"] != "revoked" {
		t.Fatalf("revoke: %s", rev.Raw)
	}
	h.expectProblem(h.do("POST", "/api/v1/auth/organisation-invites/lookup", "", map[string]any{"token": secondRaw}), http.StatusNotFound, "invalid_invite")

	// Invitations past their date show as expired.
	h.expect(h.do("POST", "/api/v1/platform/organisation-invites", admin, map[string]any{"email": "slow@example.com"}), http.StatusCreated)
	h.clock.Advance(15 * 24 * time.Hour)
	admin, _ = h.login(ops)
	list = h.expect(h.do("GET", "/api/v1/platform/organisation-invites?limit=1", admin, nil), http.StatusOK)
	if list.Body["items"].([]any)[0].(map[string]any)["status"] != "expired" {
		t.Fatalf("list after expiry: %s", list.Raw)
	}

	acts := h.auditActions(ops.tenantID)
	if !contains(acts, "platform.organisation_invited") || !contains(acts, "platform.organisation_invite_revoked") {
		t.Fatalf("audit: %v", acts)
	}
}

// Organisation admins (and everyone else) can't manage invitations or make
// themselves platform admins.
func TestPlatformEndpointsNeedPlatformAdmin(t *testing.T) {
	h := newHarness(t)
	ops := h.register("plat2")
	h.grantPlatformAdmin(ops)
	opsToken, _ := h.login(ops)
	inv := h.expect(h.do("POST", "/api/v1/platform/organisation-invites", opsToken, map[string]any{"email": "x@example.com"}), http.StatusCreated)
	invID := inv.Body["invite"].(map[string]any)["id"].(string)

	b := h.register("tenantb")
	tok, _ := h.login(b)
	h.expectProblem(h.do("GET", "/api/v1/platform/organisation-invites", tok, nil), http.StatusForbidden, "forbidden")
	h.expectProblem(h.do("POST", "/api/v1/platform/organisation-invites", tok, map[string]any{"email": "y@example.com"}), http.StatusForbidden, "forbidden")
	h.expectProblem(h.do("POST", "/api/v1/platform/organisation-invites/"+invID+"/revoke", tok, nil), http.StatusForbidden, "forbidden")

	// Tenant B's admin can't grant themselves platform_admin through roles.
	f := h.setupOrg(tok)
	emp := h.createEmployee(tok, f, "B1", "Bea", "")
	h.expect(h.do("POST", "/api/v1/employees/"+emp["id"].(string)+"/account", tok, map[string]any{"password": "bea-password-123"}), http.StatusCreated)
	h.expectProblem(h.do("PUT", "/api/v1/employees/"+emp["id"].(string)+"/account/roles", tok, map[string]any{"roles": []string{"employee", "platform_admin"}}),
		http.StatusUnprocessableEntity, "validation_failed")
}

// Changing a platform admin's organisation roles keeps platform_admin.
func TestPlatformAdminSurvivesRoleChanges(t *testing.T) {
	h := newHarness(t)
	ops := h.register("plat3")
	admin, _ := h.login(ops)
	f := h.setupOrg(admin)
	emp := h.createEmployee(admin, f, "P1", "Pat", "")
	id := emp["id"].(string)
	h.expect(h.do("POST", "/api/v1/employees/"+id+"/account", admin, map[string]any{"password": "pat-password-123", "roles": []string{"employee", "hr_admin"}}), http.StatusCreated)
	h.grantPlatformAdmin(account{slug: ops.slug, email: "pat@example.com"})

	r := h.expect(h.do("PUT", "/api/v1/employees/"+id+"/account/roles", admin, map[string]any{"roles": []string{"employee"}}), http.StatusOK)
	roles := r.Body["account"].(map[string]any)["roles"].([]any)
	if !strings.Contains(strings.Trim(strings.ReplaceAll(strings.Join(toStrings(roles), ","), " ", ""), ","), "platform_admin") {
		t.Fatalf("roles after change: %s", r.Raw)
	}
	pat, _ := h.login(account{slug: ops.slug, email: "pat@example.com", password: "pat-password-123"})
	h.expect(h.do("GET", "/api/v1/platform/organisation-invites", pat, nil), http.StatusOK)
}

func toStrings(xs []any) []string {
	out := make([]string, len(xs))
	for i, x := range xs {
		out[i], _ = x.(string)
	}
	return out
}

// HR can still give a login with a password they choose, for people without
// email.
func TestEmployeeAccountWithPassword(t *testing.T) {
	h := newHarness(t)
	a := h.register("pwacct")
	admin, _ := h.login(a)
	f := h.setupOrg(admin)
	emp := h.createEmployee(admin, f, "W1", "Wes", "")
	id := emp["id"].(string)

	h.expectProblem(h.do("POST", "/api/v1/employees/"+id+"/account", admin, map[string]any{"password": "short"}), http.StatusUnprocessableEntity, "validation_failed")
	r := h.expect(h.do("POST", "/api/v1/employees/"+id+"/account", admin, map[string]any{"password": "wes-password-123"}), http.StatusCreated)
	if r.Body["account"].(map[string]any)["status"] != "active" {
		t.Fatalf("account: %s", r.Raw)
	}
	wes, _ := h.login(account{slug: a.slug, email: "wes@example.com", password: "wes-password-123"})
	// A second login can't be created, and an employee can't create logins.
	h.expectProblem(h.do("POST", "/api/v1/employees/"+id+"/account", admin, map[string]any{"password": "wes-password-456"}), http.StatusConflict, "account_exists")
	other := h.createEmployee(admin, f, "W2", "Wyn", "")
	h.expectProblem(h.do("POST", "/api/v1/employees/"+other["id"].(string)+"/account", wes, map[string]any{"password": "wyn-password-123"}), http.StatusForbidden, "forbidden")

	// Tenant B can't create a login for tenant A's employee.
	b := h.register("pwacctb")
	tokB, _ := h.login(b)
	h.expectProblem(h.do("POST", "/api/v1/employees/"+other["id"].(string)+"/account", tokB, map[string]any{"password": "wyn-password-123"}), http.StatusNotFound, "not_found")
	if acts := h.auditActions(a.tenantID); !contains(acts, "user.created") {
		t.Fatalf("audit: %v", acts)
	}
}
