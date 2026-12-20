package app_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/rivertype"

	"github.com/sourcei/ringi/backend/internal/app"
	"github.com/sourcei/ringi/backend/internal/auth"
	"github.com/sourcei/ringi/backend/internal/platform/clock"
	"github.com/sourcei/ringi/backend/internal/platform/db"
	"github.com/sourcei/ringi/backend/internal/platform/testenv"
	"github.com/sourcei/ringi/backend/internal/tenant"
)

type harness struct {
	t     *testing.T
	srv   *httptest.Server
	env   *testenv.Env
	clock *clock.Fixed
	svcs  app.Services
	links *fakeLinkMailer
}

// fakeLinkMailer records the last invite or reset link sent to each address.
type fakeLinkMailer struct {
	mu    sync.Mutex
	urls  map[string]string
	kinds map[string]string
}

func (m *fakeLinkMailer) SendLink(_ context.Context, to, _, kind string, _ map[string]string, url string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.urls[to], m.kinds[to] = url, kind
	return nil
}

func newHarness(t *testing.T) *harness {
	t.Helper()
	return newHarnessWith(t, nil)
}

// newHarnessWith lets a test change the dependencies (such as configuration)
// before services are built.
func newHarnessWith(t *testing.T, mod func(*app.Deps)) *harness {
	t.Helper()
	env := testenv.Get(t)
	clk := clock.NewFixed(time.Date(2026, 3, 2, 9, 0, 0, 0, time.UTC))
	deps := env.Deps(clk)
	if mod != nil {
		mod(&deps)
	}
	svcs, err := app.NewServices(deps)
	if err != nil {
		t.Fatal(err)
	}
	h, err := app.NewHandler(deps, svcs)
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	return &harness{t: t, srv: srv, env: env, clock: clk, svcs: svcs, links: &fakeLinkMailer{urls: map[string]string{}, kinds: map[string]string{}}}
}

type resp struct {
	Status int
	Header http.Header
	Body   map[string]any
	Raw    []byte
}

func (h *harness) do(method, path, token string, body any, headers ...string) resp {
	h.t.Helper()
	var r io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		r = bytes.NewReader(b)
	}
	req, _ := http.NewRequest(method, h.srv.URL+path, r)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	for i := 0; i+1 < len(headers); i += 2 {
		req.Header.Set(headers[i], headers[i+1])
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		h.t.Fatal(err)
	}
	defer func() { _ = res.Body.Close() }()
	raw, _ := io.ReadAll(res.Body)
	out := resp{Status: res.StatusCode, Header: res.Header, Raw: raw}
	_ = json.Unmarshal(raw, &out.Body)
	return out
}

func (h *harness) expect(r resp, status int) resp {
	h.t.Helper()
	if r.Status != status {
		h.t.Fatalf("status %d, want %d; body: %s", r.Status, status, r.Raw)
	}
	return r
}

var seq int

func uniqueSlug(prefix string) string {
	seq++
	return fmt.Sprintf("%s-%d-%s", prefix, seq, uuid.NewString()[:6])
}

type account struct {
	slug, email, password string
	tenantID, userID      string
}

// orgInvite creates a one-time organisation invitation for email, as the
// `api invite-organisation` command does.
func (h *harness) orgInvite(email string) string {
	h.t.Helper()
	pool, err := pgxpool.New(context.Background(), h.env.OwnerURL)
	if err != nil {
		h.t.Fatal(err)
	}
	defer pool.Close()
	raw, err := auth.CreateOrganisationInvite(context.Background(), pool, email, h.clock.Now())
	if err != nil {
		h.t.Fatal(err)
	}
	return raw
}

// sendLinks runs the queued invite and reset email jobs once each, then
// removes them, so the fake mailer holds the links.
func (h *harness) sendLinks() {
	h.t.Helper()
	ctx := context.Background()
	rows, err := h.env.DB.Pool.Query(ctx, `SELECT id, args->>'tenant_id', args->>'token_id' FROM river_job WHERE kind = 'auth.send_link' ORDER BY id`)
	if err != nil {
		h.t.Fatal(err)
	}
	type row struct {
		id              int64
		tenant, tokenID string
	}
	var jobsToRun []row
	for rows.Next() {
		var r row
		if err := rows.Scan(&r.id, &r.tenant, &r.tokenID); err != nil {
			h.t.Fatal(err)
		}
		jobsToRun = append(jobsToRun, r)
	}
	rows.Close()
	w := &auth.SendLinkWorker{DB: h.env.DB, Mailer: h.links, PublicURL: "https://hr.example.com", Tenants: tenant.NewService(h.env.DB, h.clock), Clock: h.clock}
	for _, r := range jobsToRun {
		tid := uuid.MustParse(r.tenant)
		job := &river.Job[auth.SendLinkArgs]{JobRow: &rivertype.JobRow{}, Args: auth.SendLinkArgs{TokenID: uuid.MustParse(r.tokenID)}}
		job.Args.TenantID = tid
		if err := w.Work(db.WithTenantID(ctx, tid), job); err != nil {
			h.t.Fatal(err)
		}
		if _, err := h.env.DB.Pool.Exec(ctx, `DELETE FROM river_job WHERE id = $1`, r.id); err != nil {
			h.t.Fatal(err)
		}
	}
}

