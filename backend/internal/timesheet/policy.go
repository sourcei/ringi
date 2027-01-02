package timesheet

import (
	"github.com/google/uuid"

	"github.com/sourcei/ringi/backend/internal/platform/authz"
	"github.com/sourcei/ringi/backend/internal/platform/problem"
)

// Policy decides access to projects and timesheets. Handlers never check
// roles.
type Policy struct{}

// IsHR reports whether the caller manages every project.
func (x Policy) IsHR(p authz.Principal) bool { return x.CanManage(p) == nil }

// CanCreateProject allows HR, managers, and anyone who leads a project.
func (x Policy) CanCreateProject(p authz.Principal, leadsAny bool) error {
	if leadsAny || p.Has(authz.RoleManager) {
		return nil
	}
	return x.CanManage(p)
}

// CanManageProject allows HR and the project's leads to change its details,
// tasks and members.
func (x Policy) CanManageProject(p authz.Principal, lead bool) error {
	if lead {
		return nil
	}
	return x.CanManage(p)
}

// CanManage allows HR and tenant admins to manage clients and every project.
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
