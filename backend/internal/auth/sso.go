package auth

// Single sign-on with OpenID Connect. Each organisation's tenant admins set
// up their own identity provider in the app; nothing is configured on the
// server except whether private-network issuers are allowed.
//
// The browser flow:
//  1. GET  /auth/sso/{slug}/start     stores state, nonce and a PKCE verifier,
//     sets a browser-binding cookie and redirects to the provider.
//  2. GET  /auth/sso/{slug}/callback  checks state and cookie, exchanges the
//     code, verifies the ID token and nonce, finds the person, and redirects
//     to the web app with a one-time code.
//  3. POST /auth/sso/exchange         turns the one-time code into a session,
//     in the same browser, within a minute.
//
// Only people who already have an account can sign in: the first time by a
// verified email in an allowed domain, afterwards by the provider's subject.

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"golang.org/x/oauth2"

	"github.com/sourcei/ringi/backend/internal/audit"
	"github.com/sourcei/ringi/backend/internal/auth/store"
	"github.com/sourcei/ringi/backend/internal/platform/authz"
	"github.com/sourcei/ringi/backend/internal/platform/crypto"
	"github.com/sourcei/ringi/backend/internal/platform/db"
	"github.com/sourcei/ringi/backend/internal/platform/ids"
	"github.com/sourcei/ringi/backend/internal/platform/problem"
	"github.com/sourcei/ringi/backend/internal/platform/safehttp"
	"github.com/sourcei/ringi/backend/internal/tenant"
)

// SSO modes, matching the database CHECK constraint.
const (
	SSOOff      = "off"
	SSOOptional = "optional"
	SSORequired = "required"
)

const (
	ssoLoginTTL     = 10 * time.Minute
	ssoCodeTTL      = time.Minute
	ssoProviderTTL  = time.Hour
	ssoHTTPTimeout  = 15 * time.Second
	ssoCallbackPath = "/api/v1/auth/sso/%s/callback"
)

// Reasons a browser sign-in ends back on the sign-in page. The web app shows
// a message for each; the spec lists them.
const (
	SSOErrCancelled = "sso_cancelled"
	SSOErrFailed    = "sso_failed"
	SSOErrDisabled  = "sso_disabled"
	SSOErrNoAccount = "sso_no_account"
)

// SSOError ends a browser sign-in with a reason for the sign-in page. Detail
// is for the server log and audit trail only.
type SSOError struct {
	Reason, Detail string
}

func (e *SSOError) Error() string { return "sso: " + e.Reason + ": " + e.Detail }

func ssoErr(reason, detail string) error { return &SSOError{Reason: reason, Detail: detail} }

// Errors returned to API callers.
var (
	ErrSSORequired    = problem.New(http.StatusForbidden, "sso_required", "Your organisation signs in with single sign-on")
	ErrInvalidSSOCode = problem.New(http.StatusBadRequest, "invalid_sso_code", "This sign-in has expired; please start again")
)

// Sealer encrypts fields with the organisation's key.
type Sealer interface {
	SealString(ctx context.Context, tx pgx.Tx, s, aad string) ([]byte, error)
	OpenString(ctx context.Context, tx pgx.Tx, ct []byte, aad string) (string, error)
}

// SSOOptions configure single sign-on.
type SSOOptions struct {
	Keys Sealer
	// AllowPrivateIssuers permits identity providers on private addresses
	// and plain HTTP (RINGI_SSO_ALLOW_PRIVATE_ISSUERS).
	AllowPrivateIssuers bool
}

type ssoState struct {
	keys         Sealer
	allowPrivate bool
	client       *http.Client

	mu        sync.Mutex
	providers map[string]cachedProvider
}

type cachedProvider struct {
	p       *oidc.Provider
	fetched time.Time
}

// EnableSSO turns single sign-on on for this server. Without it, the SSO
// endpoints report that sign-on is off.
func (s *Service) EnableSSO(o SSOOptions) {
	client := safehttp.PublicOnly(ssoHTTPTimeout)
	if o.AllowPrivateIssuers {
		client = safehttp.Any(ssoHTTPTimeout)
	}
	s.sso = &ssoState{keys: o.Keys, allowPrivate: o.AllowPrivateIssuers, client: client, providers: map[string]cachedProvider{}}
}

// SSOSettings are an organisation's single sign-on settings.
type SSOSettings struct {
	Mode, Label, Issuer, ClientID string
	ClientSecretSet               bool
	AllowedDomains                []string
	RedirectURI                   string
	UpdatedAt                     *time.Time
}

