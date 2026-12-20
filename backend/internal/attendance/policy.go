package attendance

import (
	"github.com/google/uuid"

	"github.com/sourcei/ringi/backend/internal/platform/authz"
	"github.com/sourcei/ringi/backend/internal/platform/problem"
)

// Policy decides who may do what with attendance. Handlers never check roles.
type Policy struct{}

func isHR(p authz.Principal) bool { return p.HasAny(authz.RoleHRAdmin, authz.RoleTenantAdmin) }

// CanManageShifts allows HR to manage shift types and rosters.
func (Policy) CanManageShifts(p authz.Principal) error {
	if isHR(p) {
		return nil
	}
	return problem.ErrForbidden
}

// CanSeeAttendance allows the employee, their managers and HR.
func (Policy) CanSeeAttendance(sc Scope, employeeID uuid.UUID) bool { return sc.Sees(employeeID) }

// CanCancelRegularization allows the requester (while pending) and HR.
func (Policy) CanCancelRegularization(p authz.Principal, sc Scope, employeeID uuid.UUID) bool {
	return isHR(p) || (sc.Self != nil && *sc.Self == employeeID)
}
