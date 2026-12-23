package tenant

import "github.com/sourcei/ringi/backend/internal/platform/authz"

// Policy decides access to organisation-wide settings.
type Policy struct{}

// CanReadAppearance allows every signed-in user: the app needs the palette.
func (Policy) CanReadAppearance(p authz.Principal) error {
	return p.RequireAny(authz.AllRoles...)
}

// CanManageAppearance allows tenant admins to change the organisation's look.
func (Policy) CanManageAppearance(p authz.Principal) error {
	return p.RequireAny(authz.RoleTenantAdmin)
}
