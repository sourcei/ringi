package leave

import (
	"net/http"

	"github.com/google/uuid"

	"github.com/sourcei/ringi/backend/internal/platform/authz"
	"github.com/sourcei/ringi/backend/internal/platform/problem"
)

var errForbidden = problem.ErrForbidden

// Policy decides who may do what with leave. Handlers never check roles.
type Policy struct{}

func isHR(p authz.Principal) bool { return p.HasAny(authz.RoleHRAdmin, authz.RoleTenantAdmin) }

// CanManageSetup allows HR to manage leave types, policies and adjustments.
func (Policy) CanManageSetup(p authz.Principal) error {
	if isHR(p) {
		return nil
	}
	return errForbidden
}

// CanSeeBalances allows the employee, their managers and HR.
func (Policy) CanSeeBalances(sc Scope, employeeID uuid.UUID) bool { return sc.Sees(employeeID) }

// CanSeeLedger allows the employee and HR (managers see balances only).
func (Policy) CanSeeLedger(sc Scope, employeeID uuid.UUID) bool {
	return sc.All || (sc.Self != nil && *sc.Self == employeeID)
}

// CanSeeRequest allows the employee, their managers and HR.
func (Policy) CanSeeRequest(sc Scope, employeeID uuid.UUID) bool { return sc.Sees(employeeID) }

// CanSeeLeaveType decides whether a calendar viewer sees the kind of leave
// (managers and HR) or only "on leave" (colleagues).
func (Policy) CanSeeLeaveType(sc Scope, employeeID uuid.UUID) bool { return sc.Sees(employeeID) }

// CancelRight is what a caller may cancel.
type CancelRight int

// Cancel rights.
const (
	CancelNone     CancelRight = iota
	CancelOwn                  // own pending, or own approved before it starts
	CancelAnything             // HR
)

// CancelRightFor returns what the caller may cancel on an employee's leave.
func (Policy) CancelRightFor(p authz.Principal, sc Scope, employeeID uuid.UUID) CancelRight {
	switch {
	case isHR(p):
		return CancelAnything
	case sc.Self != nil && *sc.Self == employeeID:
		return CancelOwn
	}
	return CancelNone
}

// ErrOwnLedger stops HR adjusting their own leave balance.
var ErrOwnLedger = problem.New(http.StatusForbidden, "own_record", "Someone else in HR must adjust your own balance")

// CanAdjust allows HR to correct someone else's leave ledger.
func (p Policy) CanAdjust(pr authz.Principal, person Person) error {
	if err := p.CanManageSetup(pr); err != nil {
		return err
	}
	if person.UserID != nil && *person.UserID == pr.UserID {
		return ErrOwnLedger
	}
	return nil
}
