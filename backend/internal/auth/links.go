package auth

import (
	"context"
	"crypto/sha256"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river"

	"github.com/sourcei/ringi/backend/internal/audit"
	"github.com/sourcei/ringi/backend/internal/auth/store"
	"github.com/sourcei/ringi/backend/internal/platform/authz"
	"github.com/sourcei/ringi/backend/internal/platform/db"
	"github.com/sourcei/ringi/backend/internal/platform/ids"
	"github.com/sourcei/ringi/backend/internal/platform/jobs"
	"github.com/sourcei/ringi/backend/internal/platform/problem"
	"github.com/sourcei/ringi/backend/internal/tenant"
)

// Link lifetimes.
const (
	OrganisationInviteTTL = 14 * 24 * time.Hour
	InviteTTL             = 7 * 24 * time.Hour
	PasswordResetTTL      = time.Hour
	// Reset emails per account per hour; more requests are ignored silently.
	maxResetEmailsPerHour = 3
)

// Link purposes.
const (
	PurposeInvite        = "invite"
	PurposePasswordReset = "password_reset"
)

var (
	// ErrInviteInvalid covers unknown, used and expired organisation invites.
	ErrInviteInvalid = problem.New(http.StatusNotFound, "invalid_invite", "This invitation is not valid. It may have been used or have expired")
	// ErrLinkInvalid covers unknown, used and expired invite or reset links.
	ErrLinkInvalid = problem.New(http.StatusNotFound, "invalid_link", "This link is not valid. It may have been used or have expired")
	// ErrAlreadyActive refuses an invite to someone who has set a password.
	ErrAlreadyActive = problem.New(http.StatusConflict, "already_active", "This person has already set a password and can sign in")
)

// Enqueuer inserts jobs transactionally.
type Enqueuer interface {
	EnqueueTx(ctx context.Context, tx pgx.Tx, args jobs.TenantJob, opts *river.InsertOpts) error
}

// SetJobs lets the service queue link emails.
func (s *Service) SetJobs(e Enqueuer) { s.jobs = e }

func orgInviteHash(raw string) []byte {
	h := sha256.Sum256([]byte(raw))
	return h[:]
}

// CreateOrganisationInvite records a one-time invitation for email to create
// an organisation and returns the raw token. It runs as the schema owner (the
// app role can't create invitations), from `api invite-organisation`.
func CreateOrganisationInvite(ctx context.Context, owner *pgxpool.Pool, email string, now time.Time) (string, error) {
	email, fields := normalizeEmail(email, "email")
	if len(fields) > 0 {
		return "", problem.Validation(fields...)
	}
	raw, err := newInviteToken()
	if err != nil {
		return "", err
	}
	_, err = store.New(owner).CreateOrganisationInvite(ctx, store.CreateOrganisationInviteParams{
		ID: ids.New(), Email: email, TokenHash: orgInviteHash(raw), CreatedAt: now, ExpiresAt: now.Add(OrganisationInviteTTL),
	})
	return raw, err
}

// OrganisationInvite is what a sign-up page may know about an invitation.
type OrganisationInvite struct {
	Email     string
	ExpiresAt time.Time
}

// LookupOrganisationInvite checks an invitation without using it.
func (s *Service) LookupOrganisationInvite(ctx context.Context, raw string) (OrganisationInvite, error) {
	var out OrganisationInvite
	err := pgx.BeginFunc(ctx, s.db.Pool, func(tx pgx.Tx) error {
		inv, err := s.validOrganisationInvite(ctx, store.New(tx), raw)
		out = OrganisationInvite{Email: inv.Email, ExpiresAt: inv.ExpiresAt}
		return err
	})
	return out, err
}

func (s *Service) validOrganisationInvite(ctx context.Context, q *store.Queries, raw string) (store.OrganisationInvite, error) {
	if raw == "" {
		return store.OrganisationInvite{}, ErrInviteInvalid
	}
	inv, err := q.GetOrganisationInviteForUpdate(ctx, orgInviteHash(raw))
	if db.IsNoRows(err) {
		return inv, ErrInviteInvalid
	}
	if err != nil {
		return inv, err
	}
	if inv.UsedAt != nil || inv.RevokedAt != nil || !s.clock.Now().Before(inv.ExpiresAt) {
		return inv, ErrInviteInvalid
	}
	return inv, nil
}