// SSOSettingsInput replaces the settings. A nil ClientSecret keeps the
// stored one.
type SSOSettingsInput struct {
	Mode, Label, Issuer, ClientID string
	ClientSecret                  *string
	AllowedDomains                []string
}

// SignInSSO is what the sign-in page needs to offer single sign-on.
type SignInSSO struct {
	Label    string
	Required bool
}

func secretAAD(tenantID uuid.UUID) string {
	return crypto.AAD("sso_settings", "client_secret_enc", tenantID)
}

func (s *Service) redirectURI(slug string) string {
	return s.opts.PublicURL + fmt.Sprintf(ssoCallbackPath, url.PathEscape(slug))
}

// GetSSOSettings returns the current organisation's settings.
func (s *Service) GetSSOSettings(ctx context.Context) (SSOSettings, error) {
	p, err := authz.MustFromContext(ctx)
	if err != nil {
		return SSOSettings{}, err
	}
	if err := s.policy.CanManageSSO(p); err != nil {
		return SSOSettings{}, err
	}
	var out SSOSettings
	err = s.db.InTx(ctx, p.TenantID, func(ctx context.Context, tx pgx.Tx) error {
		t, err := s.tenants.Get(ctx, tx, p.TenantID)
		if err != nil {
			return err
		}
		row, err := store.New(tx).GetSsoSettings(ctx, p.TenantID)
		switch {
		case db.IsNoRows(err):
			out = SSOSettings{Mode: SSOOff, AllowedDomains: []string{}}
		case err != nil:
			return err
		default:
			out = settingsFromRow(row)
		}
		out.RedirectURI = s.redirectURI(t.Slug)
		return nil
	})
	return out, err
}

func settingsFromRow(r store.SsoSetting) SSOSettings {
	updated := r.UpdatedAt
	return SSOSettings{
		Mode: r.Mode, Label: r.Label, Issuer: r.Issuer, ClientID: r.ClientID,
		ClientSecretSet: len(r.ClientSecretEnc) > 0, AllowedDomains: r.AllowedDomains, UpdatedAt: &updated,
	}
}

var domainRe = regexp.MustCompile(`^([a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?\.)+[a-z]{2,63}$`)

// normalizeSSO trims and checks the input. Settings that are off may be
// incomplete, so an admin can save a draft before turning it on.
func (s *Service) normalizeSSO(in SSOSettingsInput, haveSecret bool) (SSOSettingsInput, []problem.FieldError) {
	var fields []problem.FieldError
	in.Label = strings.TrimSpace(in.Label)
	// Admins often paste the discovery document's address; the issuer is
	// the part before it.
	in.Issuer = strings.TrimRight(strings.TrimSpace(in.Issuer), "/")
	in.Issuer = strings.TrimRight(strings.TrimSuffix(in.Issuer, "/.well-known/openid-configuration"), "/")
	in.ClientID = strings.TrimSpace(in.ClientID)
	if in.ClientSecret != nil {
		v := strings.TrimSpace(*in.ClientSecret)
		if v == "" {
			in.ClientSecret = nil
		} else {
			in.ClientSecret = &v
		}
	}
	domains := make([]string, 0, len(in.AllowedDomains))
	for _, d := range in.AllowedDomains {
		d = strings.TrimPrefix(strings.ToLower(strings.TrimSpace(d)), "@")
		if d == "" || slices.Contains(domains, d) {
			continue
		}
		if !domainRe.MatchString(d) {
			fields = append(fields, problem.FieldError{Field: "allowed_domains", Code: "invalid_domain"})
			continue
		}
		domains = append(domains, d)
	}
	in.AllowedDomains = domains

	switch in.Mode {
	case SSOOff:
		if in.Issuer != "" && !s.validIssuer(in.Issuer) {
			fields = append(fields, problem.FieldError{Field: "issuer", Code: "invalid_url"})
		}
		return in, fields
	case SSOOptional, SSORequired:
	default:
		return in, append(fields, problem.FieldError{Field: "mode", Code: "invalid"})
	}
	if in.Label == "" {
		fields = append(fields, problem.FieldError{Field: "label", Code: "required"})
	}
	if !s.validIssuer(in.Issuer) {
		fields = append(fields, problem.FieldError{Field: "issuer", Code: "invalid_url"})
	}
	if in.ClientID == "" {
		fields = append(fields, problem.FieldError{Field: "client_id", Code: "required"})
	}
	if in.ClientSecret == nil && !haveSecret {
		fields = append(fields, problem.FieldError{Field: "client_secret", Code: "required"})
	}
	if len(in.AllowedDomains) == 0 {
		fields = append(fields, problem.FieldError{Field: "allowed_domains", Code: "required"})
	}
	return in, fields
}

