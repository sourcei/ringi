package app_test

import (
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	jose "github.com/go-jose/go-jose/v4"
	"github.com/go-jose/go-jose/v4/jwt"
	"github.com/jackc/pgx/v5/pgxpool"
)

// fakeIdP is a minimal OpenID Connect provider: discovery, keys, and a token
// endpoint that checks the client secret and PKCE verifier and signs real
// RS256 ID tokens.
type fakeIdP struct {
	t        *testing.T
	srv      *httptest.Server
	key      *rsa.PrivateKey
	clientID string
	secret   string
	now      func() time.Time

	mu    sync.Mutex
	codes map[string]idpGrant
}

type idpGrant struct {
	nonce, challenge, redirect string
	claims                     map[string]any
}

func newFakeIdP(t *testing.T, now func() time.Time) *fakeIdP {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	f := &fakeIdP{t: t, key: key, clientID: "ringi-client", secret: "idp-client-secret-value", now: now, codes: map[string]idpGrant{}}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /.well-known/openid-configuration", func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"issuer": f.srv.URL, "authorization_endpoint": f.srv.URL + "/authorize", "token_endpoint": f.srv.URL + "/token",
			"jwks_uri": f.srv.URL + "/jwks", "response_types_supported": []string{"code"},
			"subject_types_supported": []string{"public"}, "id_token_signing_alg_values_supported": []string{"RS256"},
		})
	})
	mux.HandleFunc("GET /jwks", func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(jose.JSONWebKeySet{Keys: []jose.JSONWebKey{{Key: &f.key.PublicKey, KeyID: "k1", Algorithm: "RS256", Use: "sig"}}})
	})
	mux.HandleFunc("POST /token", f.token)
	f.srv = httptest.NewServer(mux)
	t.Cleanup(f.srv.Close)
	return f
}

func (f *fakeIdP) token(w http.ResponseWriter, r *http.Request) {
	_ = r.ParseForm()
	id, secret, ok := r.BasicAuth()
	if !ok {
		id, secret = r.PostForm.Get("client_id"), r.PostForm.Get("client_secret")
	}
	if id != f.clientID || secret != f.secret {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"error":"invalid_client"}`))
		return
	}
	f.mu.Lock()
	g, ok := f.codes[r.PostForm.Get("code")]
	delete(f.codes, r.PostForm.Get("code"))
	f.mu.Unlock()
	sum := sha256.Sum256([]byte(r.PostForm.Get("code_verifier")))
	if !ok || base64.RawURLEncoding.EncodeToString(sum[:]) != g.challenge || r.PostForm.Get("redirect_uri") != g.redirect {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"error":"invalid_grant"}`))
		return
	}
	now := f.now()
	claims := map[string]any{"iss": f.srv.URL, "aud": f.clientID, "nonce": g.nonce, "iat": now.Unix(), "exp": now.Add(5 * time.Minute).Unix()}
	for k, v := range g.claims {
		claims[k] = v
	}
	signer, err := jose.NewSigner(jose.SigningKey{Algorithm: jose.RS256, Key: f.key}, (&jose.SignerOptions{}).WithHeader("kid", "k1"))
	if err != nil {
		f.t.Fatal(err)
	}
	idToken, err := jwt.Signed(signer).Claims(claims).Serialize()
	if err != nil {
		f.t.Fatal(err)
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"access_token": "at", "token_type": "Bearer", "expires_in": 300, "id_token": idToken})
}

