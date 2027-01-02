package planner

import (
	"github.com/google/uuid"

	"github.com/sourcei/ringi/backend/internal/platform/problem"
)

// Policy decides what people may do on a board. Whether they can open it at
// all is decided by Projects.Access: a project's members and HR.
type Policy struct{}

// CanManageBoard allows the project's leads and HR.
func (Policy) CanManageBoard(a Access) error {
	if a.Lead {
		return nil
	}
	return problem.ErrForbidden
}

// CanDelete allows whoever created the issue, the project's leads and HR.
func (Policy) CanDelete(a Access, caller, createdBy uuid.UUID) bool {
	return a.Lead || caller == createdBy
}