// linkToken returns the token from the last link emailed to email.
func (h *harness) linkToken(email string) string {
	h.t.Helper()
	h.sendLinks()
	h.links.mu.Lock()
	defer h.links.mu.Unlock()
	u, ok := h.links.urls[email]
	if !ok {
		h.t.Fatalf("no link emailed to %s", email)
	}
	_, tok, _ := strings.Cut(u, "#token=")
	return tok
}

func (h *harness) register(prefix string) account {
	h.t.Helper()
	a := account{slug: uniqueSlug(prefix), email: "admin@" + prefix + ".example.com", password: "a-long-password-123"}
	r := h.expect(h.do("POST", "/api/v1/auth/register", "", map[string]any{
		"invite_token": h.orgInvite(a.email),
		"tenant":       map[string]any{"name": "Org " + prefix, "slug": a.slug, "time_zone": "Asia/Dubai"},
		"admin":        map[string]any{"email": a.email, "password": a.password, "full_name": "Admin " + prefix},
	}), http.StatusCreated)
	a.tenantID = r.Body["tenant"].(map[string]any)["id"].(string)
	a.userID = r.Body["user"].(map[string]any)["id"].(string)
	return a
}

func (h *harness) login(a account) (access, refresh string) {
	h.t.Helper()
	r := h.expect(h.do("POST", "/api/v1/auth/login", "", map[string]any{"tenant": a.slug, "email": a.email, "password": a.password}), http.StatusOK)
	return r.Body["access_token"].(string), r.Body["refresh_token"].(string)
}