// authorize plays the person signing in at the provider: it checks the
// authorization request and returns the callback path and query Ringi
// registered, with a fresh code.
func (f *fakeIdP) authorize(authURL string, claims map[string]any) string {
	f.t.Helper()
	u, err := url.Parse(authURL)
	if err != nil || !strings.HasPrefix(authURL, f.srv.URL+"/authorize") {
		f.t.Fatalf("not an authorization URL: %s", authURL)
	}
	q := u.Query()
	if q.Get("client_id") != f.clientID || q.Get("code_challenge_method") != "S256" || q.Get("nonce") == "" || !strings.Contains(q.Get("scope"), "openid") {
		f.t.Fatalf("bad authorization request: %s", authURL)
	}
	code := "code-" + q.Get("state")[:8]
	f.mu.Lock()
	f.codes[code] = idpGrant{nonce: q.Get("nonce"), challenge: q.Get("code_challenge"), redirect: q.Get("redirect_uri"), claims: claims}
	f.mu.Unlock()
	cb, _ := url.Parse(q.Get("redirect_uri"))
	return cb.Path + "?" + url.Values{"code": {code}, "state": {q.Get("state")}}.Encode()
}

var noRedirect = &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

// get requests path without following redirects, with an optional SSO cookie.
func (h *harness) get(path, ssoCookie string) *http.Response {
	h.t.Helper()
	req, _ := http.NewRequest(http.MethodGet, h.srv.URL+path, nil)
	if ssoCookie != "" {
		req.AddCookie(&http.Cookie{Name: "ringi_sso", Value: ssoCookie})
	}
	res, err := noRedirect.Do(req)
	if err != nil {
		h.t.Fatal(err)
	}
	_ = res.Body.Close()
	return res
}

func cookieValue(res *http.Response, name string) string {
	for _, c := range res.Cookies() {
		if c.Name == name {
			return c.Value
		}
	}
	return ""
}

// ssoStart begins a sign-in and returns the provider URL and browser cookie.
func (h *harness) ssoStart(slug string) (authURL, browser string) {
	h.t.Helper()
	res := h.get("/api/v1/auth/sso/"+slug+"/start", "")
	if res.StatusCode != http.StatusFound {
		h.t.Fatalf("start: status %d", res.StatusCode)
	}
	browser = cookieValue(res, "ringi_sso")
	if browser == "" {
		h.t.Fatal("start: no ringi_sso cookie")
	}
	for _, c := range res.Cookies() {
		if c.Name == "ringi_sso" && (c.SameSite != http.SameSiteLaxMode || !c.HttpOnly) {
			h.t.Fatalf("ringi_sso cookie must be HttpOnly and SameSite=Lax: %+v", c)
		}
	}
	return res.Header.Get("Location"), browser
}

// ssoSignIn runs start, provider and callback; it returns where the callback
// sent the browser and the browser cookie.
func (h *harness) ssoSignIn(idp *fakeIdP, slug string, claims map[string]any) (location, browser string) {
	h.t.Helper()
	authURL, browser := h.ssoStart(slug)
	res := h.get(idp.authorize(authURL, claims), browser)
	if res.StatusCode != http.StatusFound {
		h.t.Fatalf("callback: status %d", res.StatusCode)
	}
	return res.Header.Get("Location"), browser
}

func ssoCode(t *testing.T, location string) string {
	t.Helper()
	code, ok := strings.CutPrefix(location, "/sso/complete?code=")
	if !ok {
		t.Fatalf("callback went to %s, want /sso/complete", location)
	}
	c, _ := url.QueryUnescape(code)
	return c
}

func wantSSOError(t *testing.T, location, slug, reason string) {
	t.Helper()
	if want := "/login/" + slug + "?sso_error=" + reason; location != want {
		t.Fatalf("redirected to %s, want %s", location, want)
	}
}

func (h *harness) enableSSO(token string, idp *fakeIdP, mode string, domains ...string) resp {
	h.t.Helper()
	if len(domains) == 0 {
		domains = []string{"Example.com"}
	}
	return h.expect(h.do("PUT", "/api/v1/organisation/sso", token, map[string]any{
		"mode": mode, "label": "Acme ID", "issuer": idp.srv.URL, "client_id": idp.clientID,
		"client_secret": idp.secret, "allowed_domains": domains,
	}), http.StatusOK)
}

