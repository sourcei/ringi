package leave

import (
	"context"
	"io"
	"net/http"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/sourcei/ringi/backend/internal/audit"
	"github.com/sourcei/ringi/backend/internal/files"
	"github.com/sourcei/ringi/backend/internal/leave/store"
	"github.com/sourcei/ringi/backend/internal/notify"
	"github.com/sourcei/ringi/backend/internal/platform/authz"
	"github.com/sourcei/ringi/backend/internal/platform/civil"
	"github.com/sourcei/ringi/backend/internal/platform/clock"
	"github.com/sourcei/ringi/backend/internal/platform/db"
	"github.com/sourcei/ringi/backend/internal/platform/problem"
)

// RequestType is the approval request type for leave.
const RequestType = "leave"

// Errors.
var (
	ErrNotFound      = problem.New(http.StatusNotFound, "not_found", "Not found")
	ErrNoProfile     = problem.New(http.StatusUnprocessableEntity, "no_employee_profile", "Your account is not linked to an employee record")
	ErrOverlap       = problem.New(http.StatusConflict, "leave_overlap", "You already have leave on some of these days")
	ErrNoBalance     = problem.New(http.StatusUnprocessableEntity, "insufficient_balance", "Not enough leave balance")
	ErrNoWorkingDays = problem.New(http.StatusUnprocessableEntity, "no_working_days", "These dates are all weekly offs or holidays")
	ErrNotEligible   = problem.New(http.StatusUnprocessableEntity, "not_eligible", "You are not eligible for this type of leave")
	ErrNoPolicy      = problem.New(http.StatusUnprocessableEntity, "no_leave_policy", "No leave policy covers you for this type of leave on these dates; ask HR")
	ErrTooLong       = problem.New(http.StatusUnprocessableEntity, "too_many_consecutive_days", "This request is longer than the policy allows in one go")
	ErrNeedsFile     = problem.Validation(problem.FieldError{Field: "attachment_id", Code: "required"})
	ErrNoHalfDay     = problem.Validation(problem.FieldError{Field: "start_half", Code: "half_day_not_allowed"})
	ErrNotCancelable = problem.New(http.StatusConflict, "not_cancelable", "This leave can no longer be cancelled; ask HR")
	ErrPast          = problem.New(http.StatusUnprocessableEntity, "leave_in_past", "Leave can't start more than 30 days ago; ask HR")
)

// Person is what leave needs to know about an employee.
type Person struct {
	ID        uuid.UUID
	UserID    *uuid.UUID
	ManagerID *uuid.UUID
	Name      string
	CompanyID uuid.UUID
	BranchID  *uuid.UUID
	DeptID    *uuid.UUID
	DesigID   *uuid.UUID
	Gender    *string
	JoinedOn  civil.Date
	LeftOn    *civil.Date
	Active    bool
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
	DirectReports(ctx context.Context, tx pgx.Tx, managerID uuid.UUID) ([]uuid.UUID, error)
}

// HolidayInfo is a holiday in an employee's calendar.
type HolidayInfo struct {
	ID         uuid.UUID
	CalendarID uuid.UUID
	Date       civil.Date
	Name       string
	Optional   bool
}

// Org reads organisation structure.
type Org interface {
	BranchCalendar(ctx context.Context, tx pgx.Tx, branchID uuid.UUID) (*uuid.UUID, error)
	WeeklyOffDays(ctx context.Context, tx pgx.Tx, calendarID uuid.UUID) ([]int, error)
	// Holidays returns the holidays that apply at a branch (its calendar and
	// region, yearly ones on their dates).
	Holidays(ctx context.Context, tx pgx.Tx, branchID uuid.UUID, from, to civil.Date) ([]HolidayInfo, error)
	// Names of companies, departments and designations by id.
	Names(ctx context.Context, tx pgx.Tx) (map[uuid.UUID]string, error)
}

