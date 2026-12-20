// Package attendance implements shifts, rosters, check-ins, computed
// attendance days and regularization (correction) requests.
package attendance

import (
	"context"
	"net/http"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/sourcei/ringi/backend/internal/attendance/store"
	"github.com/sourcei/ringi/backend/internal/audit"
	"github.com/sourcei/ringi/backend/internal/platform/authz"
	"github.com/sourcei/ringi/backend/internal/platform/civil"
	"github.com/sourcei/ringi/backend/internal/platform/clock"
	"github.com/sourcei/ringi/backend/internal/platform/db"
	"github.com/sourcei/ringi/backend/internal/platform/problem"
)

// RequestType is the approval request type for regularizations.
const RequestType = "attendance_regularization"

// Errors.
var (
	ErrNotFound        = problem.New(http.StatusNotFound, "not_found", "Not found")
	ErrNoProfile       = problem.New(http.StatusUnprocessableEntity, "no_employee_profile", "Your account is not linked to an employee record")
	ErrNoShift         = problem.New(http.StatusUnprocessableEntity, "no_shift", "You have no shift; ask HR to assign one")
	ErrLocationNeeded  = problem.Validation(problem.FieldError{Field: "latitude", Code: "location_required"})
	ErrOutsideGeofence = problem.New(http.StatusUnprocessableEntity, "outside_geofence", "You are not at your workplace")
	ErrAlreadyIn       = problem.New(http.StatusConflict, "already_checked_in", "You are already checked in")
	ErrNotIn           = problem.New(http.StatusConflict, "not_checked_in", "You are not checked in")
	ErrTooSoon         = problem.New(http.StatusConflict, "duplicate_checkin", "You checked in or out less than a minute ago")
	ErrNotPending      = problem.New(http.StatusConflict, "request_not_pending", "This request is no longer pending")
	ErrRangeTooLong    = problem.Validation(problem.FieldError{Field: "to", Code: "range_too_long"})
	ErrDefaultArchive  = problem.New(http.StatusConflict, "default_shift", "Choose another default shift before archiving this one")
)

// Person is what attendance needs to know about an employee.
type Person struct {
	ID        uuid.UUID
	UserID    *uuid.UUID
	Name      string
	BranchID  *uuid.UUID
	DeptID    *uuid.UUID
	JoinedOn  civil.Date
	LeftOn    *civil.Date
	Active    bool
	ManagerID *uuid.UUID
}

// Employed reports whether the person works on date d.
func (p Person) Employed(d civil.Date) bool {
	return !d.Before(p.JoinedOn) && (p.LeftOn == nil || !d.After(*p.LeftOn))
}

// Scope is who the caller may see: everyone, or themself plus reports.
type Scope struct {
	All     bool
	Self    *uuid.UUID
	Reports map[uuid.UUID]bool
}

// Sees reports whether the scope includes an employee.
func (s Scope) Sees(id uuid.UUID) bool {
	return s.All || (s.Self != nil && *s.Self == id) || s.Reports[id]
}

// People reads the employee directory.
type People interface {
	Scope(ctx context.Context, tx pgx.Tx, p authz.Principal) (Scope, error)
	Person(ctx context.Context, tx pgx.Tx, id uuid.UUID) (Person, error)
	People(ctx context.Context, tx pgx.Tx, ids []uuid.UUID) (map[uuid.UUID]Person, error)
	Active(ctx context.Context, tx pgx.Tx) ([]Person, error)
}

// Branch is what attendance needs about a branch.
type Branch struct {
	TimeZone   string
	CalendarID *uuid.UUID
	Latitude   *float64
	Longitude  *float64
	RadiusM    *int32
}

// Holiday is a holiday in a calendar.
type Holiday struct {
	Date     civil.Date
	Name     string
	Optional bool
}

// Org reads organisation structure.
type Org interface {
	Branch(ctx context.Context, tx pgx.Tx, id uuid.UUID) (Branch, error)
	WeeklyOffDays(ctx context.Context, tx pgx.Tx, calendarID uuid.UUID) ([]int, error)
	// Holidays returns the holidays that apply at a branch (its calendar and
	// region, yearly ones on their dates).
	Holidays(ctx context.Context, tx pgx.Tx, branchID uuid.UUID, from, to civil.Date) ([]Holiday, error)
}

