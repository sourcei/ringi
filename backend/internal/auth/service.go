// Package auth owns users, roles and sessions: tenant registration, login,
// rotating refresh tokens and logout.
package auth

import (
	"context"
	"errors"
	"net/http"
	"net/mail"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/sourcei/ringi/backend/internal/audit"
	"github.com/sourcei/ringi/backend/internal/auth/store"
	"github.com/sourcei/ringi/backend/internal/platform/authz"
	"github.com/sourcei/ringi/backend/internal/platform/clock"
	"github.com/sourcei/ringi/backend/internal/platform/db"
	"github.com/sourcei/ringi/backend/internal/platform/httpx"
	"github.com/sourcei/ringi/backend/internal/platform/ids"
	"github.com/sourcei/ringi/backend/internal/platform/problem"
	"github.com/sourcei/ringi/backend/internal/tenant"
)

// Errors returned by the service.
var (
	ErrInvalidCredentials  = problem.New(http.StatusUnauthorized, "invalid_credentials", "Email or password is incorrect")
	ErrInvalidRefreshToken = problem.New(http.StatusUnauthorized, "invalid_refresh_token", "Session expired; please log in again")
	ErrTenantRequired      = problem.New(http.StatusBadRequest, "tenant_required", "Specify which organisation to log in to")
	errNoRoles             = problem.New(http.StatusForbidden, "no_roles", "Your account has no access")
)

// Tenants is what auth needs from the tenant module.
type Tenants interface {
	Create(ctx context.Context, tx pgx.Tx, p tenant.CreateParams) (tenant.Tenant, error)
	Get(ctx context.Context, tx pgx.Tx, id uuid.UUID) (tenant.Tenant, error)
	ResolveSlug(ctx context.Context, slug string) (uuid.UUID, error)
}

// Auditor records audit events.
type Auditor interface {
	Record(ctx context.Context, tx pgx.Tx, e audit.Event) error
}

// User is an account within a tenant.
type User struct {
	ID        uuid.UUID
	TenantID  uuid.UUID
	Email     string
	FullName  string
	Status    string
	CreatedAt time.Time
}

// TokenPair is issued on login and refresh.
type TokenPair struct {
	AccessToken      string
	AccessExpiresIn  time.Duration
	RefreshToken     string
	RefreshExpiresIn time.Duration
}

// Options configure the service.
type Options struct {
	DefaultTenant string
	BaseDomain    string
	RefreshTTL    time.Duration
	AccessTTL     time.Duration
	// PublicURL is the web app's address, for links shown to platform admins.
	PublicURL string
}

// Service implements authentication.
type Service struct {
	db      *db.DB
	clock   clock.Clock
	hasher  *Hasher
	tokens  *Tokens
	tenants Tenants
	audit   Auditor
	policy  Policy
	opts    Options
	limits  AccountLimiter
	jobs    Enqueuer
	sso     *ssoState
}

// AccountLimiter counts failed logins per account, so password guessing
// against one person is stopped however many addresses it comes from.
type AccountLimiter interface {
	Hit(ctx context.Context, key string, limit int, window time.Duration) (bool, time.Duration)
	Count(ctx context.Context, key string) int
	Reset(ctx context.Context, key string)
}

// Failed sign-ins allowed before an account is paused. The tight limit is per
// account and client address, so one attacker can't lock a person out from a
// single address; the looser one caps guessing spread over many addresses.
const (
	MaxFailedLogins           = 10
	FailedLoginWindow         = 15 * time.Minute
	MaxFailedLoginsAnywhere   = 100
	FailedLoginWindowAnywhere = time.Hour
)

// MaxSessionAge bounds a session family however often it is refreshed, so a
// stolen or forgotten browser session can't live forever.
const MaxSessionAge = 90 * 24 * time.Hour

// ErrTooManyAttempts pauses logins for an account after repeated failures.
var ErrTooManyAttempts = problem.New(http.StatusTooManyRequests, "too_many_attempts", "Too many failed sign-in attempts; try again later")

// SetLimiter enables per-account failed-login limits.
func (s *Service) SetLimiter(l AccountLimiter) { s.limits = l }

// NewService returns an auth service.
func NewService(d *db.DB, c clock.Clock, h *Hasher, t *Tokens, tenants Tenants, a Auditor, o Options) *Service {
	return &Service{db: d, clock: c, hasher: h, tokens: t, tenants: tenants, audit: a, opts: o}
}