func TestSSOSettings(t *testing.T) {
	h := newHarness(t)
	idp := newFakeIdP(t, h.clock.Now)
	a := h.register("ssoset")
	b := h.register("ssosetb")
	tokA, _ := h.login(a)
	tokB, _ := h.login(b)

	got := h.expect(h.do("GET", "/api/v1/organisation/sso", tokA, nil), http.StatusOK).Body
	if got["mode"] != "off" || got["client_secret_set"] != false || got["redirect_uri"] != "https://hr.example.com/api/v1/auth/sso/"+a.slug+"/callback" {
		t.Fatalf("default settings: %v", got)
	}

	// HR admins can't change sign-in settings; only tenant admins.
	f := h.setupOrg(tokA)
	hr := h.createEmployee(tokA, f, "H1", "Hana", "")
	h.giveLogin(tokA, hr["id"].(string), "hr_admin")
	hrTok := h.loginAs(a.slug, "hana@example.com")
	h.expectProblem(h.do("GET", "/api/v1/organisation/sso", hrTok, nil), http.StatusForbidden, "forbidden")
	h.expectProblem(h.do("PUT", "/api/v1/organisation/sso", hrTok, map[string]any{"mode": "off", "label": "", "issuer": "", "client_id": "", "allowed_domains": []string{}}),
		http.StatusForbidden, "forbidden")

	// Turning it on needs every field, and a reachable issuer.
	base := map[string]any{"mode": "optional", "label": "Acme ID", "issuer": idp.srv.URL, "client_id": idp.clientID, "allowed_domains": []string{"example.com"}}
	r := h.expectProblem(h.do("PUT", "/api/v1/organisation/sso", tokA, base), http.StatusUnprocessableEntity, "validation_failed")
	if !strings.Contains(string(r.Raw), "client_secret") {
		t.Fatalf("want client_secret error: %s", r.Raw)
	}
	bad := map[string]any{}
	for k, v := range base {
		bad[k] = v
	}
	bad["client_secret"], bad["allowed_domains"] = idp.secret, []string{}
	h.expectProblem(h.do("PUT", "/api/v1/organisation/sso", tokA, bad), http.StatusUnprocessableEntity, "validation_failed")
	bad["allowed_domains"], bad["issuer"] = []string{"example.com"}, idp.srv.URL+"/nowhere"
	r = h.expectProblem(h.do("PUT", "/api/v1/organisation/sso", tokA, bad), http.StatusUnprocessableEntity, "validation_failed")
	if !strings.Contains(string(r.Raw), "discovery_failed") {
		t.Fatalf("want discovery_failed: %s", r.Raw)
	}

	r = h.enableSSO(tokA, idp, "optional")
	if r.Body["client_secret_set"] != true || strings.Contains(string(r.Raw), idp.secret) {
		t.Fatalf("secret must be stored and never returned: %s", r.Raw)
	}
	if d := r.Body["allowed_domains"].([]any); len(d) != 1 || d[0] != "example.com" {
		t.Fatalf("domains not normalised: %v", d)
	}
	// A pasted discovery address is cut back to the issuer.
	disc := map[string]any{}
	for k, v := range base {
		disc[k] = v
	}
	disc["issuer"] = idp.srv.URL + "/.well-known/openid-configuration"
	r = h.expect(h.do("PUT", "/api/v1/organisation/sso", tokA, disc), http.StatusOK)
	if r.Body["issuer"] != idp.srv.URL {
		t.Fatalf("issuer not trimmed: %v", r.Body["issuer"])
	}
	// Leaving the secret out keeps it.
	base["label"] = "Acme Login"
	r = h.expect(h.do("PUT", "/api/v1/organisation/sso", tokA, base), http.StatusOK)
	if r.Body["client_secret_set"] != true || r.Body["label"] != "Acme Login" {
		t.Fatalf("update: %v", r.Body)
	}
	var stored []byte
	if err := h.env.DB.Pool.QueryRow(t.Context(), `SELECT client_secret_enc FROM sso_settings WHERE tenant_id = $1`, a.tenantID).Scan(&stored); err == nil {
		t.Fatal("the app role read another tenant's row without a tenant context")
	}

	// The sign-in page learns about it; other organisations are unaffected.
	org := h.expect(h.do("GET", "/api/v1/auth/organisation?slug="+a.slug, "", nil), http.StatusOK).Body
	if sso, _ := org["sso"].(map[string]any); sso["label"] != "Acme Login" || sso["required"] != false {
		t.Fatalf("sign-in organisation: %v", org)
	}
	if org := h.expect(h.do("GET", "/api/v1/auth/organisation?slug="+b.slug, "", nil), http.StatusOK).Body; org["sso"] != nil {
		t.Fatalf("tenant B shows A's SSO: %v", org)
	}
	if got := h.expect(h.do("GET", "/api/v1/organisation/sso", tokB, nil), http.StatusOK).Body; got["mode"] != "off" || got["issuer"] != "" {
		t.Fatalf("tenant B reads A's settings: %v", got)
	}
	if !contains(h.auditActions(a.tenantID), "sso.settings_updated") {
		t.Fatal("settings change not audited")
	}
}