func (s *Service) validIssuer(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return false
	}
	return u.Scheme == "https" || (u.Scheme == "http" && s.sso != nil && s.sso.allowPrivate)
}

// UpdateSSOSettings replaces the settings. Turning sign-on on first checks
// that the issuer's discovery document can be fetched.
func (s *Service) UpdateSSOSettings(ctx context.Context, in SSOSettingsInput) (SSOSettings, error) {
	p, err := authz.MustFromContext(ctx)
	if err != nil {
		return SSOSettings{}, err
	}
	if err := s.policy.CanManageSSO(p); err != nil {
		return SSOSettings{}, err
	}
	if s.sso == nil {
		return SSOSettings{}, problem.New(http.StatusServiceUnavailable, "sso_unavailable", "Single sign-on is not available on this server")
	}

	var current *store.SsoSetting
	err = s.db.InTx(ctx, p.TenantID, func(ctx context.Context, tx pgx.Tx) error {
		row, err := store.New(tx).GetSsoSettings(ctx, p.TenantID)
		if err == nil {
			current = &row
		} else if !db.IsNoRows(err) {
			return err
		}
		return nil
	})
	if err != nil {
		return SSOSettings{}, err
	}
	in, fields := s.normalizeSSO(in, current != nil && len(current.ClientSecretEnc) > 0)
	if len(fields) > 0 {
		return SSOSettings{}, problem.Validation(fields...)
	}
	if in.Mode != SSOOff {
		// Network call: outside any transaction.
		if _, err := s.provider(ctx, in.Issuer, true); err != nil {
			slog.WarnContext(ctx, "sso: discovery failed", "issuer", in.Issuer, "err", err)
			return SSOSettings{}, problem.Validation(problem.FieldError{Field: "issuer", Code: "discovery_failed"})
		}
	}

	var out SSOSettings
	err = s.db.InTx(ctx, p.TenantID, func(ctx context.Context, tx pgx.Tx) error {
		q := store.New(tx)
		t, err := s.tenants.Get(ctx, tx, p.TenantID)
		if err != nil {
			return err
		}
		var secret []byte
		if current != nil {
			secret = current.ClientSecretEnc
		}
		secretChanged := false
		if in.ClientSecret != nil {
			secret, err = s.sso.keys.SealString(ctx, tx, *in.ClientSecret, secretAAD(p.TenantID))
			if err != nil {
				return err
			}
			secretChanged = true
		}
		row, err := q.UpsertSsoSettings(ctx, store.UpsertSsoSettingsParams{
			TenantID: p.TenantID, Mode: in.Mode, Label: in.Label, Issuer: in.Issuer, ClientID: in.ClientID,
			ClientSecretEnc: secret, AllowedDomains: in.AllowedDomains, Now: s.clock.Now(), UpdatedBy: &p.UserID,
		})
		if err != nil {
			return err
		}
		data := map[string]any{
			"mode": in.Mode, "label": in.Label, "issuer": in.Issuer, "client_id": in.ClientID,
			"allowed_domains": in.AllowedDomains, "client_secret_changed": secretChanged,
		}
		if current != nil {
			data["previous_mode"] = current.Mode
		}
		if err := s.audit.Record(ctx, tx, audit.Event{Action: "sso.settings_updated", EntityType: "tenant", EntityID: p.TenantID, Data: data}); err != nil {
			return err
		}
		out = settingsFromRow(row)
		out.RedirectURI = s.redirectURI(t.Slug)
		return nil
	})
	return out, err
}