// RegisterParams are the inputs to Register.
type RegisterParams struct {
	TenantName    string
	TenantSlug    string
	TimeZone      string
	Locale        string
	AdminEmail    string
	AdminPassword string
	AdminFullName string
	// InviteToken is the one-time organisation invitation; AdminEmail must
	// match the address it was issued to.
	InviteToken string
	// Bootstrap skips the invitation. Only the demo seed sets it; the HTTP
	// handler never does.
	Bootstrap bool
}

var localeRe = regexp.MustCompile(`^[A-Za-z]{2,3}(-[A-Za-z0-9]{2,8})*$`)

// Register creates a tenant and its first tenant_admin user in one transaction.
func (s *Service) Register(ctx context.Context, p RegisterParams) (tenant.Tenant, User, error) {
	email, fields := normalizeEmail(p.AdminEmail, "admin.email")
	if p.TimeZone == "" {
		p.TimeZone = "UTC"
	}
	if _, err := time.LoadLocation(p.TimeZone); err != nil {
		fields = append(fields, problem.FieldError{Field: "tenant.time_zone", Code: "invalid_time_zone"})
	}
	if p.Locale == "" {
		p.Locale = "en"
	}
	if !localeRe.MatchString(p.Locale) {
		fields = append(fields, problem.FieldError{Field: "tenant.locale", Code: "invalid_locale"})
	}
	if len(fields) > 0 {
		return tenant.Tenant{}, User{}, problem.Validation(fields...)
	}
	hash, err := s.hasher.Hash(p.AdminPassword)
	if err != nil {
		return tenant.Tenant{}, User{}, err
	}

	tenantID := ids.New()
	var (
		t tenant.Tenant
		u User
	)
	err = s.db.InTx(ctx, tenantID, func(ctx context.Context, tx pgx.Tx) error {
		var invite store.OrganisationInvite
		if !p.Bootstrap {
			var err error
			invite, err = s.validOrganisationInvite(ctx, store.New(tx), p.InviteToken)
			if err != nil {
				return err
			}
			if invite.Email != email {
				return problem.Validation(problem.FieldError{Field: "admin.email", Code: "invite_email_mismatch"})
			}
		}
		var err error
		t, err = s.tenants.Create(ctx, tx, tenant.CreateParams{
			ID: tenantID, Name: strings.TrimSpace(p.TenantName), Slug: p.TenantSlug, TimeZone: p.TimeZone, Locale: p.Locale,
		})
		if err != nil {
			return err
		}
		now := s.clock.Now()
		row, err := store.New(tx).CreateUser(ctx, store.CreateUserParams{
			ID: ids.New(), TenantID: tenantID, Email: email, PasswordHash: &hash,
			FullName: strings.TrimSpace(p.AdminFullName), CreatedAt: now,
		})
		if err != nil {
			return err
		}
		u = userFromRow(row)
		if err := store.New(tx).GrantRole(ctx, store.GrantRoleParams{
			TenantID: tenantID, UserID: u.ID, Role: string(authz.RoleTenantAdmin), GrantedAt: now,
		}); err != nil {
			return err
		}
		if !p.Bootstrap {
			if err := store.New(tx).UseOrganisationInvite(ctx, store.UseOrganisationInviteParams{ID: invite.ID, UsedAt: &now, TenantID: &tenantID}); err != nil {
				return err
			}
		}
		for _, e := range []audit.Event{
			{Action: "tenant.created", EntityType: "tenant", EntityID: t.ID, ActorID: &u.ID, Data: map[string]any{"slug": t.Slug}},
			{Action: "user.created", EntityType: "user", EntityID: u.ID, ActorID: &u.ID},
			{Action: "user.role_granted", EntityType: "user", EntityID: u.ID, ActorID: &u.ID, Data: map[string]any{"role": authz.RoleTenantAdmin}},
		} {
			if err := s.audit.Record(ctx, tx, e); err != nil {
				return err
			}
		}
		return nil
	})
	return t, u, err
}

// LoginParams are the inputs to Login.
type LoginParams struct {
	TenantSlug string
	Host       string
	Email      string
	Password   string
}

