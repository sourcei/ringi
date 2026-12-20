// Package employee owns employee records, the reporting hierarchy, personal
// details, encrypted sensitive data and profile change requests.
package employee

import (
	"context"
	"net/http"
	"net/mail"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/sourcei/ringi/backend/internal/audit"
	"github.com/sourcei/ringi/backend/internal/auth"
	"github.com/sourcei/ringi/backend/internal/employee/store"
	"github.com/sourcei/ringi/backend/internal/org"
	"github.com/sourcei/ringi/backend/internal/platform/authz"
	"github.com/sourcei/ringi/backend/internal/platform/civil"
	"github.com/sourcei/ringi/backend/internal/platform/clock"
	"github.com/sourcei/ringi/backend/internal/platform/crypto"
	"github.com/sourcei/ringi/backend/internal/platform/db"
	"github.com/sourcei/ringi/backend/internal/platform/ids"
	"github.com/sourcei/ringi/backend/internal/platform/page"
	"github.com/sourcei/ringi/backend/internal/platform/problem"
)

// Errors.
var (
	ErrNotFound      = problem.New(http.StatusNotFound, "not_found", "Employee not found")
	ErrNoProfile     = problem.New(http.StatusNotFound, "no_employee_profile", "Your account is not linked to an employee record")
	ErrCodeTaken     = problem.New(http.StatusConflict, "employee_code_taken", "That employee code is already in use")
	ErrEmailTaken    = problem.New(http.StatusConflict, "work_email_taken", "That work email is already in use")
	ErrHasAccount    = problem.New(http.StatusConflict, "account_exists", "This employee already has a login")
	ErrExited        = problem.New(http.StatusConflict, "employee_exited", "This person has left; bring them back before inviting them")
	ErrNoAccount     = problem.New(http.StatusConflict, "no_account", "This employee has no login yet")
	ErrNeedWorkEmail = problem.New(http.StatusUnprocessableEntity, "work_email_required", "Add a work email before creating a login")
)

// Auditor records audit events.
type Auditor interface {
	Record(ctx context.Context, tx pgx.Tx, e audit.Event) error
}

// Accounts is what the employee module needs from auth.
type Accounts interface {
	CreateAccount(ctx context.Context, tx pgx.Tx, p auth.CreateAccountParams) (auth.Account, error)
	SetRoles(ctx context.Context, tx pgx.Tx, userID uuid.UUID, roles []authz.Role) error
	EnsureRole(ctx context.Context, tx pgx.Tx, userID uuid.UUID, role authz.Role) error
	SetActive(ctx context.Context, tx pgx.Tx, userID uuid.UUID, active bool) error
	Invite(ctx context.Context, tx pgx.Tx, userID uuid.UUID) error
	Accounts(ctx context.Context, tx pgx.Tx, userIDs []uuid.UUID) (map[uuid.UUID]auth.Account, error)
}

// Approvals is what the employee module needs from the approval engine.
type Approvals interface {
	Start(ctx context.Context, tx pgx.Tx, requestType string, subjectID, employeeID uuid.UUID) (uuid.UUID, error)
	Cancel(ctx context.Context, tx pgx.Tx, requestType string, subjectID uuid.UUID) error
	InstanceFor(ctx context.Context, tx pgx.Tx, requestType string, subjectID uuid.UUID) (*uuid.UUID, error)
}

// Org is what the employee module needs from org.
type Org interface {
	Catalog(ctx context.Context, tx pgx.Tx) (org.Catalog, error)
}

// Service manages employees.
type Service struct {
	db        *db.DB
	clock     clock.Clock
	audit     Auditor
	accounts  Accounts
	org       Org
	keys      *crypto.Keyring
	approvals Approvals
	policy    Policy
}

// SetApprovals wires the approval engine (constructed after this service,
// because the engine reads the employee directory).
func (s *Service) SetApprovals(a Approvals) { s.approvals = a }

// NewService returns an employee service.
func NewService(d *db.DB, c clock.Clock, a Auditor, acc Accounts, o Org, k *crypto.Keyring) *Service {
	return &Service{db: d, clock: c, audit: a, accounts: acc, org: o, keys: k}
}

// View is an employee record with display names, filtered for the viewer.
type View struct {
	Row             store.Employee
	Level           Level
	CompanyName     string
	BranchName      string
	DepartmentName  string
	DesignationName string
	ManagerName     string
	Account         *auth.Account
}

