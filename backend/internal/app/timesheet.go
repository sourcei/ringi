package app

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/sourcei/ringi/backend/internal/attendance"
	"github.com/sourcei/ringi/backend/internal/employee"
	"github.com/sourcei/ringi/backend/internal/org"
	"github.com/sourcei/ringi/backend/internal/platform/authz"
	"github.com/sourcei/ringi/backend/internal/platform/civil"
	"github.com/sourcei/ringi/backend/internal/report"
	"github.com/sourcei/ringi/backend/internal/timesheet"
)

// timesheetPeople adapts the employee directory to timesheet.People.
type timesheetPeople struct {
	dir     employee.Directory
	org     *org.Service
	tenants tenantClock
}

func toTimesheetPerson(p employee.Person) timesheet.Person {
	return timesheet.Person{ID: p.ID, Code: p.Code, Name: p.Name, JoinedOn: p.JoinedOn, LeftOn: p.LeftOn, Active: p.Status == "active"}
}

func (t timesheetPeople) Scope(ctx context.Context, tx pgx.Tx, p authz.Principal) (timesheet.Scope, error) {
	v, err := t.dir.Viewer(ctx, tx, p)
	return timesheet.Scope{All: v.All, Self: v.EmployeeID, Reports: v.Reports}, err
}

func (t timesheetPeople) People(ctx context.Context, tx pgx.Tx, ids []uuid.UUID) (map[uuid.UUID]timesheet.Person, error) {
	m, err := t.dir.ByIDs(ctx, tx, ids)
	out := make(map[uuid.UUID]timesheet.Person, len(m))
	for id, p := range m {
		out[id] = toTimesheetPerson(p)
	}
	return out, err
}

func (t timesheetPeople) Active(ctx context.Context, tx pgx.Tx) ([]timesheet.Person, error) {
	ps, err := t.dir.Active(ctx, tx)
	out := make([]timesheet.Person, 0, len(ps))
	for _, p := range ps {
		out = append(out, toTimesheetPerson(p))
	}
	return out, err
}

// Location is the employee's branch time zone, else the organisation's.
func (t timesheetPeople) Location(ctx context.Context, tx pgx.Tx, employeeID uuid.UUID) (*time.Location, error) {
	p, err := t.dir.Get(ctx, tx, employeeID)
	if err != nil {
		return nil, err
	}
	if p.BranchID != nil {
		b, err := t.org.Branch(ctx, tx, *p.BranchID)
		if err != nil {
			return nil, err
		}
		if loc, err := time.LoadLocation(b.TimeZone); err == nil {
			return loc, nil
		}
	}
	return t.tenants.Location(ctx, tx)
}

// timesheetAttendance adapts attendance to timesheet.Attendance.
type timesheetAttendance struct{ att *attendance.Service }

func (a timesheetAttendance) Days(ctx context.Context, tx pgx.Tx, ids []uuid.UUID, from, to civil.Date) (map[uuid.UUID][]timesheet.AttendanceDay, error) {
	m, err := a.att.DaysFor(ctx, tx, ids, from, to)
	out := make(map[uuid.UUID][]timesheet.AttendanceDay, len(m))
	for id, days := range m {
		for _, d := range days {
			out[id] = append(out[id], timesheet.AttendanceDay{Date: d.Row.WorkDate, Status: d.Row.Status, WorkedMinutes: int(d.Row.WorkedMinutes),
				HolidayName: d.Row.HolidayName})
		}
	}
	return out, err
}

// reportTimesheets adapts timesheets to report.Timesheets.
type reportTimesheets struct{ ts *timesheet.Service }

func (r reportTimesheets) ApprovedTotals(ctx context.Context, tx pgx.Tx, ids []uuid.UUID, from, to civil.Date) (map[uuid.UUID]report.TimeTotals, error) {
	m, err := r.ts.ApprovedTotals(ctx, tx, ids, from, to)
	out := make(map[uuid.UUID]report.TimeTotals, len(m))
	for id, t := range m {
		out[id] = report.TimeTotals{Logged: t.Logged, Billable: t.Billable}
	}
	return out, err
}

func (r reportTimesheets) ProjectTotals(ctx context.Context, tx pgx.Tx, from, to civil.Date) ([]report.ProjectTotals, error) {
	rows, err := r.ts.ProjectTotals(ctx, tx, from, to)
	out := make([]report.ProjectTotals, 0, len(rows))
	for _, x := range rows {
		out = append(out, report.ProjectTotals{ID: x.ProjectID, Name: x.ProjectName, Code: x.ProjectCode, ClientName: x.ClientName, Archived: x.Archived,
			BudgetMinutes: x.BudgetMinutes, Logged: x.LoggedMinutes, Billable: x.BillableMinutes, TotalLogged: x.TotalLoggedMinutes})
	}
	return out, err
}