// Approvals is what leave needs from the approval engine.
type Approvals interface {
	Start(ctx context.Context, tx pgx.Tx, requestType string, subjectID, employeeID uuid.UUID) (uuid.UUID, error)
	Cancel(ctx context.Context, tx pgx.Tx, requestType string, subjectID uuid.UUID) error
	InstanceFor(ctx context.Context, tx pgx.Tx, requestType string, subjectID uuid.UUID) (*uuid.UUID, error)
}

// Files is what leave needs from file storage.
type Files interface {
	CheckAttachable(ctx context.Context, tx pgx.Tx, id, ownerUserID uuid.UUID, purpose string) error
	Open(ctx context.Context, tx pgx.Tx, id uuid.UUID) (files.File, io.ReadCloser, error)
}

// Tenants gives the tenant's time zone, which decides what "today" is.
type Tenants interface {
	Location(ctx context.Context, tx pgx.Tx) (*time.Location, error)
}

// Notifier delivers notifications.
type Notifier interface {
	Notify(ctx context.Context, tx pgx.Tx, n notify.Notice) error
}

// Auditor records audit events.
type Auditor interface {
	Record(ctx context.Context, tx pgx.Tx, e audit.Event) error
}

// Service implements leave.
type Service struct {
	db        *db.DB
	clock     clock.Clock
	people    People
	org       Org
	files     Files
	tenants   Tenants
	notify    Notifier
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
	Files   Files
	Tenants Tenants
	Notify  Notifier
	Audit   Auditor
}

// NewService returns a leave service. Call SetApprovals before serving.
func NewService(d Deps) *Service {
	return &Service{db: d.DB, clock: d.Clock, people: d.People, org: d.Org, files: d.Files, tenants: d.Tenants, notify: d.Notify, audit: d.Audit}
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

// today is the current date in the tenant's time zone.
func (s *Service) today(ctx context.Context, tx pgx.Tx) (civil.Date, error) {
	loc, err := s.tenants.Location(ctx, tx)
	if err != nil {
		return civil.Date{}, err
	}
	return civil.In(s.clock.Now(), loc), nil
}

// calendarFor returns the working calendar for an employee over a range.
func (s *Service) calendarFor(ctx context.Context, tx pgx.Tx, p Person, from, to civil.Date) (Calendar, []HolidayInfo, error) {
	cal := Calendar{WeeklyOff: DefaultWeeklyOff, Holidays: map[civil.Date]string{}}
	if p.BranchID == nil {
		return cal, nil, nil
	}
	calID, err := s.org.BranchCalendar(ctx, tx, *p.BranchID)
	if err != nil || calID == nil {
		return cal, nil, err
	}
	if cal.WeeklyOff, err = s.org.WeeklyOffDays(ctx, tx, *calID); err != nil {
		return cal, nil, err
	}
	hols, err := s.org.Holidays(ctx, tx, *p.BranchID, from, to)
	for _, h := range hols {
		if !h.Optional {
			cal.Holidays[h.Date] = h.Name
		}
	}
	return cal, hols, err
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

func mapErr(err error) error {
	switch {
	case err == nil:
		return nil
	case db.IsNoRows(err):
		return ErrNotFound
	}
	code, constraint := db.ConstraintError(err)
	switch {
	case code == "23505" && constraint == "leave_types_code_idx":
		return problem.Validation(problem.FieldError{Field: "code", Code: "taken"})
	case code == "23505" && constraint == "leave_policies_name_idx":
		return problem.Validation(problem.FieldError{Field: "name", Code: "taken"})
	case code == "23P01" && constraint == "leave_policy_rules_no_overlap":
		return problem.Validation(problem.FieldError{Field: "rules", Code: "overlapping_dates"})
	case code == "23P01" && constraint == "leave_policy_assignments_no_overlap":
		return problem.Validation(problem.FieldError{Field: "assignments", Code: "overlapping_dates"})
	case code == "23503":
		return problem.Validation(problem.FieldError{Field: "leave_type_id", Code: "invalid"})
	}
	return err
}