// Login verifies credentials and starts a new session.
func (s *Service) Login(ctx context.Context, p LoginParams) (TokenPair, error) {
	slug := s.resolveSlug(p.TenantSlug, p.Host)
	if slug == "" {
		return TokenPair{}, ErrTenantRequired
	}
	email := strings.ToLower(strings.TrimSpace(p.Email))
	account := "loginfail:" + slug + ":" + email
	here := account + ":" + httpx.ClientIPFrom(ctx)
	if s.limits != nil && (s.limits.Count(ctx, here) >= MaxFailedLogins || s.limits.Count(ctx, account) >= MaxFailedLoginsAnywhere) {
		return TokenPair{}, ErrTooManyAttempts
	}
	pair, err := s.login(ctx, slug, email, p.Password)
	if s.limits != nil {
		switch {
		case errors.Is(err, ErrInvalidCredentials):
			s.limits.Hit(ctx, here, MaxFailedLogins, FailedLoginWindow)
			s.limits.Hit(ctx, account, MaxFailedLoginsAnywhere, FailedLoginWindowAnywhere)
		case err == nil:
			s.limits.Reset(ctx, here)
		}
	}
	return pair, err
}

func (s *Service) login(ctx context.Context, slug, email, password string) (TokenPair, error) {
	tenantID, err := s.tenants.ResolveSlug(ctx, slug)
	if errors.Is(err, tenant.ErrNotFound) {
		s.hasher.Burn(password)
		return TokenPair{}, ErrInvalidCredentials
	}
	if err != nil {
		return TokenPair{}, err
	}

	// Read the user first, verify the password outside any transaction (argon2
	// is deliberately slow), then open a second transaction for the session.
	var row store.User
	err = s.db.InTx(ctx, tenantID, func(ctx context.Context, tx pgx.Tx) error {
		var err error
		row, err = store.New(tx).GetUserByEmail(ctx, email)
		return err
	})
	if db.IsNoRows(err) {
		s.hasher.Burn(password)
		return TokenPair{}, ErrInvalidCredentials
	}
	if err != nil {
		return TokenPair{}, err
	}
	if row.PasswordHash == nil {
		s.hasher.Burn(password)
		return TokenPair{}, ErrInvalidCredentials
	}
	ok, err := s.hasher.Verify(password, *row.PasswordHash)
	if err != nil {
		return TokenPair{}, err
	}
	if !ok || row.Status != "active" {
		return TokenPair{}, ErrInvalidCredentials
	}

	var pair TokenPair
	err = s.db.InTx(ctx, tenantID, func(ctx context.Context, tx pgx.Tx) error {
		// Checked after the password, so it reveals nothing about accounts.
		if blocked, err := s.passwordBlocked(ctx, store.New(tx), tenantID, row.ID); err != nil || blocked {
			if blocked {
				return ErrSSORequired
			}
			return err
		}
		var err error
		pair, err = s.startSession(ctx, tx, tenantID, row.ID, ids.New(), s.clock.Now())
		if err != nil {
			return err
		}
		return s.audit.Record(ctx, tx, audit.Event{Action: "auth.login", EntityType: "user", EntityID: row.ID, ActorID: &row.ID})
	})
	return pair, err
}

