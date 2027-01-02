// Package timesheet implements clients, projects with tasks and members, and
// weekly timesheets that go through the approval engine.
package timesheet

import (
	"context"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/sourcei/ringi/backend/internal/audit"
	"github.com/sourcei/ringi/backend/internal/platform/authz"
	"github.com/sourcei/ringi/backend/internal/platform/civil"
	"github.com/sourcei/ringi/backend/internal/platform/clock"
	"github.com/sourcei/ringi/backend/internal/platform/db"
	"github.com/sourcei/ringi/backend/internal/platform/problem"
	"github.com/sourcei/ringi/backend/internal/timesheet/store"
)

// RequestType is the approval request type for timesheet submissions.
const RequestType = "timesheet"

// Errors.
var (
	ErrNotFound      = problem.New(http.StatusNotFound, "not_found", "Not found")
	ErrNoProfile     = problem.New(http.StatusUnprocessableEntity, "no_employee_profile", "Your account is not linked to an employee record")
	ErrNameTaken     = problem.New(http.StatusConflict, "name_taken", "That name is already in use")
	ErrNotMonday     = problem.Validation(problem.FieldError{Field: "week_start", Code: "not_week_start"})
	ErrSubmitted     = problem.New(http.StatusConflict, "timesheet_submitted", "This timesheet is waiting for approval; withdraw it to make changes")
	ErrApproved      = problem.New(http.StatusConflict, "timesheet_approved", "This timesheet has been approved and can no longer change")
	ErrNotSubmitted  = problem.New(http.StatusConflict, "timesheet_not_submitted", "This timesheet is not waiting for approval")
	ErrEmpty         = problem.New(http.StatusUnprocessableEntity, "timesheet_empty", "Log some time before sending the week for approval")
	ErrFutureWeek    = problem.New(http.StatusUnprocessableEntity, "week_not_started", "This week has not started yet")
	ErrNotPending    = problem.New(http.StatusConflict, "request_not_pending", "This request is no longer pending")
	ErrClientArchive = problem.Validation(problem.FieldError{Field: "client_id", Code: "archived"})
	ErrClientMissing = problem.Validation(problem.FieldError{Field: "client_id", Code: "not_found"})
	ErrKeyTaken      = problem.Validation(problem.FieldError{Field: "key", Code: "taken"})
	ErrLeadNotMember = problem.Validation(problem.FieldError{Field: "lead_ids", Code: "not_member"})
)

// Person is what timesheets need to know about an employee.
type Person struct {
	ID       uuid.UUID
	Code     string
	Name     string
	JoinedOn civil.Date
	LeftOn   *civil.Date
	Active   bool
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
	People(ctx context.Context, tx pgx.Tx, ids []uuid.UUID) (map[uuid.UUID]Person, error)
	Active(ctx context.Context, tx pgx.Tx) ([]Person, error)
	// Location is the employee's time zone: their branch's, else the
	// organisation's.
	Location(ctx context.Context, tx pgx.Tx, employeeID uuid.UUID) (*time.Location, error)
}

// AttendanceDay is a settled attendance day.
type AttendanceDay struct {
	Date          civil.Date
	Status        string
	WorkedMinutes int
	HolidayName   *string
}

// Attendance reads settled attendance days.
type Attendance interface {
	Days(ctx context.Context, tx pgx.Tx, employeeIDs []uuid.UUID, from, to civil.Date) (map[uuid.UUID][]AttendanceDay, error)
}

// Approvals is what timesheets need from the approval engine.
type Approvals interface {
	Start(ctx context.Context, tx pgx.Tx, requestType string, subjectID, employeeID uuid.UUID) (uuid.UUID, error)
	Cancel(ctx context.Context, tx pgx.Tx, requestType string, subjectID uuid.UUID) error
	InstanceFor(ctx context.Context, tx pgx.Tx, requestType string, subjectID uuid.UUID) (*uuid.UUID, error)
}

// Planner sets up a new project's board.
type Planner interface {
	ProjectCreated(ctx context.Context, tx pgx.Tx, projectID uuid.UUID) error
}

// Auditor records audit events.
type Auditor interface {
	Record(ctx context.Context, tx pgx.Tx, e audit.Event) error
}

// Service implements timesheets.
type Service struct {
	db         *db.DB
	clock      clock.Clock
	people     People
	attendance Attendance
	audit      Auditor
	approvals  Approvals
	planner    Planner
	policy     Policy
}

// Deps are the service's collaborators.
type Deps struct {
	DB         *db.DB
	Clock      clock.Clock
	People     People
	Attendance Attendance
	Audit      Auditor
}

// NewService returns a timesheet service. Call SetApprovals before serving.
func NewService(d Deps) *Service {
	return &Service{db: d.DB, clock: d.Clock, people: d.People, attendance: d.Attendance, audit: d.Audit}
}

// SetPlanner wires the project planner. Call before serving.
func (s *Service) SetPlanner(p Planner) { s.planner = p }

// SetApprovals wires the approval engine.
func (s *Service) SetApprovals(a Approvals) { s.approvals = a }

func (s *Service) tx(ctx context.Context, fn func(ctx context.Context, tx pgx.Tx, q *store.Queries, p authz.Principal) error) error {
	p, err := authz.MustFromContext(ctx)
	if err != nil {
		return err
	}
	return s.db.InTx(ctx, p.TenantID, func(ctx context.Context, tx pgx.Tx) error { return mapErr(fn(ctx, tx, store.New(tx), p)) })
}

// manage runs fn for HR and tenant admins only.
func (s *Service) manage(ctx context.Context, fn func(ctx context.Context, tx pgx.Tx, q *store.Queries, p authz.Principal) error) error {
	p, err := authz.MustFromContext(ctx)
	if err != nil {
		return err
	}
	if err := s.policy.CanManage(p); err != nil {
		return err
	}
	return s.tx(ctx, fn)
}

func (s *Service) me(ctx context.Context, tx pgx.Tx, p authz.Principal) (Person, error) {
	sc, err := s.people.Scope(ctx, tx, p)
	if err != nil {
		return Person{}, err
	}
	if sc.Self == nil {
		return Person{}, ErrNoProfile
	}
	m, err := s.people.People(ctx, tx, []uuid.UUID{*sc.Self})
	if err != nil {
		return Person{}, err
	}
	return m[*sc.Self], nil
}

func (s *Service) record(ctx context.Context, tx pgx.Tx, action, entity string, id uuid.UUID, data map[string]any) error {
	return s.audit.Record(ctx, tx, audit.Event{Action: "timesheet." + action, EntityType: entity, EntityID: id, Data: data})
}

// mapErr turns database constraint errors into problems.
func mapErr(err error) error {
	if err == nil {
		return nil
	}
	if db.IsNoRows(err) {
		return ErrNotFound
	}
	code, constraint := db.ConstraintError(err)
	switch {
	case code == "23505" && constraint == "projects_key_idx":
		return ErrKeyTaken
	case code == "23505" && strings.HasSuffix(constraint, "_name_idx"):
		return ErrNameTaken
	case code == "23503" && strings.Contains(constraint, "client_id"):
		return ErrClientMissing
	case code == "23503" && strings.Contains(constraint, "employee_id"):
		return problem.Validation(problem.FieldError{Field: "employee_ids", Code: "not_found"})
	}
	return err
}

func trimPtr(s *string) *string {
	if s == nil {
		return nil
	}
	v := strings.TrimSpace(*s)
	if v == "" {
		return nil
	}
	return &v
}
