package app_test

import (
	"fmt"
	"net/http"
	"net/netip"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/sourcei/ringi/backend/internal/app"
)

func cookieFrom(r resp, name string) *http.Cookie {
	for _, c := range (&http.Response{Header: r.Header}).Cookies() {
		if c.Name == name {
			return c
		}
	}
	return nil
}

func TestRefreshCookie(t *testing.T) {
	h := newHarness(t)
	a := h.register("cookie")
	login := h.expect(h.do("POST", "/api/v1/auth/login", "", map[string]any{"tenant": a.slug, "email": a.email, "password": a.password}), http.StatusOK)
	c := cookieFrom(login, "ringi_refresh")
	if c == nil || !c.HttpOnly || c.SameSite != http.SameSiteStrictMode || c.Path != "/api/v1/auth" || c.Value != login.Body["refresh_token"] || c.MaxAge <= 0 {
		t.Fatalf("login cookie: %+v", c)
	}
	// A browser refreshes with the cookie alone, and gets a rotated one.
	ref := h.expect(h.do("POST", "/api/v1/auth/refresh", "", nil, "Cookie", "ringi_refresh="+c.Value), http.StatusOK)
	c2 := cookieFrom(ref, "ringi_refresh")
	if c2 == nil || c2.Value == c.Value {
		t.Fatalf("refresh cookie not rotated: %+v", c2)
	}
	// The old cookie is single use (and reusing it revokes the family).
	h.expectProblem(h.do("POST", "/api/v1/auth/refresh", "", nil, "Cookie", "ringi_refresh="+c.Value), http.StatusUnauthorized, "invalid_refresh_token")
	// No token at all is rejected.
	h.expect(h.do("POST", "/api/v1/auth/refresh", "", nil), http.StatusUnauthorized)

	// Logout with the cookie clears it.
	login = h.expect(h.do("POST", "/api/v1/auth/login", "", map[string]any{"tenant": a.slug, "email": a.email, "password": a.password}), http.StatusOK)
	c = cookieFrom(login, "ringi_refresh")
	out := h.expect(h.do("POST", "/api/v1/auth/logout", "", nil, "Cookie", "ringi_refresh="+c.Value), http.StatusNoContent)
	if cl := cookieFrom(out, "ringi_refresh"); cl == nil || cl.MaxAge >= 0 {
		t.Fatalf("logout cookie: %+v", cl)
	}
	h.expect(h.do("POST", "/api/v1/auth/refresh", "", nil, "Cookie", "ringi_refresh="+c.Value), http.StatusUnauthorized)
	// Logging out without a token still succeeds and clears the cookie.
	h.expect(h.do("POST", "/api/v1/auth/logout", "", nil), http.StatusNoContent)
}

func TestSecurityHeaders(t *testing.T) {
	h := newHarness(t)
	a := h.register("headers")
	tok, _ := h.login(a)
	for _, r := range []resp{h.do("GET", "/api/v1/auth/session", tok, nil), h.do("GET", "/api/v1/nope", tok, nil)} {
		for k, want := range map[string]string{"X-Content-Type-Options": "nosniff", "X-Frame-Options": "DENY", "Cache-Control": "no-store", "Referrer-Policy": "no-referrer"} {
			if got := r.Header.Get(k); got != want {
				t.Errorf("%s = %q, want %q", k, got, want)
			}
		}
	}
}

func limitedHarness(t *testing.T) *harness {
	t.Helper()
	return newHarnessWith(t, func(d *app.Deps) {
		d.Config.RateLimit = true
		d.Config.LoginsPerMinute = 20
		d.Config.SignupsPerHour = 1000
		d.Config.TrustedProxies = []netip.Prefix{netip.MustParsePrefix("127.0.0.1/32"), netip.MustParsePrefix("::1/128")}
	})
}

func TestRateLimits(t *testing.T) {
	h := limitedHarness(t)
	a := h.register("ratelimit")
	// Each test uses its own client address so runs don't share counters.
	ip := fmt.Sprintf("198.51.100.%d", seq%250+1)
	other := fmt.Sprintf("203.0.113.%d", seq%250+1)
	// Different (unknown) accounts each time, so only the address limit applies.
	body := func(i int) map[string]any {
		return map[string]any{"tenant": a.slug, "email": fmt.Sprintf("nobody%d@example.com", i), "password": "wrong-password-1"}
	}
	var last resp
	for i := 0; i < 21; i++ {
		last = h.do("POST", "/api/v1/auth/login", "", body(i), "X-Forwarded-For", ip)
	}
	h.expectProblem(last, http.StatusTooManyRequests, "rate_limited")
	if last.Header.Get("Retry-After") == "" {
		t.Fatal("no Retry-After")
	}
	// Another address is unaffected; a spoofed X-Forwarded-For entry left of
	// the proxy-added one doesn't help the limited client.
	h.expectProblem(h.do("POST", "/api/v1/auth/login", "", body(100), "X-Forwarded-For", other), http.StatusUnauthorized, "invalid_credentials")
	h.expectProblem(h.do("POST", "/api/v1/auth/login", "", body(101), "X-Forwarded-For", other+", "+ip), http.StatusTooManyRequests, "rate_limited")
}