func TestSSOSignIn(t *testing.T) {
	h := newHarness(t)
	idp := newFakeIdP(t, h.clock.Now)
	a := h.register("ssoin")
	tokA, _ := h.login(a)
	h.enableSSO(tokA, idp, "optional")
	f := h.setupOrg(tokA)
	// Invited, no password: single sign-on is how Sara gets in.
	sara := h.createEmployee(tokA, f, "S1", "Sara", "")
	h.expect(h.do("POST", "/api/v1/employees/"+sara["id"].(string)+"/invite", tokA, map[string]any{}), http.StatusOK)
	claims := map[string]any{"sub": "sara-sub", "email": "Sara@Example.com", "email_verified": true}

	loc, browser := h.ssoSignIn(idp, a.slug, claims)
	code := ssoCode(t, loc)
	ex := h.expect(h.do("POST", "/api/v1/auth/sso/exchange", "", map[string]any{"token": code}, "Cookie", "ringi_sso="+browser), http.StatusOK)
	if ex.Body["refresh_token"] != nil || !strings.Contains(ex.Header.Get("Set-Cookie"), "ringi_refresh=") {
		t.Fatalf("exchange must set the refresh cookie only: %s %v", ex.Raw, ex.Header)
	}
	sess := h.expect(h.do("GET", "/api/v1/auth/session", ex.Body["access_token"].(string), nil), http.StatusOK).Body
	if sess["user"].(map[string]any)["email"] != "sara@example.com" {
		t.Fatalf("session: %v", sess)
	}
	// The code works once.
	h.expectProblem(h.do("POST", "/api/v1/auth/sso/exchange", "", map[string]any{"token": code}, "Cookie", "ringi_sso="+browser), http.StatusBadRequest, "invalid_sso_code")

	// Linked by subject: a changed email at the provider still signs Sara in.
	loc, browser = h.ssoSignIn(idp, a.slug, map[string]any{"sub": "sara-sub", "email": "sara.renamed@example.com"})
	h.expect(h.do("POST", "/api/v1/auth/sso/exchange", "", map[string]any{"token": ssoCode(t, loc)}, "Cookie", "ringi_sso="+browser), http.StatusOK)

	// The code only works in the browser that started the sign-in, and only
	// within a minute.
	loc, _ = h.ssoSignIn(idp, a.slug, claims)
	_, other := h.ssoStart(a.slug)
	h.expectProblem(h.do("POST", "/api/v1/auth/sso/exchange", "", map[string]any{"token": ssoCode(t, loc)}, "Cookie", "ringi_sso="+other), http.StatusBadRequest, "invalid_sso_code")
	loc, browser = h.ssoSignIn(idp, a.slug, claims)
	h.clock.Advance(2 * time.Minute)
	h.expectProblem(h.do("POST", "/api/v1/auth/sso/exchange", "", map[string]any{"token": ssoCode(t, loc)}, "Cookie", "ringi_sso="+browser), http.StatusBadRequest, "invalid_sso_code")

	// The callback only works in the starting browser, once.
	authURL, _ := h.ssoStart(a.slug)
	cb := idp.authorize(authURL, claims)
	wantSSOError(t, h.get(cb, other).Header.Get("Location"), a.slug, "sso_failed")
	authURL, browser = h.ssoStart(a.slug)
	cb = idp.authorize(authURL, claims)
	ssoCode(t, h.get(cb, browser).Header.Get("Location"))
	wantSSOError(t, h.get(cb, browser).Header.Get("Location"), a.slug, "sso_failed")

	refused := map[string]map[string]any{
		"unknown person":         {"sub": "nobody", "email": "nobody@example.com", "email_verified": true},
		"domain not allowed":     {"sub": "out", "email": "sara@other.org", "email_verified": true},
		"email not verified":     {"sub": "unv", "email": "sara@example.com", "email_verified": false},
		"no email":               {"sub": "noemail"},
		"other subject, same me": {"sub": "impostor", "email": "sara@example.com", "email_verified": true},
	}
	for name, c := range refused {
		loc, _ := h.ssoSignIn(idp, a.slug, c)
		if want := "/login/" + a.slug + "?sso_error=sso_no_account"; loc != want {
			t.Errorf("%s: redirected to %s, want %s", name, loc, want)
		}
	}
	// A token for another sign-in (wrong nonce) is rejected.
	loc, _ = h.ssoSignIn(idp, a.slug, map[string]any{"sub": "sara-sub", "email": "sara@example.com", "nonce": "replayed"})
	wantSSOError(t, loc, a.slug, "sso_failed")
	// Cancelling at the provider.
	authURL, browser = h.ssoStart(a.slug)
	state, _ := url.Parse(authURL)
	wantSSOError(t, h.get("/api/v1/auth/sso/"+a.slug+"/callback?error=access_denied&state="+state.Query().Get("state"), browser).Header.Get("Location"), a.slug, "sso_cancelled")

	// Disabled people can't get in.
	owner, err := pgxpool.New(t.Context(), h.env.OwnerURL)
	if err != nil {
		t.Fatal(err)
	}
	defer owner.Close()
	if _, err := owner.Exec(t.Context(), `UPDATE users SET status = 'disabled' WHERE tenant_id = $1 AND email = 'sara@example.com'`, a.tenantID); err != nil {
		t.Fatal(err)
	}
	loc, _ = h.ssoSignIn(idp, a.slug, claims)
	wantSSOError(t, loc, a.slug, "sso_no_account")

	acts := h.auditActions(a.tenantID)
	for _, want := range []string{"auth.sso_linked", "auth.login", "auth.sso_refused"} {
		if !contains(acts, want) {
			t.Errorf("audit trail lacks %s: %v", want, acts)
		}
	}
}

