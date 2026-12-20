package org

import "github.com/sourcei/ringi/backend/internal/platform/authz"

// Policy decides access to organisation data.
type Policy struct{}

// CanRead allows every signed-in user to read the organisation structure
// (names are needed across the app).
func (Policy) CanRead(p authz.Principal) error {
	return p.RequireAny(authz.AllRoles...)
}

// CanManage allows HR and tenant admins to change it.
func (Policy) CanManage(p authz.Principal) error {
	return p.RequireAny(authz.RoleHRAdmin, authz.RoleTenantAdmin)
}
