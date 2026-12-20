package employee

import (
	"net/http"

	"github.com/google/uuid"

	"github.com/sourcei/ringi/backend/internal/platform/authz"
	"github.com/sourcei/ringi/backend/internal/platform/problem"
)

// ErrForbidden is returned when the viewer may see a record but not do this.
var ErrForbidden = problem.New(http.StatusForbidden, "forbidden", "You do not have permission to do this")

// Level is how much of an employee record a viewer may see.
type Level int

// Visibility levels.
const (
	LevelNone    Level = iota
	LevelLimited       // managers viewing their reporting tree: work details only
	LevelFull          // the employee themself, HR and tenant admins
)

// Viewer is the caller resolved against the employee directory.
type Viewer struct {
	authz.Principal
	// EmployeeID is the caller's own employee record, if they have one.
	EmployeeID *uuid.UUID
	// All is true for HR and tenant admins.
	All bool
	// Reports holds the caller's direct and indirect reports (managers only).
	Reports map[uuid.UUID]bool
}

// Policy is the single place employee access rules live.
type Policy struct{}

func isHR(p authz.Principal) bool { return p.HasAny(authz.RoleHRAdmin, authz.RoleTenantAdmin) }

// IsSelf reports whether id is the viewer's own record.
func (v Viewer) IsSelf(id uuid.UUID) bool { return v.EmployeeID != nil && *v.EmployeeID == id }

// Level returns how much of employee id the viewer may see.
func (Policy) Level(v Viewer, id uuid.UUID) Level {
	switch {
	case v.All || v.IsSelf(id):
		return LevelFull
	case v.Reports[id]:
		return LevelLimited
	}
	return LevelNone
}

// CanManage allows creating and editing employee records.
func (Policy) CanManage(p authz.Principal) error {
	if isHR(p) {
		return nil
	}
	return ErrForbidden
}

// CanSetRoles allows changing logins' roles (tenant admins only).
func (Policy) CanSetRoles(p authz.Principal) error {
	if p.Has(authz.RoleTenantAdmin) {
		return nil
	}
	return ErrForbidden
}

// CanViewPersonal allows reading addresses, emergency contacts and masked
// sensitive data: the employee themself and HR.
func (Policy) CanViewPersonal(v Viewer, id uuid.UUID) bool { return v.All || v.IsSelf(id) }

// CanEditContacts allows replacing addresses and emergency contacts.
func (Policy) CanEditContacts(v Viewer, id uuid.UUID) bool { return v.All || v.IsSelf(id) }

// CanRevealSensitive allows decrypting bank details and ids: HR admins only
// (tenant admins manage the system, not payroll data).
func (Policy) CanRevealSensitive(p authz.Principal) error {
	if p.Has(authz.RoleHRAdmin) {
		return nil
	}
	return ErrForbidden
}

// CanSetSensitive allows HR to set bank details and ids directly.
func (p Policy) CanSetSensitive(pr authz.Principal) error { return p.CanRevealSensitive(pr) }

// ErrOwnRecord stops HR changing their own bank details or IDs directly; they
// ask for the change like everyone else, so someone else approves it.
var ErrOwnRecord = problem.New(http.StatusForbidden, "own_record", "Ask for a change to your own details instead")

// CanSetSensitiveFor allows HR to set someone else's bank details and IDs.
func (p Policy) CanSetSensitiveFor(v Viewer, employeeID uuid.UUID) error {
	if err := p.CanSetSensitive(v.Principal); err != nil {
		return err
	}
	if v.EmployeeID != nil && *v.EmployeeID == employeeID {
		return ErrOwnRecord
	}
	return nil
}

// CanReviewChanges allows HR to list, approve and reject change requests.
func (Policy) CanReviewChanges(p authz.Principal) error {
	if isHR(p) {
		return nil
	}
	return ErrForbidden
}