// provider returns the issuer's OpenID provider, from a short cache unless
// fresh is set. Discovery and key fetches use the guarded HTTP client.
func (s *Service) provider(ctx context.Context, issuer string, fresh bool) (*oidc.Provider, error) {
	st := s.sso
	now := s.clock.Now()
	if !fresh {
		st.mu.Lock()
		c, ok := st.providers[issuer]
		st.mu.Unlock()
		if ok && now.Sub(c.fetched) < ssoProviderTTL {
			return c.p, nil
		}
	}
	// The provider keeps this context for fetching signing keys later, so it
	// must not be the request's context, which ends with the request. The
	// client's timeout bounds every fetch.
	p, err := oidc.NewProvider(oidc.ClientContext(context.WithoutCancel(ctx), st.client), issuer)
	if err != nil {
		return nil, err
	}
	st.mu.Lock()
	st.providers[issuer] = cachedProvider{p: p, fetched: now}
	st.mu.Unlock()
	return p, nil
}

func (s *Service) oauthConfig(p *oidc.Provider, set store.SsoSetting, secret, slug string) *oauth2.Config {
	return &oauth2.Config{
		ClientID: set.ClientID, ClientSecret: secret, Endpoint: p.Endpoint(),
		RedirectURL: s.redirectURI(slug), Scopes: []string{oidc.ScopeOpenID, "email", "profile"},
	}
}

func randomToken() (string, error) {
	var b [32]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b[:]), nil
}

func hashOf(v string) []byte {
	sum := sha256.Sum256([]byte(v))
	return sum[:]
}

// ssoTenant resolves the organisation and its enabled settings.
func (s *Service) ssoTenant(ctx context.Context, slug string) (tenant.Tenant, store.SsoSetting, error) {
	if s.sso == nil {
		return tenant.Tenant{}, store.SsoSetting{}, ssoErr(SSOErrDisabled, "sso not enabled on this server")
	}
	id, err := s.tenants.ResolveSlug(ctx, strings.ToLower(strings.TrimSpace(slug)))
	if err != nil {
		return tenant.Tenant{}, store.SsoSetting{}, ssoErr(SSOErrDisabled, "unknown organisation")
	}
	var t tenant.Tenant
	var set store.SsoSetting
	err = s.db.InTx(ctx, id, func(ctx context.Context, tx pgx.Tx) error {
		var err error
		if t, err = s.tenants.Get(ctx, tx, id); err != nil {
			return err
		}
		set, err = store.New(tx).GetSsoSettings(ctx, id)
		return err
	})
	if db.IsNoRows(err) || (err == nil && set.Mode == SSOOff) {
		return t, set, ssoErr(SSOErrDisabled, "sso is off")
	}
	return t, set, err
}

// SSOStart is where to send the browser and the browser-binding secret to set
// as a cookie.
type SSOStart struct {
	RedirectURL, Browser, Slug string
}

// StartSSO begins a sign-in. On failure, the slug in the result (when known)
// names the sign-in page to return to.
func (s *Service) StartSSO(ctx context.Context, slug string) (SSOStart, error) {
	t, set, err := s.ssoTenant(ctx, slug)
	if err != nil {
		return SSOStart{Slug: t.Slug}, err
	}
	prov, err := s.provider(ctx, set.Issuer, false)
	if err != nil {
		return SSOStart{Slug: t.Slug}, ssoErr(SSOErrFailed, "discovery: "+err.Error())
	}
	state, err1 := randomToken()
	nonce, err2 := randomToken()
	browser, err3 := randomToken()
	if err := errors.Join(err1, err2, err3); err != nil {
		return SSOStart{Slug: t.Slug}, err
	}
	verifier := oauth2.GenerateVerifier()
	now := s.clock.Now()
	err = s.db.InTx(ctx, t.ID, func(ctx context.Context, tx pgx.Tx) error {
		q := store.New(tx)
		if err := q.DeleteExpiredSsoLogins(ctx, now); err != nil {
			return err
		}
		return q.CreateSsoLogin(ctx, store.CreateSsoLoginParams{
			ID: ids.New(), TenantID: t.ID, StateHash: hashOf(state), BrowserHash: hashOf(browser),
			Nonce: nonce, CodeVerifier: verifier, CreatedAt: now, ExpiresAt: now.Add(ssoLoginTTL),
		})
	})
	if err != nil {
		return SSOStart{Slug: t.Slug}, err
	}
	// The secret isn't needed to build the authorization URL.
	authURL := s.oauthConfig(prov, set, "", t.Slug).AuthCodeURL(state, oidc.Nonce(nonce), oauth2.S256ChallengeOption(verifier))
	return SSOStart{RedirectURL: authURL, Browser: browser, Slug: t.Slug}, nil
}

// SSOCallbackParams are what the provider sends back, plus the browser cookie.
type SSOCallbackParams struct {
	Slug, Code, State, Error, Browser string
}

