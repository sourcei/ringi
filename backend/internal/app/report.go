package app

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/sourcei/ringi/backend/internal/attendance"
	"github.com/sourcei/ringi/backend/internal/employee"
	"github.com/sourcei/ringi/backend/internal/leave"
	"github.com/sourcei/ringi/backend/internal/org"
	"github.com/sourcei/ringi/backend/internal/platform/authz"
	"github.com/sourcei/ringi/backend/internal/platform/civil"
	"github.com/sourcei/ringi/backend/internal/report"
)

// reportPeople adapts the employee directory and org catalog to report.People.
type reportPeople struct {
	dir employee.Directory
	org *org.Service
}

func (r reportPeople) Scope(ctx context.Context, tx pgx.Tx, p authz.Principal) (report.Scope, error) {
	v, err := r.dir.Viewer(ctx, tx, p)
	return report.Scope{All: v.All, Reports: v.Reports}, err
}

func (r reportPeople) Active(ctx context.Context, tx pgx.Tx) ([]report.Person, error) {
	ps, err := r.dir.Active(ctx, tx)
	if err != nil {
		return nil, err
	}
	cat, err := r.org.Catalog(ctx, tx)
	if err != nil {
		return nil, err
	}
	out := make([]report.Person, 0, len(ps))
	for _, p := range ps {
		x := report.Person{ID: p.ID, Code: p.Code, Name: p.Name, DepartmentID: p.DeptID}
		if p.DeptID != nil {
			x.DepartmentName = cat.Departments[*p.DeptID].Name
		}
		out = append(out, x)
	}
	return out, nil
}

// reportLeave adapts leave to report.Leave.
type reportLeave struct{ leave *leave.Service }

func (r reportLeave) Today(ctx context.Context, tx pgx.Tx) (civil.Date, error) {
	return r.leave.Today(ctx, tx)
}

func (r reportLeave) BalancesFor(ctx context.Context, tx pgx.Tx, ids []uuid.UUID, asOf civil.Date) (map[uuid.UUID][]report.Balance, error) {
	m, err := r.leave.BalancesFor(ctx, tx, ids, asOf)
	out := make(map[uuid.UUID][]report.Balance, len(m))
	for id, bs := range m {
		for _, b := range bs {
			out[id] = append(out[id], report.Balance{TypeCode: b.TypeCode, TypeName: b.TypeName, Balance: b.Balance.Balance,
				AccruedThisYear: b.AccruedThisYear, TakenThisYear: b.TakenThisYear, Pending: b.Pending, Avail: b.Available})
		}
	}
	return out, err
}

// reportAttendance adapts attendance to report.Attendance.
type reportAttendance struct{ att *attendance.Service }

func (r reportAttendance) SummariesFor(ctx context.Context, tx pgx.Tx, ids []uuid.UUID, from, to civil.Date) (map[uuid.UUID]report.Totals, error) {
	m, err := r.att.SummariesFor(ctx, tx, ids, from, to)
	out := make(map[uuid.UUID]report.Totals, len(m))
	for id, s := range m {
		c := s.Counts
		out[id] = report.Totals{Present: c[attendance.StatusPresent], Late: c[attendance.StatusLate], HalfDay: c[attendance.StatusHalfDay],
			Absent: c[attendance.StatusAbsent], OnLeave: c[attendance.StatusOnLeave], Holiday: c[attendance.StatusHoliday],
			WeeklyOff: c[attendance.StatusWeeklyOff], WorkedMinutes: s.WorkedMinutes}
	}
	return out, err
}
