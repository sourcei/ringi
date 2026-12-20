package app

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/sourcei/ringi/backend/internal/auth"
	"github.com/sourcei/ringi/backend/internal/employee"
	"github.com/sourcei/ringi/backend/internal/platform/authz"
)

// people adapts the employee directory and auth to the approval engine's
// People interface, so neither module imports the engine.
type people struct {
	dir  employee.Directory
	auth *auth.Service
}

func (p people) ManagerUsers(ctx context.Context, tx pgx.Tx, employeeID uuid.UUID) ([]*uuid.UUID, error) {
	chain, err := p.dir.ManagerChain(ctx, tx, employeeID)
	if err != nil {
		return nil, err
	}
	out := make([]*uuid.UUID, 0, len(chain))
	for _, m := range chain {
		out = append(out, m.UserID)
	}
	return out, nil
}

func (p people) EmployeeForUser(ctx context.Context, tx pgx.Tx, userID uuid.UUID) (uuid.UUID, bool, error) {
	e, err := p.dir.ByUser(ctx, tx, userID)
	if errors.Is(err, employee.ErrNoProfile) {
		return uuid.Nil, false, nil
	}
	return e.ID, err == nil, err
}

func (p people) UserForEmployee(ctx context.Context, tx pgx.Tx, employeeID uuid.UUID) (*uuid.UUID, error) {
	e, err := p.dir.Get(ctx, tx, employeeID)
	return e.UserID, err
}

func (p people) EmployeeName(ctx context.Context, tx pgx.Tx, employeeID uuid.UUID) (string, error) {
	e, err := p.dir.Get(ctx, tx, employeeID)
	return e.Name, err
}

func (p people) UserNames(ctx context.Context, tx pgx.Tx, userIDs []uuid.UUID) (map[uuid.UUID]string, error) {
	return p.auth.UserNames(ctx, tx, userIDs)
}

func (p people) UsersWithRole(ctx context.Context, tx pgx.Tx, role authz.Role) ([]uuid.UUID, error) {
	return p.auth.UsersWithRole(ctx, tx, role)
}