// FullName joins first and last name.
func FullName(e store.Employee) string { return strings.TrimSpace(e.FirstName + " " + e.LastName) }

// tx runs fn in a tenant transaction with the resolved viewer.
func (s *Service) tx(ctx context.Context, fn func(ctx context.Context, tx pgx.Tx, q *store.Queries, v Viewer) error) error {
	p, err := authz.MustFromContext(ctx)
	if err != nil {
		return err
	}
	return s.db.InTx(ctx, p.TenantID, func(ctx context.Context, tx pgx.Tx) error {
		q := store.New(tx)
		v, err := s.viewer(ctx, q, p)
		if err != nil {
			return err
		}
		return mapErr(fn(ctx, tx, q, v))
	})
}

func (s *Service) viewer(ctx context.Context, q *store.Queries, p authz.Principal) (Viewer, error) {
	v := Viewer{Principal: p, All: isHR(p), Reports: map[uuid.UUID]bool{}}
	me, err := q.GetEmployeeByUser(ctx, &p.UserID)
	switch {
	case db.IsNoRows(err):
		return v, nil
	case err != nil:
		return v, err
	}
	v.EmployeeID = &me.ID
	if p.Has(authz.RoleManager) && !v.All {
		tree, err := q.ReportTreeIDs(ctx, &me.ID)
		if err != nil {
			return v, err
		}
		for _, id := range tree {
			v.Reports[id] = true
		}
	}
	return v, nil
}

// views enriches rows with names, dropping rows the viewer may not see.
func (s *Service) views(ctx context.Context, tx pgx.Tx, q *store.Queries, v Viewer, rows []store.Employee) ([]View, error) {
	cat, err := s.org.Catalog(ctx, tx)
	if err != nil {
		return nil, err
	}
	var managerIDs, userIDs []uuid.UUID
	for _, r := range rows {
		if r.ManagerID != nil {
			managerIDs = append(managerIDs, *r.ManagerID)
		}
		if r.UserID != nil && v.All {
			userIDs = append(userIDs, *r.UserID)
		}
	}
	managers := map[uuid.UUID]string{}
	if len(managerIDs) > 0 {
		ms, err := q.GetEmployeesByIDs(ctx, managerIDs)
		if err != nil {
			return nil, err
		}
		for _, m := range ms {
			managers[m.ID] = FullName(m)
		}
	}
	accounts, err := s.accounts.Accounts(ctx, tx, userIDs)
	if err != nil {
		return nil, err
	}
	out := make([]View, 0, len(rows))
	for _, r := range rows {
		lvl := s.policy.Level(v, r.ID)
		if lvl == LevelNone {
			continue
		}
		vw := View{Row: r, Level: lvl, CompanyName: cat.Companies[r.CompanyID].Name}
		if r.BranchID != nil {
			vw.BranchName = cat.Branches[*r.BranchID].Name
		}
		if r.DepartmentID != nil {
			vw.DepartmentName = cat.Departments[*r.DepartmentID].Name
		}
		if r.DesignationID != nil {
			vw.DesignationName = cat.Designations[*r.DesignationID].Name
		}
		if r.ManagerID != nil {
			vw.ManagerName = managers[*r.ManagerID]
		}
		if r.UserID != nil {
			if a, ok := accounts[*r.UserID]; ok {
				vw.Account = &a
			}
		}
		out = append(out, vw)
	}
	return out, nil
}

func (s *Service) view(ctx context.Context, tx pgx.Tx, q *store.Queries, v Viewer, r store.Employee) (View, error) {
	vs, err := s.views(ctx, tx, q, v, []store.Employee{r})
	if err != nil {
		return View{}, err
	}
	if len(vs) == 0 {
		return View{}, ErrNotFound
	}
	return vs[0], nil
}

// ListParams filter the directory.
type ListParams struct {
	Page                                       page.Request
	Q, Status                                  *string
	CompanyID, DepartmentID, BranchID, Manager *uuid.UUID
}

