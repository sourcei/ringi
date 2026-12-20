// Package org owns companies, branches, departments, designations and holiday
// calendars.
package org

import (
	"context"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/sourcei/ringi/backend/internal/audit"
	"github.com/sourcei/ringi/backend/internal/org/store"
	"github.com/sourcei/ringi/backend/internal/platform/authz"
	"github.com/sourcei/ringi/backend/internal/platform/civil"
	"github.com/sourcei/ringi/backend/internal/platform/clock"
	"github.com/sourcei/ringi/backend/internal/platform/db"
	"github.com/sourcei/ringi/backend/internal/platform/ids"
	"github.com/sourcei/ringi/backend/internal/platform/page"
	"github.com/sourcei/ringi/backend/internal/platform/problem"
)

// Errors.
var (
	ErrNotFound  = problem.New(http.StatusNotFound, "not_found", "Not found")
	ErrNameTaken = problem.New(http.StatusConflict, "name_taken", "That name is already in use")
)

// Auditor records audit events.
type Auditor interface {
	Record(ctx context.Context, tx pgx.Tx, e audit.Event) error
}

// Service manages organisation structure.
type Service struct {
	self   Self
	db     *db.DB
	clock  clock.Clock
	audit  Auditor
	policy Policy
}

// NewService returns an org service.
func NewService(d *db.DB, c clock.Clock, a Auditor) *Service {
	return &Service{db: d, clock: c, audit: a}
}

// ListParams are common list options.
type ListParams struct {
	Page            page.Request
	IncludeArchived bool
	CompanyID       *uuid.UUID
}

func (s *Service) read(ctx context.Context, fn func(ctx context.Context, q *store.Queries) error) error {
	p, err := authz.MustFromContext(ctx)
	if err != nil {
		return err
	}
	if err := s.policy.CanRead(p); err != nil {
		return err
	}
	return s.db.InTx(ctx, p.TenantID, func(ctx context.Context, tx pgx.Tx) error {
		return fn(ctx, store.New(tx))
	})
}

func (s *Service) write(ctx context.Context, fn func(ctx context.Context, tx pgx.Tx, q *store.Queries, now time.Time) error) error {
	p, err := authz.MustFromContext(ctx)
	if err != nil {
		return err
	}
	if err := s.policy.CanManage(p); err != nil {
		return err
	}
	return s.db.InTx(ctx, p.TenantID, func(ctx context.Context, tx pgx.Tx) error {
		return mapErr(fn(ctx, tx, store.New(tx), s.clock.Now()))
	})
}

func (s *Service) record(ctx context.Context, tx pgx.Tx, action, entity string, id uuid.UUID, name string) error {
	return s.audit.Record(ctx, tx, audit.Event{Action: "org." + entity + "." + action, EntityType: entity, EntityID: id, Data: map[string]any{"name": name}})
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
	case code == "23505" && strings.HasSuffix(constraint, "_name_idx"):
		return ErrNameTaken
	case code == "23505" && constraint == "holidays_calendar_id_date_key":
		return problem.New(http.StatusConflict, "holiday_exists", "There is already a holiday on that date")
	case code == "23503":
		return problem.Validation(problem.FieldError{Field: fkField(constraint), Code: "not_found"})
	}
	return err
}

