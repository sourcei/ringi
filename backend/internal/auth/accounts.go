package auth

import (
	"context"
	"net/http"
	"slices"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/sourcei/ringi/backend/internal/audit"
	"github.com/sourcei/ringi/backend/internal/auth/store"
	"github.com/sourcei/ringi/backend/internal/platform/authz"
	"github.com/sourcei/ringi/backend/internal/platform/db"
	"github.com/sourcei/ringi/backend/internal/platform/ids"
	"github.com/sourcei/ringi/backend/internal/platform/problem"
)

// ErrEmailTaken is returned when an account with the email already exists.
var ErrEmailTaken = problem.New(http.StatusConflict, "email_taken", "An account with that email already exists")

// Account is a login and its roles, as other modules see it.
type Account struct {
	UserID uuid.UUID
	Email  string
	Status string
	Roles  []authz.Role
}

// CreateAccountParams create a login inside a caller's transaction.
type CreateAccountParams struct {
	Email, Password, FullName string
	Roles                     []authz.Role
}

// CreateAccount creates a user with roles within tx. Callers authorise.
func (s *Service) CreateAccount(ctx context.Context, tx pgx.Tx, p CreateAccountParams) (Account, error) {
	email, fields := normalizeEmail(p.Email, "email")
	if len(fields) > 0 {
		return Account{}, problem.Validation(fields...)
	}
	// No password means an invited login: the person sets one from the
	// invitation email.
	var hash *string
	if p.Password != "" {
		if err := s.policy.ValidPassword(p.Password); err != nil {
			return Account{}, err
		}
		h, err := s.hasher.Hash(p.Password)
		if err != nil {
			return Account{}, err
		}
		hash = &h
	}
	tenantID, _ := db.TenantID(ctx)
	now := s.clock.Now()
	q := store.New(tx)
	row, err := q.CreateUser(ctx, store.CreateUserParams{ID: ids.New(), TenantID: tenantID, Email: email, PasswordHash: hash, FullName: p.FullName, CreatedAt: now})
	if db.IsUniqueViolation(err, "users_tenant_id_email_key") {
		return Account{}, ErrEmailTaken
	}
	if err != nil {
		return Account{}, err
	}
	if err := s.audit.Record(ctx, tx, audit.Event{Action: "user.created", EntityType: "user", EntityID: row.ID}); err != nil {
		return Account{}, err
	}
	if len(p.Roles) == 0 {
		p.Roles = []authz.Role{authz.RoleEmployee}
	}
	if err := s.SetRoles(ctx, tx, row.ID, p.Roles); err != nil {
		return Account{}, err
	}
	return Account{UserID: row.ID, Email: row.Email, Status: accountStatus(row.Status, hash != nil), Roles: sortedRoles(p.Roles)}, nil
}

// SetRoles replaces a user's roles within tx, auditing grants and revocations.
// platform_admin is granted only from the command line (GrantPlatformAdmin):
// it can't be added here, and a user who has it keeps it.
func (s *Service) SetRoles(ctx context.Context, tx pgx.Tx, userID uuid.UUID, roles []authz.Role) error {
	q := store.New(tx)
	current, err := s.roles(ctx, q, userID)
	if err != nil {
		return err
	}
	for _, r := range roles {
		if !r.Valid() || (r == authz.RolePlatformAdmin && !slices.Contains(current, r)) {
			return problem.Validation(problem.FieldError{Field: "roles", Code: "invalid_role"})
		}
	}
	if slices.Contains(current, authz.RolePlatformAdmin) && !slices.Contains(roles, authz.RolePlatformAdmin) {
		roles = append(slices.Clone(roles), authz.RolePlatformAdmin)
	}
	tenantID, _ := db.TenantID(ctx)
	var grantedBy *uuid.UUID
	if p, ok := authz.FromContext(ctx); ok {
		grantedBy = &p.UserID
	}
	now := s.clock.Now()
	removed := false
	for _, r := range roles {
		if slices.Contains(current, r) {
			continue
		}
		if err := q.GrantRole(ctx, store.GrantRoleParams{TenantID: tenantID, UserID: userID, Role: string(r), GrantedAt: now, GrantedBy: grantedBy}); err != nil {
			return err
		}
		if err := s.audit.Record(ctx, tx, audit.Event{Action: "user.role_granted", EntityType: "user", EntityID: userID, Data: map[string]any{"role": r}}); err != nil {
			return err
		}
	}
	for _, r := range current {
		if slices.Contains(roles, r) {
			continue
		}
		if err := q.RevokeRole(ctx, store.RevokeRoleParams{UserID: userID, Role: string(r)}); err != nil {
			return err
		}
		if err := s.audit.Record(ctx, tx, audit.Event{Action: "user.role_revoked", EntityType: "user", EntityID: userID, Data: map[string]any{"role": r}}); err != nil {
			return err
		}
		removed = true
	}
	if removed {
		// Sessions carry roles; make the user sign in again with the new set.
		return s.revokeSessions(ctx, q, userID)
	}
	return nil
}