// List returns employees the caller may see, ordered by name.
func (s *Service) List(ctx context.Context, lp ListParams) (out []View, next *string, err error) {
	err = s.tx(ctx, func(ctx context.Context, tx pgx.Tx, q *store.Queries, v Viewer) error {
		params := store.ListEmployeesParams{Status: lp.Status, CompanyID: lp.CompanyID, DepartmentID: lp.DepartmentID,
			BranchID: lp.BranchID, ManagerID: lp.Manager, RowLimit: lp.Page.Fetch()}
		params.AfterKey, params.AfterID = lp.Page.AfterKey()
		if lp.Q != nil && strings.TrimSpace(*lp.Q) != "" {
			escaped := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(strings.TrimSpace(*lp.Q))
			params.Q = &escaped
		}
		if !v.All {
			params.Ids = []uuid.UUID{}
			if v.EmployeeID != nil {
				params.Ids = append(params.Ids, *v.EmployeeID)
			}
			for id := range v.Reports {
				params.Ids = append(params.Ids, id)
			}
		}
		rows, err := q.ListEmployees(ctx, params)
		if err != nil {
			return err
		}
		rows, next = page.Trim(lp.Page, rows, func(r store.Employee) (string, uuid.UUID) { return strings.ToLower(FullName(r)), r.ID })
		out, err = s.views(ctx, tx, q, v, rows)
		return err
	})
	return out, next, err
}

// Get returns one employee.
func (s *Service) Get(ctx context.Context, id uuid.UUID) (out View, err error) {
	err = s.tx(ctx, func(ctx context.Context, tx pgx.Tx, q *store.Queries, v Viewer) error {
		if s.policy.Level(v, id) == LevelNone {
			return ErrNotFound
		}
		r, err := q.GetEmployee(ctx, id)
		if err != nil {
			return err
		}
		out, err = s.view(ctx, tx, q, v, r)
		return err
	})
	return out, err
}

// Input is the writable part of an employee record.
type Input struct {
	EmployeeCode, FirstName, LastName              string
	LegalName, WorkEmail, PersonalEmail, Phone     *string
	DateOfBirth                                    *civil.Date
	Gender                                         *string
	DateOfJoining                                  civil.Date
	DateOfLeaving                                  *civil.Date
	EmploymentType, Status                         string
	CompanyID                                      uuid.UUID
	BranchID, DepartmentID, DesignationID, Manager *uuid.UUID
}