func TestSSOCrossTenant(t *testing.T) {
	h := newHarness(t)
	idp := newFakeIdP(t, h.clock.Now)
	a := h.register("ssoxa")
	b := h.register("ssoxb")
	tokA, _ := h.login(a)
	tokB, _ := h.login(b)

	// B hasn't turned it on.
	res := h.get("/api/v1/auth/sso/"+b.slug+"/start", "")
	wantSSOError(t, res.Header.Get("Location"), b.slug, "sso_disabled")
	if cookieValue(res, "ringi_sso") != "" {
		t.Fatal("no cookie when sign-on is off")
	}
	// An unknown organisation isn't echoed back.
	if loc := h.get("/api/v1/auth/sso/nobody-here/start", "").Header.Get("Location"); loc != "/login?sso_error=sso_disabled" {
		t.Fatalf("unknown organisation: %s", loc)
	}

	// Domains match exactly: a subdomain must be listed itself.
	h.enableSSO(tokA, idp, "optional", "ssoxa.example.com")
	h.enableSSO(tokB, idp, "optional", "ssoxa.example.com")
	// The same address has an account in both organisations.
	claims := map[string]any{"sub": "shared-sub", "email": a.email, "email_verified": true}

	// A sign-in started for A can't be finished at B's callback.
	authURL, browser := h.ssoStart(a.slug)
	cb := idp.authorize(authURL, claims)
	cbB := strings.Replace(cb, "/sso/"+a.slug+"/", "/sso/"+b.slug+"/", 1)
	wantSSOError(t, h.get(cbB, browser).Header.Get("Location"), b.slug, "sso_failed")

	// A one-time code for A, relabelled as B's, is refused.
	loc, browser := h.ssoSignIn(idp, a.slug, claims)
	code := ssoCode(t, loc)
	_, secret, _ := strings.Cut(code, ".")
	h.expectProblem(h.do("POST", "/api/v1/auth/sso/exchange", "", map[string]any{"token": b.tenantID + "." + secret}, "Cookie", "ringi_sso="+browser), http.StatusBadRequest, "invalid_sso_code")
	ex := h.expect(h.do("POST", "/api/v1/auth/sso/exchange", "", map[string]any{"token": code}, "Cookie", "ringi_sso="+browser), http.StatusOK)
	sess := h.expect(h.do("GET", "/api/v1/auth/session", ex.Body["access_token"].(string), nil), http.StatusOK).Body
	if sess["tenant"].(map[string]any)["id"] != a.tenantID {
		t.Fatalf("signed in to the wrong organisation: %v", sess["tenant"])
	}
}