// SSOCallback finishes the provider leg and returns the one-time code for the
// web app, and the organisation's slug for error redirects.
func (s *Service) SSOCallback(ctx context.Context, p SSOCallbackParams) (code, slug string, err error) {
	t, set, err := s.ssoTenant(ctx, p.Slug)
	if err != nil {
		return "", t.Slug, err
	}
	login, err := s.checkState(ctx, t.ID, p.State, p.Browser)
	if err != nil {
		return "", t.Slug, err
	}
	fail := func(reason, detail string) (string, string, error) {
		s.failSSOLogin(ctx, t.ID, login.ID, reason, detail)
		return "", t.Slug, ssoErr(reason, detail)
	}
	if p.Error != "" {
		if p.Error == "access_denied" {
			return fail(SSOErrCancelled, "provider: access_denied")
		}
		return fail(SSOErrFailed, "provider: "+p.Error)
	}
	if p.Code == "" {
		return fail(SSOErrFailed, "no code")
	}

	claims, err := s.verifyCode(ctx, t, set, login, p.Code)
	if err != nil {
		var se *SSOError
		if errors.As(err, &se) {
			return fail(se.Reason, se.Detail)
		}
		return fail(SSOErrFailed, err.Error())
	}
	if domain := claims.Email[strings.LastIndexByte(claims.Email, '@')+1:]; !slices.Contains(set.AllowedDomains, domain) {
		return fail(SSOErrNoAccount, "email domain not allowed: "+domain)
	}

	webCode, err := newRefreshToken(t.ID)
	if err != nil {
		return "", t.Slug, err
	}
	var reason, detail string
	err = s.db.InTx(ctx, t.ID, func(ctx context.Context, tx pgx.Tx) error {
		q := store.New(tx)
		row, err := q.GetSsoLoginByStateForUpdate(ctx, hashOf(p.State))
		if err != nil {
			return err
		}
		if row.UserID != nil || row.UsedAt != nil {
			reason, detail = SSOErrFailed, "sign-in already used"
			return nil
		}
		user, r, d, err := s.matchSSOUser(ctx, tx, q, t.ID, set.Issuer, claims)
		if err != nil || r != "" {
			reason, detail = r, d
			return err
		}
		now := s.clock.Now()
		expires := now.Add(ssoCodeTTL)
		return q.CompleteSsoLogin(ctx, store.CompleteSsoLoginParams{ID: row.ID, UserID: &user, CodeHash: webCode.hash(), CodeExpiresAt: &expires})
	})
	if err != nil {
		return "", t.Slug, err
	}
	if reason != "" {
		return fail(reason, detail)
	}
	return webCode.Raw, t.Slug, nil
}

// checkState finds the sign-in for state and checks it belongs to this
// browser, hasn't expired and hasn't been used.
func (s *Service) checkState(ctx context.Context, tenantID uuid.UUID, state, browser string) (store.SsoLogin, error) {
	if state == "" || browser == "" {
		return store.SsoLogin{}, ssoErr(SSOErrFailed, "missing state or browser cookie")
	}
	var row store.SsoLogin
	err := s.db.InTx(ctx, tenantID, func(ctx context.Context, tx pgx.Tx) error {
		var err error
		row, err = store.New(tx).GetSsoLoginByStateForUpdate(ctx, hashOf(state))
		return err
	})
	if db.IsNoRows(err) {
		return store.SsoLogin{}, ssoErr(SSOErrFailed, "unknown state")
	}
	if err != nil {
		return store.SsoLogin{}, err
	}
	switch {
	case subtle.ConstantTimeCompare(row.BrowserHash, hashOf(browser)) != 1:
		return store.SsoLogin{}, ssoErr(SSOErrFailed, "browser cookie does not match")
	case !s.clock.Now().Before(row.ExpiresAt):
		return store.SsoLogin{}, ssoErr(SSOErrFailed, "sign-in expired")
	case row.UserID != nil || row.UsedAt != nil:
		return store.SsoLogin{}, ssoErr(SSOErrFailed, "sign-in already used")
	}
	return row, nil
}

type ssoClaims struct {
	Subject, Email string
}