// LeaveSpan is approved leave.
type LeaveSpan struct {
	EmployeeID uuid.UUID
	Start, End civil.Date
	StartHalf  bool // starts in the afternoon
	EndHalf    bool // ends at midday
}

// On returns what the span means for date d.
func (l LeaveSpan) On(d civil.Date) LeaveOn {
	switch {
	case d.Before(l.Start) || d.After(l.End):
		return NoLeave
	case d == l.Start && l.StartHalf:
		return AfternoonOff
	case d == l.End && l.EndHalf:
		return MorningOff
	}
	return FullLeave
}

// Leave reads approved leave.
type Leave interface {
	Approved(ctx context.Context, tx pgx.Tx, employeeIDs []uuid.UUID, from, to civil.Date) ([]LeaveSpan, error)
}

// Approvals is what attendance needs from the approval engine.
type Approvals interface {
	Start(ctx context.Context, tx pgx.Tx, requestType string, subjectID, employeeID uuid.UUID) (uuid.UUID, error)
	Cancel(ctx context.Context, tx pgx.Tx, requestType string, subjectID uuid.UUID) error
	InstanceFor(ctx context.Context, tx pgx.Tx, requestType string, subjectID uuid.UUID) (*uuid.UUID, error)
}

// Tenants gives the tenant's time zone, the fallback for people without a
// branch.
type Tenants interface {
	Location(ctx context.Context, tx pgx.Tx) (*time.Location, error)
}

// Auditor records audit events.
type Auditor interface {
	Record(ctx context.Context, tx pgx.Tx, e audit.Event) error
}

// Service implements attendance.
type Service struct {
	db        *db.DB
	clock     clock.Clock
	people    People
	org       Org
	leave     Leave
	tenants   Tenants
	audit     Auditor
	approvals Approvals
	policy    Policy
}

// Deps are the service's collaborators.
type Deps struct {
	DB      *db.DB
	Clock   clock.Clock
	People  People
	Org     Org
	Leave   Leave
	Tenants Tenants
	Audit   Auditor
}

// NewService returns an attendance service. Call SetApprovals before serving.
func NewService(d Deps) *Service {
	return &Service{db: d.DB, clock: d.Clock, people: d.People, org: d.Org, leave: d.Leave, tenants: d.Tenants, audit: d.Audit}
}

// SetApprovals wires the approval engine.
func (s *Service) SetApprovals(a Approvals) { s.approvals = a }

func (s *Service) tx(ctx context.Context, fn func(ctx context.Context, tx pgx.Tx, q *store.Queries, p authz.Principal) error) error {
	p, err := authz.MustFromContext(ctx)
	if err != nil {
		return err
	}
	return s.db.InTx(ctx, p.TenantID, func(ctx context.Context, tx pgx.Tx) error { return fn(ctx, tx, store.New(tx), p) })
}

func (s *Service) me(ctx context.Context, tx pgx.Tx, p authz.Principal) (Person, error) {
	sc, err := s.people.Scope(ctx, tx, p)
	if err != nil {
		return Person{}, err
	}
	if sc.Self == nil {
		return Person{}, ErrNoProfile
	}
	return s.people.Person(ctx, tx, *sc.Self)
}

// loader holds the per-person data that day computations need, loaded once
// per transaction and cached by branch.
type loader struct {
	s         *Service
	tx        pgx.Tx
	q         *store.Queries
	tenantLoc *time.Location
	branches  map[uuid.UUID]*branchInfo
	types     map[uuid.UUID]*Shift
	def       *Shift
	loadedDef bool
}

type branchInfo struct {
	Branch
	loc       *time.Location
	weeklyOff map[int]bool
	holidays  map[civil.Date]string
	from, to  civil.Date
}

func (s *Service) newLoader(ctx context.Context, tx pgx.Tx) (*loader, error) {
	loc, err := s.tenants.Location(ctx, tx)
	if err != nil {
		return nil, err
	}
	return &loader{s: s, tx: tx, q: store.New(tx), tenantLoc: loc, branches: map[uuid.UUID]*branchInfo{}, types: map[uuid.UUID]*Shift{}}, nil
}

