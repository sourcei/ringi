package app

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/sourcei/ringi/backend/internal/employee"
	"github.com/sourcei/ringi/backend/internal/leave"
	"github.com/sourcei/ringi/backend/internal/org"
	"github.com/sourcei/ringi/backend/internal/platform/authz"
	"github.com/sourcei/ringi/backend/internal/platform/civil"
	"github.com/sourcei/ringi/backend/internal/platform/db"
	"github.com/sourcei/ringi/backend/internal/tenant"
)

// leavePeople adapts the employee directory to leave.People.
type leavePeople struct{ dir employee.Directory }

func toLeavePerson(p employee.Person) leave.Person {
	return leave.Person{ID: p.ID, UserID: p.UserID, ManagerID: p.ManagerID, Name: p.Name, CompanyID: p.CompanyID, BranchID: p.BranchID,
		DeptID: p.DeptID, DesigID: p.DesigID, Gender: p.Gender, JoinedOn: p.JoinedOn, LeftOn: p.LeftOn, Active: p.Status == "active"}
}

func (l leavePeople) Scope(ctx context.Context, tx pgx.Tx, p authz.Principal) (leave.Scope, error) {
	v, err := l.dir.Viewer(ctx, tx, p)
	return leave.Scope{All: v.All, Self: v.EmployeeID, Reports: v.Reports}, err
}

func (l leavePeople) Person(ctx context.Context, tx pgx.Tx, id uuid.UUID) (leave.Person, error) {
	p, err := l.dir.Get(ctx, tx, id)
	return toLeavePerson(p), err
}

func (l leavePeople) People(ctx context.Context, tx pgx.Tx, ids []uuid.UUID) (map[uuid.UUID]leave.Person, error) {
	m, err := l.dir.ByIDs(ctx, tx, ids)
	out := make(map[uuid.UUID]leave.Person, len(m))
	for id, p := range m {
		out[id] = toLeavePerson(p)
	}
	return out, err
}

func (l leavePeople) Active(ctx context.Context, tx pgx.Tx) ([]leave.Person, error) {
	ps, err := l.dir.Active(ctx, tx)
	out := make([]leave.Person, 0, len(ps))
	for _, p := range ps {
		out = append(out, toLeavePerson(p))
	}
	return out, err
}

func (l leavePeople) DirectReports(ctx context.Context, tx pgx.Tx, managerID uuid.UUID) ([]uuid.UUID, error) {
	return l.dir.DirectReports(ctx, tx, managerID)
}

// leaveOrg adapts org to leave.Org.
type leaveOrg struct{ org *org.Service }

func (o leaveOrg) BranchCalendar(ctx context.Context, tx pgx.Tx, branchID uuid.UUID) (*uuid.UUID, error) {
	b, err := o.org.Branch(ctx, tx, branchID)
	return b.HolidayCalendarID, err
}

func (o leaveOrg) WeeklyOffDays(ctx context.Context, tx pgx.Tx, calendarID uuid.UUID) ([]int, error) {
	return o.org.WeeklyOffDays(ctx, tx, calendarID)
}

func (o leaveOrg) Holidays(ctx context.Context, tx pgx.Tx, branchID uuid.UUID, from, to civil.Date) ([]leave.HolidayInfo, error) {
	hs, err := o.org.BranchHolidays(ctx, tx, branchID, from, to)
	out := make([]leave.HolidayInfo, 0, len(hs))
	for _, h := range hs {
		out = append(out, leave.HolidayInfo{ID: h.ID, CalendarID: h.CalendarID, Date: h.Date, Name: h.Name, Optional: h.Optional})
	}
	return out, err
}

func (o leaveOrg) Names(ctx context.Context, tx pgx.Tx) (map[uuid.UUID]string, error) {
	c, err := o.org.Catalog(ctx, tx)
	out := map[uuid.UUID]string{}
	for id, x := range c.Companies {
		out[id] = x.Name
	}
	for id, x := range c.Departments {
		out[id] = x.Name
	}
	for id, x := range c.Designations {
		out[id] = x.Name
	}
	return out, err
}

// tenantClock gives modules the tenant's time zone.
type tenantClock struct{ tenants *tenant.Service }

func (t tenantClock) Location(ctx context.Context, tx pgx.Tx) (*time.Location, error) {
	id, ok := db.TenantID(ctx)
	if !ok {
		return nil, db.ErrNoTenant
	}
	ten, err := t.tenants.Get(ctx, tx, id)
	if err != nil {
		return nil, err
	}
	loc, err := time.LoadLocation(ten.TimeZone)
	if err != nil {
		return time.UTC, nil
	}
	return loc, nil
}

// orgSelf adapts the employee directory to org.Self.
type orgSelf struct{ dir employee.Directory }

func (o orgSelf) BranchOf(ctx context.Context, tx pgx.Tx, p authz.Principal) (*uuid.UUID, error) {
	v, err := o.dir.Viewer(ctx, tx, p)
	if err != nil || v.EmployeeID == nil {
		return nil, err
	}
	e, err := o.dir.Get(ctx, tx, *v.EmployeeID)
	return e.BranchID, err
}