// issueLink creates a one-time link for a user and queues the email that
// carries it. Earlier unused links of the same purpose stop working.
func (s *Service) issueLink(ctx context.Context, tx pgx.Tx, userID uuid.UUID, purpose string, ttl time.Duration) error {
	if s.jobs == nil {
		return errors.New("auth: no job queue for link emails")
	}
	tenantID, ok := db.TenantID(ctx)
	if !ok {
		return db.ErrNoTenant
	}
	q := store.New(tx)
	now := s.clock.Now()
	if err := q.ExpireUserTokens(ctx, store.ExpireUserTokensParams{UsedAt: &now, UserID: userID, Purpose: purpose}); err != nil {
		return err
	}
	var by *uuid.UUID
	if p, ok := authz.FromContext(ctx); ok {
		by = &p.UserID
	}
	id := ids.New()
	if err := q.CreateAuthToken(ctx, store.CreateAuthTokenParams{
		ID: id, TenantID: tenantID, UserID: userID, Purpose: purpose, CreatedAt: now, ExpiresAt: now.Add(ttl), CreatedBy: by,
	}); err != nil {
		return err
	}
	if err := s.audit.Record(ctx, tx, audit.Event{Action: "user." + purpose + "_sent", EntityType: "user", EntityID: userID}); err != nil {
		return err
	}
	return s.jobs.EnqueueTx(ctx, tx, SendLinkArgs{TenantArgs: jobs.TenantArgs{TenantID: tenantID}, TokenID: id}, nil)
}

// Invite emails a user a link to set their first password. It is refused
// once they have one.
func (s *Service) Invite(ctx context.Context, tx pgx.Tx, userID uuid.UUID) error {
	u, err := store.New(tx).GetUser(ctx, userID)
	if err != nil {
		return err
	}
	if u.PasswordHash != nil {
		return ErrAlreadyActive
	}
	if u.Status != "active" {
		return ErrLinkInvalid
	}
	return s.issueLink(ctx, tx, userID, PurposeInvite, InviteTTL)
}

// PasswordResetParams identify the account to reset.
type PasswordResetParams struct {
	TenantSlug, Host, Email string
}