func TestSSORequired(t *testing.T) {
	h := newHarness(t)
	idp := newFakeIdP(t, h.clock.Now)
	a := h.register("ssoreq")
	tokA, _ := h.login(a)
	f := h.setupOrg(tokA)
	emp := h.createEmployee(tokA, f, "E1", "Omar", "")
	h.giveLogin(tokA, emp["id"].(string))
	h.loginAs(a.slug, "omar@example.com")

	h.enableSSO(tokA, idp, "required")
	org := h.expect(h.do("GET", "/api/v1/auth/organisation?slug="+a.slug, "", nil), http.StatusOK).Body
	if org["sso"].(map[string]any)["required"] != true {
		t.Fatalf("sign-in organisation: %v", org)
	}
	// Employees must use single sign-on; a wrong password still says only
	// that the password is wrong.
	login := func(email, pw string) resp {
		return h.do("POST", "/api/v1/auth/login", "", map[string]any{"tenant": a.slug, "email": email, "password": pw})
	}
	h.expectProblem(login("omar@example.com", "employee-password-1"), http.StatusForbidden, "sso_required")
	h.expectProblem(login("omar@example.com", "wrong-password-123"), http.StatusUnauthorized, "invalid_credentials")
	// Tenant admins keep their password in case the provider is down.
	h.login(a)

	// No reset links for passwords that can't be used.
	h.sendLinks()
	h.expect(h.do("POST", "/api/v1/auth/password-reset", "", map[string]any{"tenant": a.slug, "email": "omar@example.com"}), http.StatusAccepted)
	h.sendLinks()
	h.links.mu.Lock()
	kind := h.links.kinds["omar@example.com"]
	h.links.mu.Unlock()
	if kind == "auth.password_reset" {
		t.Fatal("reset link sent although the organisation requires single sign-on")
	}

	// Single sign-on works for Omar.
	loc, browser := h.ssoSignIn(idp, a.slug, map[string]any{"sub": "omar", "email": "omar@example.com", "email_verified": true})
	h.expect(h.do("POST", "/api/v1/auth/sso/exchange", "", map[string]any{"token": ssoCode(t, loc)}, "Cookie", "ringi_sso="+browser), http.StatusOK)

	// Back to optional: passwords work again.
	h.enableSSO(tokA, idp, "optional")
	h.loginAs(a.slug, "omar@example.com")
}