// EnsureRole grants a role if the user lacks it.
func (s *Service) EnsureRole(ctx context.Context, tx pgx.Tx, userID uuid.UUID, role authz.Role) error {
	current, err := s.roles(ctx, store.New(tx), userID)
	if err != nil {
		return err
	}
	if slices.Contains(current, role) {
		return nil
	}
	return s.SetRoles(ctx, tx, userID, append(current, role))
}

// DropRole revokes a role if the user has it.
func (s *Service) DropRole(ctx context.Context, tx pgx.Tx, userID uuid.UUID, role authz.Role) error {
	current, err := s.roles(ctx, store.New(tx), userID)
	if err != nil {
		return err
	}
	if !slices.Contains(current, role) {
		return nil
	}
	return s.SetRoles(ctx, tx, userID, slices.DeleteFunc(current, func(r authz.Role) bool { return r == role }))
}

// Accounts returns accounts by user id.
func (s *Service) Accounts(ctx context.Context, tx pgx.Tx, userIDs []uuid.UUID) (map[uuid.UUID]Account, error) {
	out := map[uuid.UUID]Account{}
	if len(userIDs) == 0 {
		return out, nil
	}
	rows, err := store.New(tx).ListAccounts(ctx, userIDs)
	if err != nil {
		return nil, err
	}
	for _, r := range rows {
		roles := make([]authz.Role, 0, len(r.Roles))
		for _, n := range r.Roles {
			roles = append(roles, authz.Role(n))
		}
		out[r.ID] = Account{UserID: r.ID, Email: r.Email, Status: accountStatus(r.Status, r.HasPassword), Roles: roles}
	}
	return out, nil
}

// UsersWithRole returns active users holding a role.
func (s *Service) UsersWithRole(ctx context.Context, tx pgx.Tx, role authz.Role) ([]uuid.UUID, error) {
	return store.New(tx).UsersWithRole(ctx, string(role))
}

func sortedRoles(r []authz.Role) []authz.Role {
	out := slices.Clone(r)
	slices.Sort(out)
	return slices.Compact(out)
}

// UserNames returns display names by user id.
func (s *Service) UserNames(ctx context.Context, tx pgx.Tx, userIDs []uuid.UUID) (map[uuid.UUID]string, error) {
	out := map[uuid.UUID]string{}
	if len(userIDs) == 0 {
		return out, nil
	}
	rows, err := store.New(tx).UserNames(ctx, userIDs)
	for _, r := range rows {
		out[r.ID] = r.FullName
	}
	return out, err
}

// Recipient returns where to email an active user and the tenant's locale.
func (s *Service) Recipient(ctx context.Context, tx pgx.Tx, userID uuid.UUID) (email, locale string, ok bool, err error) {
	u, err := store.New(tx).GetUser(ctx, userID)
	if db.IsNoRows(err) {
		return "", "", false, nil
	}
	if err != nil || u.Status != "active" {
		return "", "", false, err
	}
	t, err := s.tenants.Get(ctx, tx, u.TenantID)
	if err != nil {
		return "", "", false, err
	}
	return u.Email, t.Locale, true, nil
}

// SetActive turns a login on or off. Turning it off also ends every session,
// so a leaver is signed out everywhere at once (refresh fails, and access
// tokens run out within their short lifetime).
func (s *Service) SetActive(ctx context.Context, tx pgx.Tx, userID uuid.UUID, active bool) error {
	q := store.New(tx)
	status, action := "active", "user.enabled"
	if !active {
		status, action = "disabled", "user.disabled"
	}
	now := s.clock.Now()
	if err := q.SetUserStatus(ctx, store.SetUserStatusParams{ID: userID, Status: status, UpdatedAt: now}); err != nil {
		return err
	}
	if !active {
		if err := s.revokeSessions(ctx, q, userID); err != nil {
			return err
		}
	}
	return s.audit.Record(ctx, tx, audit.Event{Action: action, EntityType: "user", EntityID: userID})
}

func (s *Service) revokeSessions(ctx context.Context, q *store.Queries, userID uuid.UUID) error {
	now := s.clock.Now()
	_, err := q.RevokeUserSessions(ctx, store.RevokeUserSessionsParams{RevokedAt: &now, UserID: userID})
	return err
}

// accountStatus is "invited" for an active login with no password yet.
func accountStatus(status string, hasPassword bool) string {
	if status == "active" && !hasPassword {
		return "invited"
	}
	return status
}