// RequestPasswordReset emails a reset link if the account exists and can sign
// in. It reports success either way, so it doesn't reveal who has an account.
func (s *Service) RequestPasswordReset(ctx context.Context, p PasswordResetParams) error {
	slug := s.resolveSlug(p.TenantSlug, p.Host)
	if slug == "" {
		return ErrTenantRequired
	}
	email := strings.ToLower(strings.TrimSpace(p.Email))
	if s.limits != nil {
		if ok, _ := s.limits.Hit(ctx, "reset:"+slug+":"+email, maxResetEmailsPerHour, time.Hour); !ok {
			return nil
		}
	}
	tenantID, err := s.tenants.ResolveSlug(ctx, slug)
	if errors.Is(err, tenant.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	return s.db.InTx(ctx, tenantID, func(ctx context.Context, tx pgx.Tx) error {
		u, err := store.New(tx).GetUserByEmail(ctx, email)
		if db.IsNoRows(err) {
			return nil
		}
		if err != nil {
			return err
		}
		// Invited people who haven't set a password ask HR to invite them again.
		if u.Status != "active" || u.PasswordHash == nil {
			return nil
		}
		// A password they can't sign in with is no help.
		if blocked, err := s.passwordBlocked(ctx, store.New(tx), tenantID, u.ID); err != nil || blocked {
			return err
		}
		return s.issueLink(ctx, tx, u.ID, PurposePasswordReset, PasswordResetTTL)
	})
}

// LinkInfo is what the set-password page shows about a link.
type LinkInfo struct {
	Purpose, Email, FullName, OrganisationName, OrganisationSlug string
}

// validLink locks and checks a link inside its tenant's transaction.
func (s *Service) validLink(ctx context.Context, q *store.Queries, rt refreshToken) (store.AuthToken, store.User, error) {
	tok, err := q.GetAuthTokenByHashForUpdate(ctx, rt.hash())
	if db.IsNoRows(err) {
		return tok, store.User{}, ErrLinkInvalid
	}
	if err != nil {
		return tok, store.User{}, err
	}
	if tok.UsedAt != nil || !s.clock.Now().Before(tok.ExpiresAt) {
		return tok, store.User{}, ErrLinkInvalid
	}
	u, err := q.GetUser(ctx, tok.UserID)
	if err != nil {
		return tok, u, err
	}
	if u.Status != "active" {
		return tok, u, ErrLinkInvalid
	}
	return tok, u, nil
}

// LookupLink checks an invite or reset link without using it.
func (s *Service) LookupLink(ctx context.Context, raw string) (LinkInfo, error) {
	rt, ok := parseRefreshToken(raw)
	if !ok {
		return LinkInfo{}, ErrLinkInvalid
	}
	var out LinkInfo
	err := s.db.InTx(ctx, rt.TenantID, func(ctx context.Context, tx pgx.Tx) error {
		tok, u, err := s.validLink(ctx, store.New(tx), rt)
		if err != nil {
			return err
		}
		t, err := s.tenants.Get(ctx, tx, rt.TenantID)
		if err != nil {
			return err
		}
		out = LinkInfo{Purpose: tok.Purpose, Email: u.Email, FullName: u.FullName, OrganisationName: t.Name, OrganisationSlug: t.Slug}
		return nil
	})
	return out, err
}

// SetPasswordWithLink sets a password from an invite or reset link and uses
// the link up. A reset also ends every session.
func (s *Service) SetPasswordWithLink(ctx context.Context, raw, password string) error {
	rt, ok := parseRefreshToken(raw)
	if !ok {
		return ErrLinkInvalid
	}
	if err := s.policy.ValidPassword(password); err != nil {
		return err
	}
	hash, err := s.hasher.Hash(password)
	if err != nil {
		return err
	}
	return s.db.InTx(ctx, rt.TenantID, func(ctx context.Context, tx pgx.Tx) error {
		q := store.New(tx)
		tok, u, err := s.validLink(ctx, q, rt)
		if err != nil {
			return err
		}
		now := s.clock.Now()
		if err := q.SetUserPassword(ctx, store.SetUserPasswordParams{ID: u.ID, PasswordHash: &hash, UpdatedAt: now}); err != nil {
			return err
		}
		if err := q.UseAuthToken(ctx, store.UseAuthTokenParams{ID: tok.ID, UsedAt: &now}); err != nil {
			return err
		}
		// Any other outstanding link for this person is now pointless.
		for _, purpose := range []string{PurposeInvite, PurposePasswordReset} {
			if err := q.ExpireUserTokens(ctx, store.ExpireUserTokensParams{UsedAt: &now, UserID: u.ID, Purpose: purpose}); err != nil {
				return err
			}
		}
		action := "user.invite_accepted"
		if tok.Purpose == PurposePasswordReset {
			action = "user.password_reset"
			if err := s.revokeSessions(ctx, q, u.ID); err != nil {
				return err
			}
		}
		return s.audit.Record(ctx, tx, audit.Event{Action: action, EntityType: "user", EntityID: u.ID, ActorID: &u.ID})
	})
}

// SendLinkArgs emails an invite or reset link. The secret is created by the
// job itself, right before sending, so it is never stored anywhere.
type SendLinkArgs struct {
	jobs.TenantArgs
	TokenID uuid.UUID `json:"token_id"`
}

// Kind implements river.JobArgs.
func (SendLinkArgs) Kind() string { return "auth.send_link" }

// LinkMailer renders and sends a link email.
type LinkMailer interface {
	SendLink(ctx context.Context, to, locale, kind string, data map[string]string, url string) error
}

// SendLinkWorker sends invite and reset emails.
type SendLinkWorker struct {
	river.WorkerDefaults[SendLinkArgs]
	DB        *db.DB
	Mailer    LinkMailer
	PublicURL string
	Tenants   Tenants
	Clock     interface{ Now() time.Time }
}

// Timeout bounds one send.
func (w *SendLinkWorker) Timeout(*river.Job[SendLinkArgs]) time.Duration { return 30 * time.Second }

// Work creates a fresh secret for the link (a retry makes a new one, so only
// the email that was actually sent works) and emails it.
func (w *SendLinkWorker) Work(ctx context.Context, job *river.Job[SendLinkArgs]) error {
	var (
		to, locale, kind string
		data             map[string]string
		link             string
	)
	err := w.DB.InContextTx(ctx, func(ctx context.Context, tx pgx.Tx) error {
		q := store.New(tx)
		tok, err := q.GetAuthToken(ctx, job.Args.TokenID)
		if db.IsNoRows(err) {
			return nil
		}
		if err != nil {
			return err
		}
		if tok.UsedAt != nil || !w.Clock.Now().Before(tok.ExpiresAt) {
			return nil // replaced or expired before it went out
		}
		u, err := q.GetUser(ctx, tok.UserID)
		if err != nil {
			return err
		}
		t, err := w.Tenants.Get(ctx, tx, tok.TenantID)
		if err != nil {
			return err
		}
		rt, err := newRefreshToken(tok.TenantID)
		if err != nil {
			return err
		}
		if err := q.SetAuthTokenHash(ctx, store.SetAuthTokenHashParams{ID: tok.ID, TokenHash: rt.hash()}); err != nil {
			return err
		}
		to, locale, kind = u.Email, t.Locale, "auth."+tok.Purpose
		data = map[string]string{"name": u.FullName, "organisation": t.Name}
		// The secret goes in the fragment, which browsers never send to servers.
		link = strings.TrimRight(w.PublicURL, "/") + "/set-password#token=" + rt.Raw
		return nil
	})
	if err != nil || to == "" {
		return err
	}
	return w.Mailer.SendLink(ctx, to, locale, kind, data, link)
}