func (h *harness) auditActions(tenantID string) []string {
	h.t.Helper()
	var actions []string
	err := h.env.DB.InTx(context.Background(), uuid.MustParse(tenantID), func(ctx context.Context, tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT action FROM audit_events ORDER BY occurred_at, action`)
		if err != nil {
			return err
		}
		actions, err = pgx.CollectRows(rows, pgx.RowTo[string])
		return err
	})
	if err != nil {
		h.t.Fatal(err)
	}
	return actions
}

func TestAuthFlow(t *testing.T) {
	h := newHarness(t)
	a := h.register("flow")

	access, refresh := h.login(a)

	s := h.expect(h.do("GET", "/api/v1/auth/session", access, nil), http.StatusOK)
	if got := s.Body["user"].(map[string]any)["email"]; got != a.email {
		t.Fatalf("session email %v", got)
	}
	if roles := s.Body["roles"].([]any); len(roles) != 1 || roles[0] != "tenant_admin" {
		t.Fatalf("roles %v", roles)
	}
	if tz := s.Body["tenant"].(map[string]any)["time_zone"]; tz != "Asia/Dubai" {
		t.Fatalf("time zone %v", tz)
	}

	// Rotate.
	r := h.expect(h.do("POST", "/api/v1/auth/refresh", "", map[string]any{"refresh_token": refresh}), http.StatusOK)
	refresh2 := r.Body["refresh_token"].(string)
	if refresh2 == refresh {
		t.Fatal("refresh token was not rotated")
	}

	// Reusing the old token revokes the family, including the new token.
	h.expect(h.do("POST", "/api/v1/auth/refresh", "", map[string]any{"refresh_token": refresh}), http.StatusUnauthorized)
	h.expect(h.do("POST", "/api/v1/auth/refresh", "", map[string]any{"refresh_token": refresh2}), http.StatusUnauthorized)

	// Fresh login, then logout revokes it.
	_, refresh3 := h.login(a)
	h.expect(h.do("POST", "/api/v1/auth/logout", "", map[string]any{"refresh_token": refresh3}), http.StatusNoContent)
	h.expect(h.do("POST", "/api/v1/auth/refresh", "", map[string]any{"refresh_token": refresh3}), http.StatusUnauthorized)
	// Logout is idempotent.
	h.expect(h.do("POST", "/api/v1/auth/logout", "", map[string]any{"refresh_token": refresh3}), http.StatusNoContent)

	want := []string{"auth.login", "auth.refreshed", "auth.refresh_token_reused", "auth.login", "auth.logout"}
	got := h.auditActions(a.tenantID)
	for _, w := range []string{"tenant.created", "user.created", "user.role_granted"} {
		if !contains(got, w) {
			t.Errorf("audit log missing %q: %v", w, got)
		}
	}
	for _, w := range want {
		if !contains(got, w) {
			t.Errorf("audit log missing %q: %v", w, got)
		}
	}
}

func TestRefreshTokenExpiry(t *testing.T) {
	h := newHarness(t)
	a := h.register("expiry")
	_, refresh := h.login(a)
	h.clock.Advance(25 * time.Hour) // test refresh TTL is 24h
	h.expect(h.do("POST", "/api/v1/auth/refresh", "", map[string]any{"refresh_token": refresh}), http.StatusUnauthorized)
}

func TestLoginFailures(t *testing.T) {
	h := newHarness(t)
	a := h.register("fail")
	cases := map[string]map[string]any{
		"wrong password": {"tenant": a.slug, "email": a.email, "password": "wrong-password-123"},
		"unknown user":   {"tenant": a.slug, "email": "nobody@example.com", "password": a.password},
		"unknown tenant": {"tenant": "no-such-tenant", "email": a.email, "password": a.password},
	}
	for name, body := range cases {
		t.Run(name, func(t *testing.T) {
			r := h.expect(h.do("POST", "/api/v1/auth/login", "", body), http.StatusUnauthorized)
			if r.Body["code"] != "invalid_credentials" {
				t.Fatalf("code %v", r.Body["code"])
			}
		})
	}
	r := h.expect(h.do("POST", "/api/v1/auth/login", "", map[string]any{"email": a.email, "password": a.password}), http.StatusBadRequest)
	if r.Body["code"] != "tenant_required" {
		t.Fatalf("code %v", r.Body["code"])
	}
}

// TestCrossTenantIsolation proves tenant B cannot read or change tenant A's
// data through the auth endpoints (rule 2).
func TestCrossTenantIsolation(t *testing.T) {
	h := newHarness(t)
	a := h.register("tenanta")
	b := h.register("tenantb")
	accessB, refreshB := h.login(b)

	// B's credentials do not work against A's tenant, even with the same email.
	h.expect(h.do("POST", "/api/v1/auth/login", "", map[string]any{"tenant": a.slug, "email": b.email, "password": b.password}), http.StatusUnauthorized)

	// B's session only ever shows B.
	s := h.expect(h.do("GET", "/api/v1/auth/session", accessB, nil), http.StatusOK)
	if s.Body["tenant"].(map[string]any)["id"] != b.tenantID {
		t.Fatal("session returned another tenant")
	}

	// Re-targeting B's refresh token at tenant A fails and leaves B's session intact.
	_, secret, _ := strings.Cut(refreshB, ".")
	forged := a.tenantID + "." + secret
	h.expect(h.do("POST", "/api/v1/auth/refresh", "", map[string]any{"refresh_token": forged}), http.StatusUnauthorized)
	h.expect(h.do("POST", "/api/v1/auth/logout", "", map[string]any{"refresh_token": forged}), http.StatusNoContent)
	h.expect(h.do("POST", "/api/v1/auth/refresh", "", map[string]any{"refresh_token": refreshB}), http.StatusOK)

	// B's activity is not in A's audit log, and A's log only has A's events.
	for _, act := range h.auditActions(a.tenantID) {
		if act == "auth.login" || act == "auth.refreshed" {
			t.Fatalf("tenant A audit log contains %q from tenant B", act)
		}
	}

	// The same email can exist independently in two tenants.
	c := account{slug: uniqueSlug("tenantc"), email: a.email, password: "another-password-456"}
	h.expect(h.do("POST", "/api/v1/auth/register", "", map[string]any{
		"invite_token": h.orgInvite(c.email),
		"tenant":       map[string]any{"name": "C", "slug": c.slug},
		"admin":        map[string]any{"email": c.email, "password": c.password, "full_name": "C"},
	}), http.StatusCreated)
	h.login(c)
	h.expect(h.do("POST", "/api/v1/auth/login", "", map[string]any{"tenant": a.slug, "email": a.email, "password": c.password}), http.StatusUnauthorized)
}

func TestAuthenticationRequired(t *testing.T) {
	h := newHarness(t)
	r := h.expect(h.do("GET", "/api/v1/auth/session", "", nil), http.StatusUnauthorized)
	if ct := r.Header.Get("Content-Type"); ct != "application/problem+json" {
		t.Fatalf("content type %q", ct)
	}
	if r.Body["type"] != "/problems/unauthorized" || r.Body["status"] != float64(401) {
		t.Fatalf("problem body %s", r.Raw)
	}
	h.expect(h.do("GET", "/api/v1/auth/session", "not-a-jwt", nil), http.StatusUnauthorized)

	// Expired access token.
	a := h.register("expired")
	access, _ := h.login(a)
	h.clock.Advance(16 * time.Minute)
	h.expect(h.do("GET", "/api/v1/auth/session", access, nil), http.StatusUnauthorized)
}

func TestRegisterValidation(t *testing.T) {
	h := newHarness(t)
	r := h.expect(h.do("POST", "/api/v1/auth/register", "", map[string]any{
		"tenant": map[string]any{"name": "X", "slug": "Bad Slug!"},
		"admin":  map[string]any{"email": "admin@example.com", "password": "short", "full_name": "X"},
	}), http.StatusUnprocessableEntity)
	if r.Body["code"] != "validation_failed" {
		t.Fatalf("body %s", r.Raw)
	}
	if strings.Contains(string(r.Raw), "short") && strings.Contains(string(r.Raw), `"short"`) {
		t.Fatalf("problem echoes the rejected password: %s", r.Raw)
	}

	r = h.expect(h.do("POST", "/api/v1/auth/register", "", map[string]any{
		"invite_token": h.orgInvite("admin@example.com"),
		"tenant":       map[string]any{"name": "X", "slug": uniqueSlug("tz"), "time_zone": "Mars/Olympus"},
		"admin":        map[string]any{"email": "admin@example.com", "password": "a-long-password-123", "full_name": "X"},
	}), http.StatusUnprocessableEntity)
	if !strings.Contains(string(r.Raw), "invalid_time_zone") {
		t.Fatalf("body %s", r.Raw)
	}

	a := h.register("dupe")
	r = h.expect(h.do("POST", "/api/v1/auth/register", "", map[string]any{
		"invite_token": h.orgInvite("admin@example.com"),
		"tenant":       map[string]any{"name": "X", "slug": a.slug},
		"admin":        map[string]any{"email": "admin@example.com", "password": "a-long-password-123", "full_name": "X"},
	}), http.StatusConflict)
	if r.Body["code"] != "tenant_slug_taken" {
		t.Fatalf("body %s", r.Raw)
	}
}

func TestIdempotencyKey(t *testing.T) {
	h := newHarness(t)
	key := "test-key-" + uuid.NewString()
	body := map[string]any{
		"invite_token": h.orgInvite("admin@idem.example.com"),
		"tenant":       map[string]any{"name": "Idem", "slug": uniqueSlug("idem")},
		"admin":        map[string]any{"email": "admin@idem.example.com", "password": "a-long-password-123", "full_name": "Idem"},
	}
	first := h.expect(h.do("POST", "/api/v1/auth/register", "", body, "Idempotency-Key", key), http.StatusCreated)
	second := h.expect(h.do("POST", "/api/v1/auth/register", "", body, "Idempotency-Key", key), http.StatusCreated)
	if second.Header.Get("Idempotent-Replayed") != "true" || !bytes.Equal(first.Raw, second.Raw) {
		t.Fatalf("second response was not a replay: %s", second.Raw)
	}
	body["tenant"].(map[string]any)["name"] = "Different"
	h.expect(h.do("POST", "/api/v1/auth/register", "", body, "Idempotency-Key", key), http.StatusUnprocessableEntity)

	// Login is exempt: tokens are never cached or replayed.
	a := h.register("idemlogin")
	creds := map[string]any{"tenant": a.slug, "email": a.email, "password": a.password}
	l1 := h.expect(h.do("POST", "/api/v1/auth/login", "", creds, "Idempotency-Key", key+"-login"), http.StatusOK)
	l2 := h.expect(h.do("POST", "/api/v1/auth/login", "", creds, "Idempotency-Key", key+"-login"), http.StatusOK)
	if l1.Body["refresh_token"] == l2.Body["refresh_token"] {
		t.Fatal("login response was replayed from the idempotency cache")
	}
}

func TestHealth(t *testing.T) {
	h := newHarness(t)
	h.expect(h.do("GET", "/healthz", "", nil), http.StatusOK)
	r := h.expect(h.do("GET", "/readyz", "", nil), http.StatusOK)
	if r.Body["checks"].(map[string]any)["postgres"] != "ok" {
		t.Fatalf("readyz %s", r.Raw)
	}
	h.expect(h.do("GET", "/api/v1/nope", "", nil), http.StatusNotFound)
}

func contains(xs []string, x string) bool {
	for _, v := range xs {
		if v == x {
			return true
		}
	}
	return false
}

// expectProblem checks a problem+json response's status and code.
func (h *harness) expectProblem(r resp, status int, code string) resp {
	h.t.Helper()
	if r.Status != status || r.Body["code"] != code {
		h.t.Fatalf("got %d %v, want %d %s; body: %s", r.Status, r.Body["code"], status, code, r.Raw)
	}
	return r
}