// branch loads a person's branch details with holidays covering [from, to].
func (c *loader) branch(ctx context.Context, p Person, from, to civil.Date) (*branchInfo, error) {
	if p.BranchID == nil {
		return &branchInfo{loc: c.tenantLoc, weeklyOff: map[int]bool{6: true, 7: true}, holidays: map[civil.Date]string{}}, nil
	}
	if b, ok := c.branches[*p.BranchID]; ok && !from.Before(b.from) && !to.After(b.to) {
		return b, nil
	}
	b, err := c.s.org.Branch(ctx, c.tx, *p.BranchID)
	if err != nil {
		return nil, err
	}
	info := &branchInfo{Branch: b, loc: c.tenantLoc, weeklyOff: map[int]bool{6: true, 7: true}, holidays: map[civil.Date]string{}, from: from, to: to}
	if l, err := time.LoadLocation(b.TimeZone); err == nil {
		info.loc = l
	}
	if b.CalendarID != nil {
		days, err := c.s.org.WeeklyOffDays(ctx, c.tx, *b.CalendarID)
		if err != nil {
			return nil, err
		}
		info.weeklyOff = map[int]bool{}
		for _, d := range days {
			info.weeklyOff[d] = true
		}
		hols, err := c.s.org.Holidays(ctx, c.tx, *p.BranchID, from, to)
		if err != nil {
			return nil, err
		}
		for _, h := range hols {
			if !h.Optional {
				info.holidays[h.Date] = h.Name
			}
		}
	}
	c.branches[*p.BranchID] = info
	return info, nil
}

func toShift(t store.ShiftType) *Shift {
	return &Shift{ID: t.ID, Name: t.Name, Start: int(t.StartMinute), End: int(t.EndMinute), Grace: int(t.GraceMinutes),
		HalfDay: int(t.HalfDayMinutes), Absent: int(t.AbsentMinutes)}
}

func (c *loader) shiftType(ctx context.Context, id uuid.UUID) (*Shift, error) {
	if s, ok := c.types[id]; ok {
		return s, nil
	}
	t, err := c.q.GetShiftType(ctx, id)
	if err != nil {
		return nil, err
	}
	c.types[id] = toShift(t)
	return c.types[id], nil
}

func (c *loader) defaultShift(ctx context.Context) (*Shift, error) {
	if !c.loadedDef {
		c.loadedDef = true
		t, err := c.q.DefaultShift(ctx)
		if err != nil && !db.IsNoRows(err) {
			return nil, err
		}
		if err == nil {
			c.def = toShift(t)
		}
	}
	return c.def, nil
}

// roster returns, for one person, a function giving the shift on any date
// in [from, to] (falling back to the default shift), or nil for none.
func (c *loader) roster(ctx context.Context, employeeID uuid.UUID, from, to civil.Date) (func(civil.Date) *Shift, error) {
	rows, err := c.q.AssignmentsBetween(ctx, store.AssignmentsBetweenParams{EmployeeIds: []uuid.UUID{employeeID}, FromDate: from, ToDate: to})
	if err != nil {
		return nil, err
	}
	def, err := c.defaultShift(ctx)
	if err != nil {
		return nil, err
	}
	type span struct {
		from civil.Date
		to   *civil.Date
		sh   *Shift
	}
	spans := make([]span, 0, len(rows))
	for _, r := range rows {
		sh, err := c.shiftType(ctx, r.ShiftTypeID)
		if err != nil {
			return nil, err
		}
		spans = append(spans, span{r.EffectiveFrom, r.EffectiveTo, sh})
	}
	return func(d civil.Date) *Shift {
		for _, sp := range spans {
			if !d.Before(sp.from) && (sp.to == nil || !d.After(*sp.to)) {
				return sp.sh
			}
		}
		return def
	}, nil
}

func mapErr(err error) error {
	switch {
	case err == nil:
		return nil
	case db.IsNoRows(err):
		return ErrNotFound
	}
	code, constraint := db.ConstraintError(err)
	switch {
	case code == "23505" && constraint == "shift_types_name_idx":
		return problem.Validation(problem.FieldError{Field: "name", Code: "taken"})
	case code == "23P01" && constraint == "shift_assignments_no_overlap":
		return problem.Validation(problem.FieldError{Field: "effective_from", Code: "overlapping_dates"})
	case code == "23505" && constraint == "regularization_requests_pending_idx":
		return problem.New(http.StatusConflict, "request_pending", "You already have a pending correction for this day")
	case code == "23503":
		return problem.Validation(problem.FieldError{Field: "shift_type_id", Code: "invalid"})
	}
	return err
}