func TestAccountLockout(t *testing.T) {
	h := limitedHarness(t)
	a := h.register("lockout")
	attacker := fmt.Sprintf("192.0.2.%d", seq%200+1)
	for i := 0; i < 10; i++ {
		h.expectProblem(h.do("POST", "/api/v1/auth/login", "", map[string]any{"tenant": a.slug, "email": strings.ToUpper(a.email), "password": "guess-" + fmt.Sprint(i)},
			"X-Forwarded-For", attacker), http.StatusUnauthorized, "invalid_credentials")
	}
	// The guessing address is paused, even with the right password...
	h.expectProblem(h.do("POST", "/api/v1/auth/login", "", map[string]any{"tenant": a.slug, "email": a.email, "password": a.password},
		"X-Forwarded-For", attacker), http.StatusTooManyRequests, "too_many_attempts")
	// ...but the real person, elsewhere, can still sign in.
	h.expect(h.do("POST", "/api/v1/auth/login", "", map[string]any{"tenant": a.slug, "email": a.email, "password": a.password},
		"X-Forwarded-For", "198.18.0.7"), http.StatusOK)
}

func TestCookieOnlyLogin(t *testing.T) {
	h := newHarness(t)
	a := h.register("cookieonly")
	r := h.expect(h.do("POST", "/api/v1/auth/login", "", map[string]any{"tenant": a.slug, "email": a.email, "password": a.password, "cookie_only": true}), http.StatusOK)
	if _, ok := r.Body["refresh_token"]; ok {
		t.Fatal("cookie_only login returned the refresh token in the body")
	}
	c := cookieFrom(r, "ringi_refresh")
	if c == nil {
		t.Fatal("no refresh cookie")
	}
	ref := h.expect(h.do("POST", "/api/v1/auth/refresh", "", nil, "Cookie", "ringi_refresh="+c.Value), http.StatusOK)
	if _, ok := ref.Body["refresh_token"]; ok {
		t.Fatal("cookie refresh returned the refresh token in the body")
	}
}

// Marking someone exited ends their sessions and blocks sign-in; HR can't
// change their own bank details or leave balance directly.
func TestOffboardingAndHRSelfService(t *testing.T) {
	h := newHarness(t)
	a := h.register("offboard")
	admin, _ := h.login(a)
	f := h.setupOrg(admin)
	hana := h.createEmployee(admin, f, "H1", "Hanaoff", "")
	h.giveLogin(admin, hana["id"].(string), "hr_admin")
	eve := h.createEmployee(admin, f, "E1", "Eveoff", "")
	h.giveLogin(admin, eve["id"].(string))
	hr := h.loginAs(a.slug, "hanaoff@example.com")

	bank := map[string]any{"account_holder_name": "X", "bank_name": "B", "account_number": "11112222", "routing_type": "ifsc", "routing_code": "HDFC0001234"}
	h.expectProblem(h.do("PUT", "/api/v1/employees/"+hana["id"].(string)+"/bank-account", hr, bank), http.StatusForbidden, "own_record")
	h.expect(h.do("PUT", "/api/v1/employees/"+eve["id"].(string)+"/bank-account", hr, bank), http.StatusOK)
	h.expectProblem(h.do("POST", "/api/v1/employees/"+hana["id"].(string)+"/leave-adjustments", hr,
		map[string]any{"leave_type_id": uuid.NewString(), "days": 5, "note": "x"}), http.StatusForbidden, "own_record")

	_, refresh := h.login(account{slug: a.slug, email: "eveoff@example.com", password: "employee-password-1"})
	body := map[string]any{"employee_code": "E1", "first_name": "Eveoff", "last_name": "Test", "date_of_joining": "2025-01-06",
		"company_id": f.company, "branch_id": f.branch, "department_id": f.dept, "designation_id": f.desig,
		"work_email": "eveoff@example.com", "date_of_birth": "1990-05-01", "status": "exited", "date_of_leaving": "2026-03-31"}
	h.expect(h.do("PUT", "/api/v1/employees/"+eve["id"].(string), hr, body), http.StatusOK)
	h.expectProblem(h.do("POST", "/api/v1/auth/refresh", "", map[string]any{"refresh_token": refresh}), http.StatusUnauthorized, "invalid_refresh_token")
	h.expectProblem(h.do("POST", "/api/v1/auth/login", "", map[string]any{"tenant": a.slug, "email": "eveoff@example.com", "password": "employee-password-1"}),
		http.StatusUnauthorized, "invalid_credentials")
	if !contains(h.auditActions(a.tenantID), "user.disabled") {
		t.Fatal("no user.disabled audit event")
	}

	// Bringing them back restores sign-in.
	body["status"] = "active"
	delete(body, "date_of_leaving")
	h.expect(h.do("PUT", "/api/v1/employees/"+eve["id"].(string), hr, body), http.StatusOK)
	h.loginAs(a.slug, "eveoff@example.com")
}

func TestBodySizeLimit(t *testing.T) {
	h := newHarness(t)
	big := strings.Repeat("x", 2<<20)
	r := h.do("POST", "/api/v1/auth/login", "", map[string]any{"tenant": "x", "email": "a@b.co", "password": big})
	if r.Status != http.StatusRequestEntityTooLarge {
		t.Fatalf("2 MiB login body: got %d %s", r.Status, r.Raw)
	}
}