// Refresh rotates a refresh token. Reusing an already-rotated token revokes
// the whole session family, since it indicates the token was stolen.
func (s *Service) Refresh(ctx context.Context, raw string) (TokenPair, error) {
	rt, ok := parseRefreshToken(raw)
	if !ok {
		return TokenPair{}, ErrInvalidRefreshToken
	}
	var (
		pair  TokenPair
		reuse bool
	)
	err := s.db.InTx(ctx, rt.TenantID, func(ctx context.Context, tx pgx.Tx) error {
		q := store.New(tx)
		sess, err := q.GetSessionByTokenHashForUpdate(ctx, rt.hash())
		if db.IsNoRows(err) {
			return ErrInvalidRefreshToken
		}
		if err != nil {
			return err
		}
		now := s.clock.Now()
		if sess.RevokedAt != nil || !now.Before(sess.ExpiresAt) {
			return ErrInvalidRefreshToken
		}
		if sess.RotatedAt != nil {
			// Commit the revocation, then report failure.
			reuse = true
			if _, err := q.RevokeSessionFamily(ctx, store.RevokeSessionFamilyParams{RevokedAt: &now, FamilyID: sess.FamilyID}); err != nil {
				return err
			}
			return s.audit.Record(ctx, tx, audit.Event{
				Action: "auth.refresh_token_reused", EntityType: "session", EntityID: sess.FamilyID, ActorID: &sess.UserID,
			})
		}
		user, err := q.GetUser(ctx, sess.UserID)
		if err != nil {
			return err
		}
		if user.Status != "active" {
			return ErrInvalidRefreshToken
		}
		started, err := q.FamilyStartedAt(ctx, sess.FamilyID)
		if err != nil {
			return err
		}
		if !now.Before(started.Add(MaxSessionAge)) {
			return ErrInvalidRefreshToken
		}
		if err := q.MarkSessionRotated(ctx, store.MarkSessionRotatedParams{ID: sess.ID, RotatedAt: &now}); err != nil {
			return err
		}
		pair, err = s.startSession(ctx, tx, rt.TenantID, sess.UserID, sess.FamilyID, started)
		if err != nil {
			return err
		}
		return s.audit.Record(ctx, tx, audit.Event{Action: "auth.refreshed", EntityType: "session", EntityID: sess.FamilyID, ActorID: &sess.UserID})
	})
	if err != nil {
		return TokenPair{}, err
	}
	if reuse {
		return TokenPair{}, ErrInvalidRefreshToken
	}
	return pair, nil
}

// Logout revokes the session family that owns the refresh token. Unknown or
// malformed tokens are ignored so that logout is always safe to call.
func (s *Service) Logout(ctx context.Context, raw string) error {
	rt, ok := parseRefreshToken(raw)
	if !ok {
		return nil
	}
	return s.db.InTx(ctx, rt.TenantID, func(ctx context.Context, tx pgx.Tx) error {
		q := store.New(tx)
		sess, err := q.GetSessionByTokenHashForUpdate(ctx, rt.hash())
		if db.IsNoRows(err) {
			return nil
		}
		if err != nil {
			return err
		}
		now := s.clock.Now()
		n, err := q.RevokeSessionFamily(ctx, store.RevokeSessionFamilyParams{RevokedAt: &now, FamilyID: sess.FamilyID})
		if err != nil || n == 0 {
			return err
		}
		return s.audit.Record(ctx, tx, audit.Event{Action: "auth.logout", EntityType: "session", EntityID: sess.FamilyID, ActorID: &sess.UserID})
	})
}

// Session returns the caller's user, tenant and current roles.
func (s *Service) Session(ctx context.Context, p authz.Principal) (User, tenant.Tenant, []authz.Role, error) {
	var (
		u     User
		t     tenant.Tenant
		roles []authz.Role
	)
	err := s.db.InTx(ctx, p.TenantID, func(ctx context.Context, tx pgx.Tx) error {
		q := store.New(tx)
		row, err := q.GetUser(ctx, p.UserID)
		if db.IsNoRows(err) {
			return problem.ErrUnauthorized
		}
		if err != nil {
			return err
		}
		if row.Status != "active" {
			return problem.ErrUnauthorized
		}
		u = userFromRow(row)
		if t, err = s.tenants.Get(ctx, tx, p.TenantID); err != nil {
			return err
		}
		roles, err = s.roles(ctx, q, p.UserID)
		return err
	})
	if err != nil {
		return User{}, tenant.Tenant{}, nil, err
	}
	if err := s.policy.CanViewSession(authz.Principal{UserID: u.ID, TenantID: t.ID, Roles: roles}); err != nil {
		return User{}, tenant.Tenant{}, nil, err
	}
	return u, t, roles, nil
}

// VerifyAccessToken validates a bearer token.
func (s *Service) VerifyAccessToken(token string) (authz.Principal, error) {
	return s.tokens.Verify(token, s.clock.Now())
}