func optEmail(s *string, field string, fields *[]problem.FieldError) *string {
	v := trimPtr(s)
	if v == nil {
		return nil
	}
	lower := strings.ToLower(*v)
	if a, err := mail.ParseAddress(lower); err != nil || a.Address != lower {
		*fields = append(*fields, problem.FieldError{Field: field, Code: "invalid_email"})
	}
	return &lower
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

// normalize validates and cleans input.
func (in *Input) normalize(today civil.Date) error {
	var fields []problem.FieldError
	in.EmployeeCode = strings.TrimSpace(in.EmployeeCode)
	in.FirstName = strings.TrimSpace(in.FirstName)
	in.LastName = strings.TrimSpace(in.LastName)
	if in.EmployeeCode == "" {
		fields = append(fields, problem.FieldError{Field: "employee_code", Code: "required"})
	}
	if in.FirstName == "" {
		fields = append(fields, problem.FieldError{Field: "first_name", Code: "required"})
	}
	in.LegalName, in.Phone = trimPtr(in.LegalName), trimPtr(in.Phone)
	in.WorkEmail = optEmail(in.WorkEmail, "work_email", &fields)
	in.PersonalEmail = optEmail(in.PersonalEmail, "personal_email", &fields)
	if in.EmploymentType == "" {
		in.EmploymentType = "full_time"
	}
	if in.Status == "" {
		in.Status = "active"
	}
	if in.DateOfBirth != nil && !in.DateOfBirth.Before(today) {
		fields = append(fields, problem.FieldError{Field: "date_of_birth", Code: "must_be_past"})
	}
	if in.DateOfLeaving != nil && in.DateOfLeaving.Before(in.DateOfJoining) {
		fields = append(fields, problem.FieldError{Field: "date_of_leaving", Code: "before_joining"})
	}
	if in.Status == "exited" && in.DateOfLeaving == nil {
		fields = append(fields, problem.FieldError{Field: "date_of_leaving", Code: "required"})
	}
	if len(fields) > 0 {
		return problem.Validation(fields...)
	}
	return nil
}

func (s *Service) today() civil.Date { return civil.Of(s.clock.Now()) }

// Create adds an employee.
func (s *Service) Create(ctx context.Context, in Input) (out View, err error) {
	if err := in.normalize(s.today()); err != nil {
		return out, err
	}
	err = s.tx(ctx, func(ctx context.Context, tx pgx.Tx, q *store.Queries, v Viewer) error {
		if err := s.policy.CanManage(v.Principal); err != nil {
			return err
		}
		r, err := s.insert(ctx, tx, q, in)
		if err != nil {
			return err
		}
		out, err = s.view(ctx, tx, q, v, r)
		return err
	})
	return out, err
}

func (s *Service) insert(ctx context.Context, tx pgx.Tx, q *store.Queries, in Input) (store.Employee, error) {
	tenantID, _ := db.TenantID(ctx)
	r, err := q.CreateEmployee(ctx, store.CreateEmployeeParams{
		ID: ids.New(), TenantID: tenantID, EmployeeCode: in.EmployeeCode, FirstName: in.FirstName, LastName: in.LastName,
		LegalName: in.LegalName, WorkEmail: in.WorkEmail, PersonalEmail: in.PersonalEmail, Phone: in.Phone,
		DateOfBirth: in.DateOfBirth, Gender: in.Gender, DateOfJoining: in.DateOfJoining, DateOfLeaving: in.DateOfLeaving,
		EmploymentType: in.EmploymentType, Status: in.Status, CompanyID: in.CompanyID, BranchID: in.BranchID,
		DepartmentID: in.DepartmentID, DesignationID: in.DesignationID, ManagerID: in.Manager, Now: s.clock.Now(),
	})
	if err != nil {
		return r, mapErr(err)
	}
	if err := s.audit.Record(ctx, tx, audit.Event{Action: "employee.created", EntityType: "employee", EntityID: r.ID,
		Data: map[string]any{"employee_code": r.EmployeeCode}}); err != nil {
		return r, err
	}
	return r, s.grantManager(ctx, tx, q, in.Manager)
}

// grantManager gives the manager role to someone who now has reports.
func (s *Service) grantManager(ctx context.Context, tx pgx.Tx, q *store.Queries, managerID *uuid.UUID) error {
	if managerID == nil {
		return nil
	}
	m, err := q.GetEmployee(ctx, *managerID)
	if err != nil {
		return mapErr(err)
	}
	if m.UserID == nil {
		return nil
	}
	return s.accounts.EnsureRole(ctx, tx, *m.UserID, authz.RoleManager)
}

// Update replaces an employee's details.
func (s *Service) Update(ctx context.Context, id uuid.UUID, in Input) (out View, err error) {
	if err := in.normalize(s.today()); err != nil {
		return out, err
	}
	err = s.tx(ctx, func(ctx context.Context, tx pgx.Tx, q *store.Queries, v Viewer) error {
		if err := s.policy.CanManage(v.Principal); err != nil {
			return err
		}
		before, err := q.GetEmployeeForUpdate(ctx, id)
		if err != nil {
			return err
		}
		r, err := q.UpdateEmployee(ctx, store.UpdateEmployeeParams{
			ID: id, EmployeeCode: in.EmployeeCode, FirstName: in.FirstName, LastName: in.LastName,
			LegalName: in.LegalName, WorkEmail: in.WorkEmail, PersonalEmail: in.PersonalEmail, Phone: in.Phone,
			DateOfBirth: in.DateOfBirth, Gender: in.Gender, DateOfJoining: in.DateOfJoining, DateOfLeaving: in.DateOfLeaving,
			EmploymentType: in.EmploymentType, Status: in.Status, CompanyID: in.CompanyID, BranchID: in.BranchID,
			DepartmentID: in.DepartmentID, DesignationID: in.DesignationID, ManagerID: in.Manager, Now: s.clock.Now(),
		})
		if err != nil {
			return err
		}
		if err := s.audit.Record(ctx, tx, audit.Event{Action: "employee.updated", EntityType: "employee", EntityID: id,
			Data: map[string]any{"changed": changedFields(before, r)}}); err != nil {
			return err
		}
		if err := s.grantManager(ctx, tx, q, in.Manager); err != nil {
			return err
		}
		// A leaver's login stops working the moment they are marked exited.
		if before.Status != r.Status && r.UserID != nil {
			if err := s.accounts.SetActive(ctx, tx, *r.UserID, r.Status == "active"); err != nil {
				return err
			}
		}
		out, err = s.view(ctx, tx, q, v, r)
		return err
	})
	return out, err
}

// changedFields lists field names (never values) that differ, for the audit log.
func changedFields(a, b store.Employee) []string {
	var out []string
	add := func(name string, changed bool) {
		if changed {
			out = append(out, name)
		}
	}
	eqs := func(x, y *string) bool { return (x == nil && y == nil) || (x != nil && y != nil && *x == *y) }
	eqd := func(x, y *civil.Date) bool { return (x == nil && y == nil) || (x != nil && y != nil && *x == *y) }
	equ := func(x, y *uuid.UUID) bool { return (x == nil && y == nil) || (x != nil && y != nil && *x == *y) }
	add("employee_code", a.EmployeeCode != b.EmployeeCode)
	add("first_name", a.FirstName != b.FirstName)
	add("last_name", a.LastName != b.LastName)
	add("legal_name", !eqs(a.LegalName, b.LegalName))
	add("work_email", !eqs(a.WorkEmail, b.WorkEmail))
	add("personal_email", !eqs(a.PersonalEmail, b.PersonalEmail))
	add("phone", !eqs(a.Phone, b.Phone))
	add("date_of_birth", !eqd(a.DateOfBirth, b.DateOfBirth))
	add("gender", !eqs(a.Gender, b.Gender))
	add("date_of_joining", a.DateOfJoining != b.DateOfJoining)
	add("date_of_leaving", !eqd(a.DateOfLeaving, b.DateOfLeaving))
	add("employment_type", a.EmploymentType != b.EmploymentType)
	add("status", a.Status != b.Status)
	add("company_id", a.CompanyID != b.CompanyID)
	add("branch_id", !equ(a.BranchID, b.BranchID))
	add("department_id", !equ(a.DepartmentID, b.DepartmentID))
	add("designation_id", !equ(a.DesignationID, b.DesignationID))
	add("manager_id", !equ(a.ManagerID, b.ManagerID))
	return out
}

// CreateAccount gives an employee a login using their work email.
// Invite emails an employee a link to set their password, creating their
// login first if they have none. roles apply only when the login is new.
func (s *Service) Invite(ctx context.Context, id uuid.UUID, roles []authz.Role) (out View, err error) {
	err = s.tx(ctx, func(ctx context.Context, tx pgx.Tx, q *store.Queries, v Viewer) error {
		if err := s.policy.CanManage(v.Principal); err != nil {
			return err
		}
		e, err := q.GetEmployeeForUpdate(ctx, id)
		if err != nil {
			return err
		}
		if e.Status != "active" {
			return ErrExited
		}
		if e.UserID == nil {
			if e, err = s.createAccount(ctx, tx, q, v, e, "", roles); err != nil {
				return err
			}
		}
		if err := s.accounts.Invite(ctx, tx, *e.UserID); err != nil {
			return err
		}
		out, err = s.view(ctx, tx, q, v, e)
		return err
	})
	return out, err
}

// CreateAccount gives an employee a login with a password HR chooses, for
// people who can't get the invitation email. Invite is the usual way in.
func (s *Service) CreateAccount(ctx context.Context, id uuid.UUID, password string, roles []authz.Role) (out View, err error) {
	if password == "" {
		return View{}, problem.Validation(problem.FieldError{Field: "password", Code: "required"})
	}
	err = s.tx(ctx, func(ctx context.Context, tx pgx.Tx, q *store.Queries, v Viewer) error {
		if err := s.policy.CanManage(v.Principal); err != nil {
			return err
		}
		e, err := q.GetEmployeeForUpdate(ctx, id)
		if err != nil {
			return err
		}
		if e.Status != "active" {
			return ErrExited
		}
		if e, err = s.createAccount(ctx, tx, q, v, e, password, roles); err != nil {
			return err
		}
		out, err = s.view(ctx, tx, q, v, e)
		return err
	})
	return out, err
}

// SetRoles replaces the roles of an employee's login.
func (s *Service) SetRoles(ctx context.Context, id uuid.UUID, roles []authz.Role) (out View, err error) {
	err = s.tx(ctx, func(ctx context.Context, tx pgx.Tx, q *store.Queries, v Viewer) error {
		if err := s.policy.CanSetRoles(v.Principal); err != nil {
			return err
		}
		e, err := q.GetEmployee(ctx, id)
		if err != nil {
			return err
		}
		if e.UserID == nil {
			return ErrNoAccount
		}
		if *e.UserID == v.UserID && !containsRole(roles, authz.RoleTenantAdmin) {
			return problem.New(http.StatusUnprocessableEntity, "cannot_remove_own_admin", "You cannot remove your own tenant admin role")
		}
		if err := s.accounts.SetRoles(ctx, tx, *e.UserID, roles); err != nil {
			return err
		}
		out, err = s.view(ctx, tx, q, v, e)
		return err
	})
	return out, err
}

func containsRole(roles []authz.Role, r authz.Role) bool {
	for _, x := range roles {
		if x == r {
			return true
		}
	}
	return false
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
	case code == "23505" && constraint == "employees_code_idx":
		return ErrCodeTaken
	case code == "23505" && constraint == "employees_work_email_idx":
		return ErrEmailTaken
	case code == "23505" && constraint == "employees_tenant_id_user_id_key":
		return ErrHasAccount
	case code == "23514" && constraint == "employees_no_cycle":
		return problem.Validation(problem.FieldError{Field: "manager_id", Code: "reporting_cycle"})
	case code == "23514" && strings.Contains(constraint, "check"):
		return problem.Validation(problem.FieldError{Field: "manager_id", Code: "invalid"})
	case code == "23503":
		for _, f := range []string{"company_id", "branch_id", "department_id", "designation_id", "manager_id"} {
			if strings.Contains(constraint, f) {
				return problem.Validation(problem.FieldError{Field: f, Code: "not_found"})
			}
		}
		return problem.Validation()
	}
	return err
}

