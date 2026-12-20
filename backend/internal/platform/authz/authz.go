// Package authz holds the authenticated principal and shared role helpers.
//
// Each module keeps its own policy (policy.go) built on these helpers; HTTP
// handlers never check roles inline.
package authz

import (
	"context"
	"slices"

	"github.com/google/uuid"

	"github.com/sourcei/ringi/backend/internal/platform/problem"
)

// Role is a tenant role.
type Role string

// Roles.
const (
	RoleEmployee      Role = "employee"
	RoleManager       Role = "manager"
	RoleHRAdmin       Role = "hr_admin"
	RoleTenantAdmin   Role = "tenant_admin"
	RolePlatformAdmin Role = "platform_admin"
)

// AllRoles lists every valid role.
var AllRoles = []Role{RoleEmployee, RoleManager, RoleHRAdmin, RoleTenantAdmin, RolePlatformAdmin}

// Valid reports whether r is a known role.
func (r Role) Valid() bool { return slices.Contains(AllRoles, r) }

// Principal is the authenticated caller.
type Principal struct {
	UserID   uuid.UUID
	TenantID uuid.UUID
	Roles    []Role
}

// Has reports whether the principal holds role r.
func (p Principal) Has(r Role) bool { return slices.Contains(p.Roles, r) }

// HasAny reports whether the principal holds any of roles.
func (p Principal) HasAny(roles ...Role) bool {
	return slices.ContainsFunc(roles, p.Has)
}

// RequireAny returns ErrForbidden unless the principal holds one of roles.
func (p Principal) RequireAny(roles ...Role) error {
	if p.HasAny(roles...) {
		return nil
	}
	return problem.ErrForbidden
}

type principalKey struct{}

// WithPrincipal stores p in ctx.
func WithPrincipal(ctx context.Context, p Principal) context.Context {
	return context.WithValue(ctx, principalKey{}, p)
}

// FromContext returns the principal, if the request is authenticated.
func FromContext(ctx context.Context) (Principal, bool) {
	p, ok := ctx.Value(principalKey{}).(Principal)
	return p, ok
}

// MustFromContext returns the principal or ErrUnauthorized.
func MustFromContext(ctx context.Context) (Principal, error) {
	p, ok := FromContext(ctx)
	if !ok {
		return Principal{}, problem.ErrUnauthorized
	}
	return p, nil
}

type systemKey struct{}

// AsSystem marks ctx as background work done by the system rather than a user
// (used for audit attribution in jobs).
func AsSystem(ctx context.Context) context.Context { return context.WithValue(ctx, systemKey{}, true) }

// IsSystem reports whether ctx was marked with AsSystem.
func IsSystem(ctx context.Context) bool {
	v, _ := ctx.Value(systemKey{}).(bool)
	return v
}