func fkField(constraint string) string {
	for _, f := range []string{"company_id", "holiday_calendar_id", "parent_id", "calendar_id"} {
		if strings.Contains(constraint, f) {
			return f
		}
	}
	return ""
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

// --- Companies ---------------------------------------------------------------

// CompanyInput is the writable part of a company.
type CompanyInput struct {
	Name, CountryCode, CurrencyCode string
	LegalName                       *string
}

// ListCompanies lists companies.
func (s *Service) ListCompanies(ctx context.Context, lp ListParams) (rows []store.Company, next *string, err error) {
	key, after := lp.Page.AfterKey()
	err = s.read(ctx, func(ctx context.Context, q *store.Queries) error {
		rows, err = q.ListCompanies(ctx, store.ListCompaniesParams{IncludeArchived: lp.IncludeArchived, AfterKey: key, AfterID: after, RowLimit: lp.Page.Fetch()})
		return err
	})
	rows, next = page.Trim(lp.Page, rows, func(r store.Company) (string, uuid.UUID) { return strings.ToLower(r.Name), r.ID })
	return rows, next, err
}

// GetCompany returns a company.
func (s *Service) GetCompany(ctx context.Context, id uuid.UUID) (c store.Company, err error) {
	err = s.read(ctx, func(ctx context.Context, q *store.Queries) error {
		c, err = q.GetCompany(ctx, id)
		return mapErr(err)
	})
	return c, err
}

// CreateCompany creates a company.
func (s *Service) CreateCompany(ctx context.Context, in CompanyInput) (c store.Company, err error) {
	err = s.write(ctx, func(ctx context.Context, tx pgx.Tx, q *store.Queries, now time.Time) error {
		tenantID, _ := db.TenantID(ctx)
		c, err = q.CreateCompany(ctx, store.CreateCompanyParams{ID: ids.New(), TenantID: tenantID, Name: strings.TrimSpace(in.Name),
			LegalName: trimPtr(in.LegalName), CountryCode: in.CountryCode, CurrencyCode: in.CurrencyCode, Now: now})
		if err != nil {
			return err
		}
		return s.record(ctx, tx, "created", "company", c.ID, c.Name)
	})
	return c, err
}

// UpdateCompany replaces a company's details.
func (s *Service) UpdateCompany(ctx context.Context, id uuid.UUID, in CompanyInput) (c store.Company, err error) {
	err = s.write(ctx, func(ctx context.Context, tx pgx.Tx, q *store.Queries, now time.Time) error {
		c, err = q.UpdateCompany(ctx, store.UpdateCompanyParams{ID: id, Name: strings.TrimSpace(in.Name), LegalName: trimPtr(in.LegalName),
			CountryCode: in.CountryCode, CurrencyCode: in.CurrencyCode, Now: now})
		if err != nil {
			return err
		}
		return s.record(ctx, tx, "updated", "company", c.ID, c.Name)
	})
	return c, err
}

// ArchiveCompany archives a company.
func (s *Service) ArchiveCompany(ctx context.Context, id uuid.UUID) error {
	return s.write(ctx, func(ctx context.Context, tx pgx.Tx, q *store.Queries, now time.Time) error {
		n, err := q.ArchiveCompany(ctx, store.ArchiveCompanyParams{ID: id, Now: now})
		if err != nil {
			return err
		}
		if n == 0 {
			return ErrNotFound
		}
		return s.record(ctx, tx, "archived", "company", id, "")
	})
}

// --- Branches ----------------------------------------------------------------

// BranchInput is the writable part of a branch.
type BranchInput struct {
	CompanyID           uuid.UUID
	Name, TimeZone      string
	Address             *string
	HolidayCalendarID   *uuid.UUID
	Latitude, Longitude *float64
	GeofenceRadiusM     *int32
	Region              *string
}

func (in BranchInput) validate() error {
	var fields []problem.FieldError
	if _, err := time.LoadLocation(in.TimeZone); err != nil || in.TimeZone == "" {
		fields = append(fields, problem.FieldError{Field: "time_zone", Code: "invalid_time_zone"})
	}
	if (in.Latitude == nil) != (in.Longitude == nil) {
		fields = append(fields, problem.FieldError{Field: "longitude", Code: "location_incomplete"})
	}
	if in.GeofenceRadiusM != nil && in.Latitude == nil {
		fields = append(fields, problem.FieldError{Field: "geofence_radius_m", Code: "location_required"})
	}
	if len(fields) > 0 {
		return problem.Validation(fields...)
	}
	return nil
}

// ListBranches lists branches.
func (s *Service) ListBranches(ctx context.Context, lp ListParams) (rows []store.Branch, next *string, err error) {
	key, after := lp.Page.AfterKey()
	err = s.read(ctx, func(ctx context.Context, q *store.Queries) error {
		rows, err = q.ListBranches(ctx, store.ListBranchesParams{IncludeArchived: lp.IncludeArchived, CompanyID: lp.CompanyID, AfterKey: key, AfterID: after, RowLimit: lp.Page.Fetch()})
		return err
	})
	rows, next = page.Trim(lp.Page, rows, func(r store.Branch) (string, uuid.UUID) { return strings.ToLower(r.Name), r.ID })
	return rows, next, err
}

// GetBranch returns a branch.
func (s *Service) GetBranch(ctx context.Context, id uuid.UUID) (b store.Branch, err error) {
	err = s.read(ctx, func(ctx context.Context, q *store.Queries) error {
		b, err = q.GetBranch(ctx, id)
		return mapErr(err)
	})
	return b, err
}

// CreateBranch creates a branch.
func (s *Service) CreateBranch(ctx context.Context, in BranchInput) (b store.Branch, err error) {
	if err := in.validate(); err != nil {
		return b, err
	}
	err = s.write(ctx, func(ctx context.Context, tx pgx.Tx, q *store.Queries, now time.Time) error {
		tenantID, _ := db.TenantID(ctx)
		b, err = q.CreateBranch(ctx, store.CreateBranchParams{ID: ids.New(), TenantID: tenantID, CompanyID: in.CompanyID, Name: strings.TrimSpace(in.Name),
			Address: trimPtr(in.Address), TimeZone: in.TimeZone, HolidayCalendarID: in.HolidayCalendarID, Latitude: in.Latitude,
			Longitude: in.Longitude, GeofenceRadiusM: in.GeofenceRadiusM, Region: trimPtr(in.Region), Now: now})
		if err != nil {
			return err
		}
		return s.record(ctx, tx, "created", "branch", b.ID, b.Name)
	})
	return b, err
}

// UpdateBranch replaces a branch's details.
func (s *Service) UpdateBranch(ctx context.Context, id uuid.UUID, in BranchInput) (b store.Branch, err error) {
	if err := in.validate(); err != nil {
		return b, err
	}
	err = s.write(ctx, func(ctx context.Context, tx pgx.Tx, q *store.Queries, now time.Time) error {
		b, err = q.UpdateBranch(ctx, store.UpdateBranchParams{ID: id, CompanyID: in.CompanyID, Name: strings.TrimSpace(in.Name),
			Address: trimPtr(in.Address), TimeZone: in.TimeZone, HolidayCalendarID: in.HolidayCalendarID, Latitude: in.Latitude,
			Longitude: in.Longitude, GeofenceRadiusM: in.GeofenceRadiusM, Region: trimPtr(in.Region), Now: now})
		if err != nil {
			return err
		}
		return s.record(ctx, tx, "updated", "branch", b.ID, b.Name)
	})
	return b, err
}

// ArchiveBranch archives a branch.
func (s *Service) ArchiveBranch(ctx context.Context, id uuid.UUID) error {
	return s.write(ctx, func(ctx context.Context, tx pgx.Tx, q *store.Queries, now time.Time) error {
		n, err := q.ArchiveBranch(ctx, store.ArchiveBranchParams{ID: id, Now: now})
		if err != nil {
			return err
		}
		if n == 0 {
			return ErrNotFound
		}
		return s.record(ctx, tx, "archived", "branch", id, "")
	})
}

// --- Departments -------------------------------------------------------------

// DepartmentInput is the writable part of a department.
type DepartmentInput struct {
	CompanyID uuid.UUID
	ParentID  *uuid.UUID
	Name      string
}

// ListDepartments lists departments.
func (s *Service) ListDepartments(ctx context.Context, lp ListParams) (rows []store.Department, next *string, err error) {
	key, after := lp.Page.AfterKey()
	err = s.read(ctx, func(ctx context.Context, q *store.Queries) error {
		rows, err = q.ListDepartments(ctx, store.ListDepartmentsParams{IncludeArchived: lp.IncludeArchived, CompanyID: lp.CompanyID, AfterKey: key, AfterID: after, RowLimit: lp.Page.Fetch()})
		return err
	})
	rows, next = page.Trim(lp.Page, rows, func(r store.Department) (string, uuid.UUID) { return strings.ToLower(r.Name), r.ID })
	return rows, next, err
}

// GetDepartment returns a department.
func (s *Service) GetDepartment(ctx context.Context, id uuid.UUID) (d store.Department, err error) {
	err = s.read(ctx, func(ctx context.Context, q *store.Queries) error {
		d, err = q.GetDepartment(ctx, id)
		return mapErr(err)
	})
	return d, err
}

// CreateDepartment creates a department.
func (s *Service) CreateDepartment(ctx context.Context, in DepartmentInput) (d store.Department, err error) {
	err = s.write(ctx, func(ctx context.Context, tx pgx.Tx, q *store.Queries, now time.Time) error {
		tenantID, _ := db.TenantID(ctx)
		d, err = q.CreateDepartment(ctx, store.CreateDepartmentParams{ID: ids.New(), TenantID: tenantID, CompanyID: in.CompanyID, ParentID: in.ParentID, Name: strings.TrimSpace(in.Name), Now: now})
		if err != nil {
			return err
		}
		return s.record(ctx, tx, "created", "department", d.ID, d.Name)
	})
	return d, err
}

// UpdateDepartment replaces a department's details.
func (s *Service) UpdateDepartment(ctx context.Context, id uuid.UUID, in DepartmentInput) (d store.Department, err error) {
	if in.ParentID != nil && *in.ParentID == id {
		return d, problem.Validation(problem.FieldError{Field: "parent_id", Code: "invalid"})
	}
	err = s.write(ctx, func(ctx context.Context, tx pgx.Tx, q *store.Queries, now time.Time) error {
		d, err = q.UpdateDepartment(ctx, store.UpdateDepartmentParams{ID: id, CompanyID: in.CompanyID, ParentID: in.ParentID, Name: strings.TrimSpace(in.Name), Now: now})
		if err != nil {
			return err
		}
		return s.record(ctx, tx, "updated", "department", d.ID, d.Name)
	})
	return d, err
}

// ArchiveDepartment archives a department.
func (s *Service) ArchiveDepartment(ctx context.Context, id uuid.UUID) error {
	return s.write(ctx, func(ctx context.Context, tx pgx.Tx, q *store.Queries, now time.Time) error {
		n, err := q.ArchiveDepartment(ctx, store.ArchiveDepartmentParams{ID: id, Now: now})
		if err != nil {
			return err
		}
		if n == 0 {
			return ErrNotFound
		}
		return s.record(ctx, tx, "archived", "department", id, "")
	})
}

// --- Designations ------------------------------------------------------------

// DesignationInput is the writable part of a designation.
type DesignationInput struct {
	Name  string
	Grade *string
}

// ListDesignations lists designations.
func (s *Service) ListDesignations(ctx context.Context, lp ListParams) (rows []store.Designation, next *string, err error) {
	key, after := lp.Page.AfterKey()
	err = s.read(ctx, func(ctx context.Context, q *store.Queries) error {
		rows, err = q.ListDesignations(ctx, store.ListDesignationsParams{IncludeArchived: lp.IncludeArchived, AfterKey: key, AfterID: after, RowLimit: lp.Page.Fetch()})
		return err
	})
	rows, next = page.Trim(lp.Page, rows, func(r store.Designation) (string, uuid.UUID) { return strings.ToLower(r.Name), r.ID })
	return rows, next, err
}

// GetDesignation returns a designation.
func (s *Service) GetDesignation(ctx context.Context, id uuid.UUID) (d store.Designation, err error) {
	err = s.read(ctx, func(ctx context.Context, q *store.Queries) error {
		d, err = q.GetDesignation(ctx, id)
		return mapErr(err)
	})
	return d, err
}

// CreateDesignation creates a designation.
func (s *Service) CreateDesignation(ctx context.Context, in DesignationInput) (d store.Designation, err error) {
	err = s.write(ctx, func(ctx context.Context, tx pgx.Tx, q *store.Queries, now time.Time) error {
		tenantID, _ := db.TenantID(ctx)
		d, err = q.CreateDesignation(ctx, store.CreateDesignationParams{ID: ids.New(), TenantID: tenantID, Name: strings.TrimSpace(in.Name), Grade: trimPtr(in.Grade), Now: now})
		if err != nil {
			return err
		}
		return s.record(ctx, tx, "created", "designation", d.ID, d.Name)
	})
	return d, err
}

// UpdateDesignation replaces a designation's details.
func (s *Service) UpdateDesignation(ctx context.Context, id uuid.UUID, in DesignationInput) (d store.Designation, err error) {
	err = s.write(ctx, func(ctx context.Context, tx pgx.Tx, q *store.Queries, now time.Time) error {
		d, err = q.UpdateDesignation(ctx, store.UpdateDesignationParams{ID: id, Name: strings.TrimSpace(in.Name), Grade: trimPtr(in.Grade), Now: now})
		if err != nil {
			return err
		}
		return s.record(ctx, tx, "updated", "designation", d.ID, d.Name)
	})
	return d, err
}

// ArchiveDesignation archives a designation.
func (s *Service) ArchiveDesignation(ctx context.Context, id uuid.UUID) error {
	return s.write(ctx, func(ctx context.Context, tx pgx.Tx, q *store.Queries, now time.Time) error {
		n, err := q.ArchiveDesignation(ctx, store.ArchiveDesignationParams{ID: id, Now: now})
		if err != nil {
			return err
		}
		if n == 0 {
			return ErrNotFound
		}
		return s.record(ctx, tx, "archived", "designation", id, "")
	})
}

// --- Holiday calendars ---------------------------------------------------------

// HolidayCalendarInput is the writable part of a holiday calendar.
type HolidayCalendarInput struct {
	Name        string
	CountryCode *string
	// WeeklyOffDays are ISO weekdays; nil means Saturday and Sunday.
	WeeklyOffDays []int16
}

func (in HolidayCalendarInput) offDays() []int16 {
	if in.WeeklyOffDays == nil {
		return []int16{6, 7}
	}
	out := slices.Clone(in.WeeklyOffDays)
	slices.Sort(out)
	return slices.Compact(out)
}

// ListHolidayCalendars lists holiday calendars.
func (s *Service) ListHolidayCalendars(ctx context.Context, lp ListParams) (rows []store.HolidayCalendar, next *string, err error) {
	key, after := lp.Page.AfterKey()
	err = s.read(ctx, func(ctx context.Context, q *store.Queries) error {
		rows, err = q.ListHolidayCalendars(ctx, store.ListHolidayCalendarsParams{IncludeArchived: lp.IncludeArchived, AfterKey: key, AfterID: after, RowLimit: lp.Page.Fetch()})
		return err
	})
	rows, next = page.Trim(lp.Page, rows, func(r store.HolidayCalendar) (string, uuid.UUID) { return strings.ToLower(r.Name), r.ID })
	return rows, next, err
}

// GetHolidayCalendar returns a holiday calendar.
func (s *Service) GetHolidayCalendar(ctx context.Context, id uuid.UUID) (c store.HolidayCalendar, err error) {
	err = s.read(ctx, func(ctx context.Context, q *store.Queries) error {
		c, err = q.GetHolidayCalendar(ctx, id)
		return mapErr(err)
	})
	return c, err
}

// CreateHolidayCalendar creates a holiday calendar.
func (s *Service) CreateHolidayCalendar(ctx context.Context, in HolidayCalendarInput) (c store.HolidayCalendar, err error) {
	err = s.write(ctx, func(ctx context.Context, tx pgx.Tx, q *store.Queries, now time.Time) error {
		tenantID, _ := db.TenantID(ctx)
		c, err = q.CreateHolidayCalendar(ctx, store.CreateHolidayCalendarParams{ID: ids.New(), TenantID: tenantID, Name: strings.TrimSpace(in.Name), CountryCode: in.CountryCode, WeeklyOffDays: in.offDays(), Now: now})
		if err != nil {
			return err
		}
		return s.record(ctx, tx, "created", "holiday_calendar", c.ID, c.Name)
	})
	return c, err
}

// UpdateHolidayCalendar replaces a holiday calendar's details.
func (s *Service) UpdateHolidayCalendar(ctx context.Context, id uuid.UUID, in HolidayCalendarInput) (c store.HolidayCalendar, err error) {
	err = s.write(ctx, func(ctx context.Context, tx pgx.Tx, q *store.Queries, now time.Time) error {
		c, err = q.UpdateHolidayCalendar(ctx, store.UpdateHolidayCalendarParams{ID: id, Name: strings.TrimSpace(in.Name), CountryCode: in.CountryCode, WeeklyOffDays: in.offDays(), Now: now})
		if err != nil {
			return err
		}
		return s.record(ctx, tx, "updated", "holiday_calendar", c.ID, c.Name)
	})
	return c, err
}

// ArchiveHolidayCalendar archives a holiday calendar.
func (s *Service) ArchiveHolidayCalendar(ctx context.Context, id uuid.UUID) error {
	return s.write(ctx, func(ctx context.Context, tx pgx.Tx, q *store.Queries, now time.Time) error {
		n, err := q.ArchiveHolidayCalendar(ctx, store.ArchiveHolidayCalendarParams{ID: id, Now: now})
		if err != nil {
			return err
		}
		if n == 0 {
			return ErrNotFound
		}
		return s.record(ctx, tx, "archived", "holiday_calendar", id, "")
	})
}

// ListHolidays lists a calendar's holidays.
func (s *Service) ListHolidays(ctx context.Context, calendarID uuid.UUID, year *int) (rows []store.Holiday, err error) {
	err = s.read(ctx, func(ctx context.Context, q *store.Queries) error {
		if _, err := q.GetHolidayCalendar(ctx, calendarID); err != nil {
			return mapErr(err)
		}
		var y *int32
		if year != nil {
			v := int32(*year)
			y = &v
		}
		rows, err = q.ListHolidays(ctx, store.ListHolidaysParams{CalendarID: calendarID, Year: y})
		return err
	})
	return rows, err
}

// HolidayInput is the writable part of a holiday.
type HolidayInput struct {
	Date      civil.Date
	Name      string
	Optional  bool
	Recurring bool
	Regions   []string
}

// CreateHoliday adds a holiday.
func (s *Service) CreateHoliday(ctx context.Context, calendarID uuid.UUID, in HolidayInput) (h store.Holiday, err error) {
	err = s.write(ctx, func(ctx context.Context, tx pgx.Tx, q *store.Queries, now time.Time) error {
		if _, err := q.GetHolidayCalendar(ctx, calendarID); err != nil {
			return err
		}
		tenantID, _ := db.TenantID(ctx)
		h, err = q.CreateHoliday(ctx, store.CreateHolidayParams{ID: ids.New(), TenantID: tenantID, CalendarID: calendarID, Date: in.Date,
			Name: strings.TrimSpace(in.Name), Optional: in.Optional, Recurring: in.Recurring, Regions: normalizeRegions(in.Regions), Now: now})
		if err != nil {
			return err
		}
		return s.record(ctx, tx, "created", "holiday", h.ID, h.Name)
	})
	return h, err
}

// UpdateHoliday changes a holiday. Leave already approved isn't recounted.
func (s *Service) UpdateHoliday(ctx context.Context, calendarID, id uuid.UUID, in HolidayInput) (h store.Holiday, err error) {
	err = s.write(ctx, func(ctx context.Context, tx pgx.Tx, q *store.Queries, now time.Time) error {
		h, err = q.UpdateHoliday(ctx, store.UpdateHolidayParams{ID: id, CalendarID: calendarID, Date: in.Date,
			Name: strings.TrimSpace(in.Name), Optional: in.Optional, Recurring: in.Recurring, Regions: normalizeRegions(in.Regions), Now: now})
		if err != nil {
			return err
		}
		return s.record(ctx, tx, "updated", "holiday", h.ID, h.Name)
	})
	return h, err
}

// DeleteHoliday removes a holiday.
func (s *Service) DeleteHoliday(ctx context.Context, calendarID, id uuid.UUID) error {
	return s.write(ctx, func(ctx context.Context, tx pgx.Tx, q *store.Queries, now time.Time) error {
		n, err := q.DeleteHoliday(ctx, store.DeleteHolidayParams{ID: id, CalendarID: calendarID})
		if err != nil {
			return err
		}
		if n == 0 {
			return ErrNotFound
		}
		return s.record(ctx, tx, "deleted", "holiday", id, "")
	})
}
