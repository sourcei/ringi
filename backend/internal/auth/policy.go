package auth

import (
	"github.com/sourcei/ringi/backend/internal/platform/authz"
	"github.com/sourcei/ringi/backend/internal/platform/problem"
)

// Policy decides who may do what in the auth module. Handlers call it; they
// never inspect roles themselves.
type Policy struct{}

// CanViewSession allows any authenticated principal to read their own session.
func (Policy) CanViewSession(p authz.Principal) error {
	if len(p.Roles) == 0 {
		// A user with no roles has been stripped of access.
		return errNoRoles
	}
	return nil
}

// CanManageOrganisations allows platform admins to invite organisations to
// this server. Platform admin is granted only from the command line.
func (Policy) CanManageOrganisations(p authz.Principal) error {
	return p.RequireAny(authz.RolePlatformAdmin)
}

// ValidPassword enforces the password rules for accounts created by admins
// (the API schema enforces the same bounds for self-service inputs).
func (Policy) ValidPassword(pw string) error {
	if n := len([]rune(pw)); n < 12 || n > 256 {
		return problem.Validation(problem.FieldError{Field: "password", Code: "password_length"})
	}
	return nil
}
