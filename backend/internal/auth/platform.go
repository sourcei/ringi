package auth

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/sourcei/ringi/backend/internal/audit"
	"github.com/sourcei/ringi/backend/internal/auth/store"
	"github.com/sourcei/ringi/backend/internal/platform/authz"
	"github.com/sourcei/ringi/backend/internal/platform/db"
	"github.com/sourcei/ringi/backend/internal/platform/ids"
	"github.com/sourcei/ringi/backend/internal/platform/page"
	"github.com/sourcei/ringi/backend/internal/platform/problem"
)

// ErrInviteNotFound is returned when revoking an invitation that doesn't exist
// or can no longer be revoked.
var ErrInviteNotFound = problem.New(404, "not_found", "Invitation not found or already used")

// OrganisationInviteAdmin is an invitation as platform admins see it.
type OrganisationInviteAdmin struct {
	ID        uuid.UUID
	Email     string
	Status    string // pending, used, expired, revoked
	CreatedAt time.Time
	ExpiresAt time.Time
	UsedAt    *time.Time
	RevokedAt *time.Time
}

func (s *Service) inviteAdmin(r store.OrganisationInvite) OrganisationInviteAdmin {
	status := "pending"
	switch {
	case r.UsedAt != nil:
		status = "used"
	case r.RevokedAt != nil:
		status = "revoked"
	case !s.clock.Now().Before(r.ExpiresAt):
		status = "expired"
	}
	return OrganisationInviteAdmin{ID: r.ID, Email: r.Email, Status: status, CreatedAt: r.CreatedAt, ExpiresAt: r.ExpiresAt, UsedAt: r.UsedAt, RevokedAt: r.RevokedAt}
}

// RegisterLink is the sign-up address for a raw invitation token.
func (s *Service) RegisterLink(raw string) string {
	return s.opts.PublicURL + "/register#invite=" + raw
}

// platform runs fn for a platform admin, in a transaction scoped to the
// admin's own tenant so the audit event lands there.
func (s *Service) platform(ctx context.Context, fn func(ctx context.Context, tx pgx.Tx, p authz.Principal) error) error {
	p, ok := authz.FromContext(ctx)
	if !ok {
		return problem.ErrUnauthorized
	}
	if err := s.policy.CanManageOrganisations(p); err != nil {
		return err
	}
	return s.db.InTx(ctx, p.TenantID, func(ctx context.Context, tx pgx.Tx) error { return fn(ctx, tx, p) })
}

// InviteOrganisation creates an invitation from the web app and returns it
// with the raw token, which is shown once and never stored.
func (s *Service) InviteOrganisation(ctx context.Context, email string) (OrganisationInviteAdmin, string, error) {
	email, fields := normalizeEmail(email, "email")
	if len(fields) > 0 {
		return OrganisationInviteAdmin{}, "", problem.Validation(fields...)
	}
	var out OrganisationInviteAdmin
	var raw string
	err := s.platform(ctx, func(ctx context.Context, tx pgx.Tx, p authz.Principal) error {
		var err error
		raw, err = newInviteToken()
		if err != nil {
			return err
		}
		now := s.clock.Now()
		row, err := store.New(tx).CreateOrganisationInvite(ctx, store.CreateOrganisationInviteParams{
			ID: ids.New(), Email: email, TokenHash: orgInviteHash(raw), CreatedAt: now, ExpiresAt: now.Add(OrganisationInviteTTL), CreatedBy: &p.UserID,
		})
		if err != nil {
			return err
		}
		out = s.inviteAdmin(row)
		return s.audit.Record(ctx, tx, audit.Event{Action: "platform.organisation_invited", EntityType: "organisation_invite", EntityID: row.ID})
	})
	return out, raw, err
}

// OrganisationInvites lists invitations, newest first.
func (s *Service) OrganisationInvites(ctx context.Context, pg page.Request) (out []OrganisationInviteAdmin, next *string, err error) {
	err = s.platform(ctx, func(ctx context.Context, tx pgx.Tx, _ authz.Principal) error {
		params := store.ListOrganisationInvitesParams{RowLimit: pg.Fetch()}
		if key, id := pg.AfterKey(); id != nil {
			at, err := time.Parse(time.RFC3339Nano, key)
			if err != nil {
				return page.ErrBadCursor
			}
			params.AfterAt, params.AfterID = &at, id
		}
		rows, err := store.New(tx).ListOrganisationInvites(ctx, params)
		if err != nil {
			return err
		}
		rows, next = page.Trim(pg, rows, func(r store.OrganisationInvite) (string, uuid.UUID) {
			return r.CreatedAt.UTC().Format(time.RFC3339Nano), r.ID
		})
		for _, r := range rows {
			out = append(out, s.inviteAdmin(r))
		}
		return nil
	})
	return out, next, err
}

// RevokeOrganisationInvite stops an unused invitation from working.
func (s *Service) RevokeOrganisationInvite(ctx context.Context, id uuid.UUID) (OrganisationInviteAdmin, error) {
	var out OrganisationInviteAdmin
	err := s.platform(ctx, func(ctx context.Context, tx pgx.Tx, _ authz.Principal) error {
		now := s.clock.Now()
		row, err := store.New(tx).RevokeOrganisationInvite(ctx, store.RevokeOrganisationInviteParams{ID: id, RevokedAt: &now})
		if db.IsNoRows(err) {
			return ErrInviteNotFound
		}
		if err != nil {
			return err
		}
		out = s.inviteAdmin(row)
		return s.audit.Record(ctx, tx, audit.Event{Action: "platform.organisation_invite_revoked", EntityType: "organisation_invite", EntityID: id})
	})
	return out, err
}

func newInviteToken() (string, error) {
	var b [32]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b[:]), nil
}

// GrantPlatformAdmin gives an existing user the platform_admin role. It runs
// as the schema owner from `api grant-platform-admin`; nothing in the API can
// grant it.
func GrantPlatformAdmin(ctx context.Context, owner *pgxpool.Pool, tenantSlug, email string, now time.Time) error {
	email, fields := normalizeEmail(email, "email")
	if len(fields) > 0 {
		return problem.Validation(fields...)
	}
	tag, err := owner.Exec(ctx, `
		INSERT INTO user_roles (tenant_id, user_id, role, granted_at)
		SELECT u.tenant_id, u.id, 'platform_admin', $3
		FROM users u JOIN tenants t ON t.id = u.tenant_id
		WHERE t.slug = $1 AND u.email = $2
		ON CONFLICT DO NOTHING`, tenantSlug, email, now)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		var exists bool
		if err := owner.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM users u JOIN tenants t ON t.id = u.tenant_id WHERE t.slug = $1 AND u.email = $2)`, tenantSlug, email).Scan(&exists); err != nil {
			return err
		}
		if !exists {
			return errors.New("no such user in that organisation")
		}
	}
	return nil
}