// Directory is what other modules need about employees, read inside their tx.
type Directory struct{ s *Service }

// Directory returns a read-only view for other modules.
func (s *Service) Directory() Directory { return Directory{s} }

// Person is a minimal employee projection for other modules.
type Person struct {
	ID          uuid.UUID
	UserID      *uuid.UUID
	ManagerID   *uuid.UUID
	Name        string
	CompanyID   uuid.UUID
	BranchID    *uuid.UUID
	DeptID      *uuid.UUID
	DesigID     *uuid.UUID
	Gender      *string
	JoinedOn    civil.Date
	LeftOn      *civil.Date
	Status      string
	Code        string
	WorkEmail   *string
	CreatedAt   time.Time
	Employment  string
	DateOfBirth *civil.Date
}

func person(e store.Employee) Person {
	return Person{ID: e.ID, UserID: e.UserID, ManagerID: e.ManagerID, Name: FullName(e), CompanyID: e.CompanyID,
		BranchID: e.BranchID, DeptID: e.DepartmentID, DesigID: e.DesignationID, Gender: e.Gender, JoinedOn: e.DateOfJoining,
		LeftOn: e.DateOfLeaving, Status: e.Status, Code: e.EmployeeCode, WorkEmail: e.WorkEmail, CreatedAt: e.CreatedAt,
		Employment: e.EmploymentType, DateOfBirth: e.DateOfBirth}
}