// verifyCode exchanges the code (with the PKCE verifier) and verifies the ID
// token's signature, issuer, audience, expiry and nonce.
func (s *Service) verifyCode(ctx context.Context, t tenant.Tenant, set store.SsoSetting, login store.SsoLogin, code string) (ssoClaims, error) {
	var secret string
	err := s.db.InTx(ctx, t.ID, func(ctx context.Context, tx pgx.Tx) error {
		var err error
		secret, err = s.sso.keys.OpenString(ctx, tx, set.ClientSecretEnc, secretAAD(t.ID))
		return err
	})
	if err != nil {
		return ssoClaims{}, fmt.Errorf("open client secret: %w", err)
	}
	prov, err := s.provider(ctx, set.Issuer, false)
	if err != nil {
		return ssoClaims{}, fmt.Errorf("discovery: %w", err)
	}
	hctx, cancel := context.WithTimeout(context.WithValue(ctx, oauth2.HTTPClient, s.sso.client), ssoHTTPTimeout)
	defer cancel()
	tok, err := s.oauthConfig(prov, set, secret, t.Slug).Exchange(hctx, code, oauth2.VerifierOption(login.CodeVerifier))
	if err != nil {
		return ssoClaims{}, fmt.Errorf("token exchange: %w", err)
	}
	raw, _ := tok.Extra("id_token").(string)
	if raw == "" {
		return ssoClaims{}, errors.New("no id_token in token response")
	}
	idt, err := prov.Verifier(&oidc.Config{ClientID: set.ClientID, Now: s.clock.Now}).Verify(hctx, raw)
	if err != nil {
		return ssoClaims{}, fmt.Errorf("id token: %w", err)
	}
	if subtle.ConstantTimeCompare([]byte(idt.Nonce), []byte(login.Nonce)) != 1 {
		return ssoClaims{}, errors.New("id token nonce does not match")
	}
	var c struct {
		Email         string          `json:"email"`
		EmailVerified json.RawMessage `json:"email_verified"`
	}
	if err := idt.Claims(&c); err != nil {
		return ssoClaims{}, fmt.Errorf("id token claims: %w", err)
	}
	email := strings.ToLower(strings.TrimSpace(c.Email))
	if _, bad := normalizeEmail(email, "email"); bad != nil {
		return ssoClaims{}, ssoErr(SSOErrNoAccount, "id token has no usable email claim")
	}
	// Absent means the provider doesn't say (Microsoft Entra); the allowed
	// domains then decide. An explicit false is always refused.
	if v := strings.Trim(string(c.EmailVerified), `"`); v == "false" {
		return ssoClaims{}, ssoErr(SSOErrNoAccount, "email not verified by the provider")
	}
	if idt.Subject == "" || len(idt.Subject) > 255 {
		return ssoClaims{}, errors.New("id token has no usable subject")
	}
	return ssoClaims{Subject: idt.Subject, Email: email}, nil
}

// matchSSOUser finds the account: by provider subject if linked before,
// otherwise by email, linking the subject. A non-empty reason refuses.
func (s *Service) matchSSOUser(ctx context.Context, tx pgx.Tx, q *store.Queries, tenantID uuid.UUID, issuer string, c ssoClaims) (userID uuid.UUID, reason, detail string, err error) {
	now := s.clock.Now()
	ident, err := q.GetIdentity(ctx, store.GetIdentityParams{Issuer: issuer, Subject: c.Subject})
	var user store.User
	switch {
	case err == nil:
		if user, err = q.GetUser(ctx, ident.UserID); err != nil {
			return uuid.Nil, "", "", err
		}
		if err := q.TouchIdentity(ctx, store.TouchIdentityParams{ID: ident.ID, Now: now}); err != nil {
			return uuid.Nil, "", "", err
		}
	case db.IsNoRows(err):
		user, err = q.GetUserByEmail(ctx, c.Email)
		if db.IsNoRows(err) {
			return uuid.Nil, SSOErrNoAccount, "no account for " + c.Email, nil
		}
		if err != nil {
			return uuid.Nil, "", "", err
		}
		// Someone else's provider account already claimed this person.
		if _, err := q.GetUserIdentityForIssuer(ctx, store.GetUserIdentityForIssuerParams{UserID: user.ID, Issuer: issuer}); err == nil {
			return uuid.Nil, SSOErrNoAccount, "account already linked to another provider subject", nil
		} else if !db.IsNoRows(err) {
			return uuid.Nil, "", "", err
		}
		if err := q.CreateIdentity(ctx, store.CreateIdentityParams{ID: ids.New(), TenantID: tenantID, UserID: user.ID, Issuer: issuer, Subject: c.Subject, Now: now}); err != nil {
			return uuid.Nil, "", "", err
		}
		if err := s.audit.Record(ctx, tx, audit.Event{Action: "auth.sso_linked", EntityType: "user", EntityID: user.ID, ActorID: &user.ID,
			Data: map[string]any{"issuer": issuer}}); err != nil {
			return uuid.Nil, "", "", err
		}
	default:
		return uuid.Nil, "", "", err
	}
	if user.Status != "active" {
		return uuid.Nil, SSOErrNoAccount, "account disabled", nil
	}
	roles, err := s.roles(ctx, q, user.ID)
	if err != nil {
		return uuid.Nil, "", "", err
	}
	if len(roles) == 0 {
		return uuid.Nil, SSOErrNoAccount, "account has no roles", nil
	}
	return user.ID, "", "", nil
}

