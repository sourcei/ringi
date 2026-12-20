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
)

// attendancePeople adapts the employee directory to attendance.People.
type attendancePeople struct{ dir employee.Directory }

func toAttendancePerson(p employee.Person) attendance.Person {
	return attendance.Person{ID: p.ID, UserID: p.UserID, Name: p.Name, BranchID: p.BranchID, DeptID: p.DeptID, JoinedOn: p.JoinedOn,
		LeftOn: p.LeftOn, Active: p.Status == "active", ManagerID: p.ManagerID}
}

func (a attendancePeople) Scope(ctx context.Context, tx pgx.Tx, p authz.Principal) (attendance.Scope, error) {
	v, err := a.dir.Viewer(ctx, tx, p)
	return attendance.Scope{All: v.All, Self: v.EmployeeID, Reports: v.Reports}, err
}

func (a attendancePeople) Person(ctx context.Context, tx pgx.Tx, id uuid.UUID) (attendance.Person, error) {
	p, err := a.dir.Get(ctx, tx, id)
	return toAttendancePerson(p), err
}

func (a attendancePeople) People(ctx context.Context, tx pgx.Tx, ids []uuid.UUID) (map[uuid.UUID]attendance.Person, error) {
	m, err := a.dir.ByIDs(ctx, tx, ids)
	out := make(map[uuid.UUID]attendance.Person, len(m))
	for id, p := range m {
		out[id] = toAttendancePerson(p)
	}
	return out, err
}

func (a attendancePeople) Active(ctx context.Context, tx pgx.Tx) ([]attendance.Person, error) {
	ps, err := a.dir.Active(ctx, tx)
	out := make([]attendance.Person, 0, len(ps))
	for _, p := range ps {
		out = append(out, toAttendancePerson(p))
	}
	return out, err
}

// attendanceOrg adapts org to attendance.Org.
type attendanceOrg struct{ org *org.Service }

func (o attendanceOrg) Branch(ctx context.Context, tx pgx.Tx, id uuid.UUID) (attendance.Branch, error) {
	b, err := o.org.Branch(ctx, tx, id)
	return attendance.Branch{TimeZone: b.TimeZone, CalendarID: b.HolidayCalendarID, Latitude: b.Latitude, Longitude: b.Longitude, RadiusM: b.GeofenceRadiusM}, err
}

func (o attendanceOrg) WeeklyOffDays(ctx context.Context, tx pgx.Tx, calendarID uuid.UUID) ([]int, error) {
	return o.org.WeeklyOffDays(ctx, tx, calendarID)
}

func (o attendanceOrg) Holidays(ctx context.Context, tx pgx.Tx, branchID uuid.UUID, from, to civil.Date) ([]attendance.Holiday, error) {
	hs, err := o.org.BranchHolidays(ctx, tx, branchID, from, to)
	out := make([]attendance.Holiday, 0, len(hs))
	for _, h := range hs {
		out = append(out, attendance.Holiday{Date: h.Date, Name: h.Name, Optional: h.Optional})
	}
	return out, err
}

// attendanceLeave adapts leave to attendance.Leave.
type attendanceLeave struct{ leave *leave.Service }

func (l attendanceLeave) Approved(ctx context.Context, tx pgx.Tx, employeeIDs []uuid.UUID, from, to civil.Date) ([]attendance.LeaveSpan, error) {
	spans, err := l.leave.ApprovedBetween(ctx, tx, employeeIDs, from, to)
	out := make([]attendance.LeaveSpan, 0, len(spans))
	for _, s := range spans {
		out = append(out, attendance.LeaveSpan{EmployeeID: s.EmployeeID, Start: s.Start, End: s.End, StartHalf: s.StartHalf, EndHalf: s.EndHalf})
	}
	return out, err
}