// startSession issues a token pair in a session family that began at started.
func (s *Service) startSession(ctx context.Context, tx pgx.Tx, tenantID, userID, familyID uuid.UUID, started time.Time) (TokenPair, error) {
	q := store.New(tx)
	roles, err := s.roles(ctx, q, userID)
	if err != nil {
		return TokenPair{}, err
	}
	if len(roles) == 0 {
		return TokenPair{}, errNoRoles
	}
	rt, err := newRefreshToken(tenantID)
	if err != nil {
		return TokenPair{}, err
	}
	now := s.clock.Now()
	expires := now.Add(s.opts.RefreshTTL)
	if limit := started.Add(MaxSessionAge); limit.Before(expires) {
		expires = limit
	}
	if _, err := q.CreateSession(ctx, store.CreateSessionParams{
		ID: ids.New(), TenantID: tenantID, UserID: userID, FamilyID: familyID,
		TokenHash: rt.hash(), CreatedAt: now, ExpiresAt: expires,
	}); err != nil {
		return TokenPair{}, err
	}
	access, err := s.tokens.Issue(authz.Principal{UserID: userID, TenantID: tenantID, Roles: roles}, now)
	if err != nil {
		return TokenPair{}, err
	}
	return TokenPair{AccessToken: access, AccessExpiresIn: s.opts.AccessTTL, RefreshToken: rt.Raw, RefreshExpiresIn: s.opts.RefreshTTL}, nil
}

func (s *Service) roles(ctx context.Context, q *store.Queries, userID uuid.UUID) ([]authz.Role, error) {
	names, err := q.ListUserRoles(ctx, userID)
	if err != nil {
		return nil, err
	}
	roles := make([]authz.Role, 0, len(names))
	for _, n := range names {
		roles = append(roles, authz.Role(n))
	}
	return roles, nil
}

// resolveSlug picks the tenant slug: explicit value, then subdomain of the
// configured base domain, then the default tenant.
func (s *Service) resolveSlug(explicit, host string) string {
	if explicit = strings.TrimSpace(strings.ToLower(explicit)); explicit != "" {
		return explicit
	}
	if s.opts.BaseDomain != "" {
		h := strings.ToLower(host)
		if i := strings.LastIndexByte(h, ':'); i >= 0 && !strings.Contains(h[i:], "]") {
			h = h[:i]
		}
		if sub, ok := strings.CutSuffix(h, "."+s.opts.BaseDomain); ok && sub != "" && !strings.Contains(sub, ".") {
			return sub
		}
	}
	return s.opts.DefaultTenant
}

func normalizeEmail(raw, field string) (string, []problem.FieldError) {
	email := strings.ToLower(strings.TrimSpace(raw))
	addr, err := mail.ParseAddress(email)
	if err != nil || addr.Address != email {
		return "", []problem.FieldError{{Field: field, Code: "invalid_email"}}
	}
	return email, nil
}

func userFromRow(r store.User) User {
	return User{ID: r.ID, TenantID: r.TenantID, Email: r.Email, FullName: r.FullName, Status: r.Status, CreatedAt: r.CreatedAt}
}

// SignInOrganisation is the organisation a sign-in page is for.
type SignInOrganisation struct {
	Slug, Name string
	// Implied is true when the address or the server default chose it.
	Implied bool
	// SSO is set when the organisation offers single sign-on.
	SSO *SignInSSO
}

// ErrNoSignInOrganisation means the sign-in page must ask for the organisation.
var ErrNoSignInOrganisation = problem.New(http.StatusNotFound, "not_found", "Organisation not found")

// SignInOrganisationFor names the organisation for a sign-in page: slug if
// given, else the one implied by host or the server default.
func (s *Service) SignInOrganisationFor(ctx context.Context, slug, host string) (SignInOrganisation, error) {
	implied := strings.TrimSpace(slug) == ""
	slug = s.resolveSlug(slug, host)
	if slug == "" {
		return SignInOrganisation{}, ErrNoSignInOrganisation
	}
	id, err := s.tenants.ResolveSlug(ctx, slug)
	if err != nil {
		return SignInOrganisation{}, ErrNoSignInOrganisation
	}
	var out SignInOrganisation
	err = s.db.InTx(ctx, id, func(ctx context.Context, tx pgx.Tx) error {
		t, err := s.tenants.Get(ctx, tx, id)
		if err != nil {
			return err
		}
		out = SignInOrganisation{Slug: t.Slug, Name: t.Name, Implied: implied}
		if s.sso == nil {
			return nil
		}
		set, err := store.New(tx).GetSsoSettings(ctx, id)
		if db.IsNoRows(err) {
			return nil
		}
		if err == nil && set.Mode != SSOOff {
			out.SSO = &SignInSSO{Label: set.Label, Required: set.Mode == SSORequired}
		}
		return err
	})
	return out, err
}