// ByUser returns the employee linked to a user.
func (d Directory) ByUser(ctx context.Context, tx pgx.Tx, userID uuid.UUID) (Person, error) {
	e, err := store.New(tx).GetEmployeeByUser(ctx, &userID)
	if db.IsNoRows(err) {
		return Person{}, ErrNoProfile
	}
	return person(e), err
}

// Get returns one employee.
func (d Directory) Get(ctx context.Context, tx pgx.Tx, id uuid.UUID) (Person, error) {
	e, err := store.New(tx).GetEmployee(ctx, id)
	return person(e), mapErr(err)
}

// ByIDs returns employees by id.
func (d Directory) ByIDs(ctx context.Context, tx pgx.Tx, ids []uuid.UUID) (map[uuid.UUID]Person, error) {
	out := map[uuid.UUID]Person{}
	if len(ids) == 0 {
		return out, nil
	}
	rows, err := store.New(tx).GetEmployeesByIDs(ctx, ids)
	for _, r := range rows {
		out[r.ID] = person(r)
	}
	return out, err
}

// Active returns every active employee (for jobs such as accruals).
func (d Directory) Active(ctx context.Context, tx pgx.Tx) ([]Person, error) {
	status := "active"
	rows, err := store.New(tx).ListEmployees(ctx, store.ListEmployeesParams{Status: &status, RowLimit: 1 << 30})
	out := make([]Person, 0, len(rows))
	for _, r := range rows {
		out = append(out, person(r))
	}
	return out, err
}

