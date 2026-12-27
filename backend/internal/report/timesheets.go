package report

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/sourcei/ringi/backend/internal/platform/authz"
	"github.com/sourcei/ringi/backend/internal/platform/civil"
	"github.com/sourcei/ringi/backend/internal/platform/problem"
)

// TimeTotals are a person's approved timesheet minutes.
type TimeTotals struct {
	Logged, Billable int64
}

// ProjectTotals are a project's approved minutes.
type ProjectTotals struct {
	ID                            uuid.UUID
	Name                          string
	Code, ClientName              *string
	Archived                      bool
	BudgetMinutes                 *int32
	Logged, Billable, TotalLogged int64
}

// Timesheets provides approved timesheet totals.
type Timesheets interface {
	ApprovedTotals(ctx context.Context, tx pgx.Tx, ids []uuid.UUID, from, to civil.Date) (map[uuid.UUID]TimeTotals, error)
	ProjectTotals(ctx context.Context, tx pgx.Tx, from, to civil.Date) ([]ProjectTotals, error)
}

// SetTimesheets wires timesheet totals.
func (s *Service) SetTimesheets(t Timesheets) { s.timesheets = t }

// CanRunOrganisationWide allows HR and tenant admins only.
func (Policy) CanRunOrganisationWide(sc Scope) error {
	if sc.All {
		return nil
	}
	return problem.ErrForbidden
}

// UtilisationRow is one person's logged, billable and attended time.
type UtilisationRow struct {
	Person Person
	TimeTotals
	AttendedMinutes int
}

// Percent is billable as a whole-number share of logged; ok is false when
// nothing was logged.
func (r UtilisationRow) Percent() (int, bool) {
	if r.Logged == 0 {
		return 0, false
	}
	return int(r.Billable * 100 / r.Logged), true
}

// Utilisation reports approved timesheet time by person over [from, to].
func (s *Service) Utilisation(ctx context.Context, f Filter, from, to civil.Date) (out []UtilisationRow, next *string, err error) {
	if to.Before(from) || from.DaysUntil(to) >= MaxRangeDays {
		return nil, nil, ErrRangeTooLong
	}
	next, err = s.scoped(ctx, f, func(ctx context.Context, tx pgx.Tx, people []Person) error {
		times, err := s.timesheets.ApprovedTotals(ctx, tx, ids(people), from, to)
		if err != nil {
			return err
		}
		att, err := s.attendance.SummariesFor(ctx, tx, ids(people), from, to)
		if err != nil {
			return err
		}
		for _, x := range people {
			out = append(out, UtilisationRow{Person: x, TimeTotals: times[x.ID], AttendedMinutes: att[x.ID].WorkedMinutes})
		}
		return nil
	})
	return out, next, err
}

// ProjectHours reports approved time per project, for HR.
func (s *Service) ProjectHours(ctx context.Context, from, to civil.Date) (out []ProjectTotals, err error) {
	if to.Before(from) || from.DaysUntil(to) >= MaxRangeDays {
		return nil, ErrRangeTooLong
	}
	p, err := authz.MustFromContext(ctx)
	if err != nil {
		return nil, err
	}
	err = s.db.InTx(ctx, p.TenantID, func(ctx context.Context, tx pgx.Tx) error {
		sc, err := s.people.Scope(ctx, tx, p)
		if err != nil {
			return err
		}
		if err := s.policy.CanRunOrganisationWide(sc); err != nil {
			return err
		}
		out, err = s.timesheets.ProjectTotals(ctx, tx, from, to)
		return err
	})
	return out, err
}
