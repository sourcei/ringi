package timesheet

import (
	"github.com/google/uuid"

	"github.com/sourcei/ringi/backend/internal/platform/authz"
	"github.com/sourcei/ringi/backend/internal/platform/problem"
)

// Policy decides access to projects and timesheets. Handlers never check
// roles.
type Policy struct{}

// CanManage allows HR and tenant admins to manage clients, projects, tasks
// and members.
func (Policy) CanManage(p authz.Principal) error {
	return p.RequireAny(authz.RoleHRAdmin, authz.RoleTenantAdmin)
}

// CanSeeTimesheet allows the owner, their managers and HR.
func (Policy) CanSeeTimesheet(sc Scope, employeeID uuid.UUID) bool {
	return sc.Sees(employeeID)
}

// CanListTeam allows managers (their reports) and HR (everyone).
func (Policy) CanListTeam(sc Scope) error {
	if sc.All || len(sc.Reports) > 0 {
		return nil
	}
	return problem.ErrForbidden
}

// OwnsTodo allows only the to-do's owner: to-dos are private. Time logged
// from one is seen through the timesheet, under the timesheet's rules.
func (Policy) OwnsTodo(me, owner uuid.UUID) bool { return me == owner }