// ManagerChain returns the managers above an employee, nearest first.
func (d Directory) ManagerChain(ctx context.Context, tx pgx.Tx, id uuid.UUID) ([]Person, error) {
	q := store.New(tx)
	chain, err := q.ManagerChain(ctx, id)
	if err != nil {
		return nil, err
	}
	ids := make([]uuid.UUID, 0, len(chain))
	for _, c := range chain {
		ids = append(ids, c.ID)
	}
	byID, err := d.ByIDs(ctx, tx, ids)
	if err != nil {
		return nil, err
	}
	out := make([]Person, 0, len(chain))
	for _, c := range chain {
		out = append(out, byID[c.ID])
	}
	return out, nil
}

// ReportIDs returns the direct and indirect reports of an employee.
func (d Directory) ReportIDs(ctx context.Context, tx pgx.Tx, id uuid.UUID) ([]uuid.UUID, error) {
	return store.New(tx).ReportTreeIDs(ctx, &id)
}

// LinkUser links an existing login to an employee record (used when the
// tenant's first admin, created at registration, gets an employee record).
func (s *Service) LinkUser(ctx context.Context, id, userID uuid.UUID) error {
	return s.tx(ctx, func(ctx context.Context, tx pgx.Tx, q *store.Queries, v Viewer) error {
		if err := s.policy.CanManage(v.Principal); err != nil {
			return err
		}
		e, err := q.GetEmployeeForUpdate(ctx, id)
		if err != nil {
			return err
		}
		if e.UserID != nil {
			return ErrHasAccount
		}
		if err := q.SetEmployeeUser(ctx, store.SetEmployeeUserParams{ID: id, UserID: &userID, Now: s.clock.Now()}); err != nil {
			return err
		}
		return s.audit.Record(ctx, tx, audit.Event{Action: "employee.account_linked", EntityType: "employee", EntityID: id})
	})
}

// Viewer returns who the principal may see, for other modules' policies.
func (d Directory) Viewer(ctx context.Context, tx pgx.Tx, p authz.Principal) (Viewer, error) {
	return d.s.viewer(ctx, store.New(tx), p)
}

// DirectReports returns the active direct reports of a manager.
func (d Directory) DirectReports(ctx context.Context, tx pgx.Tx, managerID uuid.UUID) ([]uuid.UUID, error) {
	return store.New(tx).DirectReportIDs(ctx, &managerID)
}

// createAccount creates the login for e within tx. Elevated roles need the
// right to set roles.
func (s *Service) createAccount(ctx context.Context, tx pgx.Tx, q *store.Queries, v Viewer, e store.Employee, password string, roles []authz.Role) (store.Employee, error) {
	if len(roles) > 0 && (len(roles) != 1 || roles[0] != authz.RoleEmployee) {
		if err := s.policy.CanSetRoles(v.Principal); err != nil {
			return e, err
		}
	}
	if e.UserID != nil {
		return e, ErrHasAccount
	}
	if e.WorkEmail == nil {
		return e, ErrNeedWorkEmail
	}
	if len(roles) == 0 {
		roles = []authz.Role{authz.RoleEmployee}
	}
	if n, err := q.CountDirectReports(ctx, &e.ID); err != nil {
		return e, err
	} else if n > 0 {
		roles = append(roles, authz.RoleManager)
	}
	acc, err := s.accounts.CreateAccount(ctx, tx, auth.CreateAccountParams{Email: *e.WorkEmail, Password: password, FullName: FullName(e), Roles: roles})
	if err != nil {
		return e, err
	}
	if err := q.SetEmployeeUser(ctx, store.SetEmployeeUserParams{ID: e.ID, UserID: &acc.UserID, Now: s.clock.Now()}); err != nil {
		return e, err
	}
	if err := s.audit.Record(ctx, tx, audit.Event{Action: "employee.account_created", EntityType: "employee", EntityID: e.ID}); err != nil {
		return e, err
	}
	e.UserID = &acc.UserID
	return e, nil
}