// failSSOLogin closes a sign-in so it can't be retried, and records why, so
// admins can see why someone couldn't get in. Best effort.
func (s *Service) failSSOLogin(ctx context.Context, tenantID, loginID uuid.UUID, reason, detail string) {
	slog.WarnContext(ctx, "sso: sign-in refused", "tenant", tenantID, "reason", reason, "detail", detail)
	err := s.db.InTx(ctx, tenantID, func(ctx context.Context, tx pgx.Tx) error {
		now := s.clock.Now()
		if err := store.New(tx).FailSsoLogin(ctx, store.FailSsoLoginParams{ID: loginID, UsedAt: &now}); err != nil {
			return err
		}
		return s.audit.Record(ctx, tx, audit.Event{Action: "auth.sso_refused", EntityType: "tenant", EntityID: tenantID,
			Data: map[string]any{"reason": reason, "detail": detail}})
	})
	if err != nil {
		slog.ErrorContext(ctx, "sso: record refused sign-in", "err", err)
	}
}

// ExchangeSSOCode turns the one-time code into a session. browser must be the
// cookie set when the sign-in started.
func (s *Service) ExchangeSSOCode(ctx context.Context, code, browser string) (TokenPair, error) {
	rt, ok := parseRefreshToken(code)
	if !ok || browser == "" || s.sso == nil {
		return TokenPair{}, ErrInvalidSSOCode
	}
	var pair TokenPair
	err := s.db.InTx(ctx, rt.TenantID, func(ctx context.Context, tx pgx.Tx) error {
		q := store.New(tx)
		row, err := q.GetSsoLoginByCodeForUpdate(ctx, rt.hash())
		if db.IsNoRows(err) {
			return ErrInvalidSSOCode
		}
		if err != nil {
			return err
		}
		now := s.clock.Now()
		if row.UserID == nil || row.UsedAt != nil || row.CodeExpiresAt == nil || !now.Before(*row.CodeExpiresAt) ||
			subtle.ConstantTimeCompare(row.BrowserHash, hashOf(browser)) != 1 {
			return ErrInvalidSSOCode
		}
		if err := q.FailSsoLogin(ctx, store.FailSsoLoginParams{ID: row.ID, UsedAt: &now}); err != nil {
			return err
		}
		pair, err = s.startSession(ctx, tx, rt.TenantID, *row.UserID, ids.New(), now)
		if err != nil {
			return err
		}
		return s.audit.Record(ctx, tx, audit.Event{Action: "auth.login", EntityType: "user", EntityID: *row.UserID, ActorID: row.UserID,
			Data: map[string]any{"method": "sso"}})
	})
	return pair, err
}

// ssoMode returns the organisation's mode inside tx ("off" when unset).
func ssoMode(ctx context.Context, q *store.Queries, tenantID uuid.UUID) (string, error) {
	row, err := q.GetSsoSettings(ctx, tenantID)
	if db.IsNoRows(err) {
		return SSOOff, nil
	}
	return row.Mode, err
}

// passwordBlocked reports whether the organisation requires single sign-on
// and this person must use it.
func (s *Service) passwordBlocked(ctx context.Context, q *store.Queries, tenantID, userID uuid.UUID) (bool, error) {
	mode, err := ssoMode(ctx, q, tenantID)
	if err != nil || mode != SSORequired || s.sso == nil {
		return false, err
	}
	roles, err := s.roles(ctx, q, userID)
	if err != nil {
		return false, err
	}
	return !s.policy.PasswordAllowedUnderSSO(roles), nil
}
