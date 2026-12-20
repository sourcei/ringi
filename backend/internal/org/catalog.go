package org

import (
	"context"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/sourcei/ringi/backend/internal/org/store"
	"github.com/sourcei/ringi/backend/internal/platform/civil"
)

// Catalog is a snapshot of the organisation structure, used by other modules
// to show names and to resolve names (CSV import) without reading org tables.
type Catalog struct {
	Companies    map[uuid.UUID]store.Company
	Branches     map[uuid.UUID]store.Branch
	Departments  map[uuid.UUID]store.Department
	Designations map[uuid.UUID]store.Designation
}

const catalogLimit = 10000

// Catalog loads the active organisation structure within tx.
func (s *Service) Catalog(ctx context.Context, tx pgx.Tx) (Catalog, error) {
	q := store.New(tx)
	c := Catalog{Companies: map[uuid.UUID]store.Company{}, Branches: map[uuid.UUID]store.Branch{},
		Departments: map[uuid.UUID]store.Department{}, Designations: map[uuid.UUID]store.Designation{}}
	companies, err := q.ListCompanies(ctx, store.ListCompaniesParams{IncludeArchived: true, RowLimit: catalogLimit})
	if err != nil {
		return c, err
	}
	for _, r := range companies {
		c.Companies[r.ID] = r
	}
	branches, err := q.ListBranches(ctx, store.ListBranchesParams{IncludeArchived: true, RowLimit: catalogLimit})
	if err != nil {
		return c, err
	}
	for _, r := range branches {
		c.Branches[r.ID] = r
	}
	depts, err := q.ListDepartments(ctx, store.ListDepartmentsParams{IncludeArchived: true, RowLimit: catalogLimit})
	if err != nil {
		return c, err
	}
	for _, r := range depts {
		c.Departments[r.ID] = r
	}
	desigs, err := q.ListDesignations(ctx, store.ListDesignationsParams{IncludeArchived: true, RowLimit: catalogLimit})
	if err != nil {
		return c, err
	}
	for _, r := range desigs {
		c.Designations[r.ID] = r
	}
	return c, nil
}

// CompanyByName finds an active company by case-insensitive name.
func (c Catalog) CompanyByName(name string) (uuid.UUID, bool) {
	for id, r := range c.Companies {
		if r.ArchivedAt == nil && strings.EqualFold(r.Name, strings.TrimSpace(name)) {
			return id, true
		}
	}
	return uuid.Nil, false
}

// BranchByName finds an active branch of a company by name.
func (c Catalog) BranchByName(companyID uuid.UUID, name string) (uuid.UUID, bool) {
	for id, r := range c.Branches {
		if r.ArchivedAt == nil && r.CompanyID == companyID && strings.EqualFold(r.Name, strings.TrimSpace(name)) {
			return id, true
		}
	}
	return uuid.Nil, false
}

// DepartmentByName finds an active department of a company by name.
func (c Catalog) DepartmentByName(companyID uuid.UUID, name string) (uuid.UUID, bool) {
	for id, r := range c.Departments {
		if r.ArchivedAt == nil && r.CompanyID == companyID && strings.EqualFold(r.Name, strings.TrimSpace(name)) {
			return id, true
		}
	}
	return uuid.Nil, false
}

// DesignationByName finds an active designation by name.
func (c Catalog) DesignationByName(name string) (uuid.UUID, bool) {
	for id, r := range c.Designations {
		if r.ArchivedAt == nil && strings.EqualFold(r.Name, strings.TrimSpace(name)) {
			return id, true
		}
	}
	return uuid.Nil, false
}

// BranchInfo is what other modules need about a branch.
type BranchInfo struct {
	ID                uuid.UUID
	TimeZone          string
	HolidayCalendarID *uuid.UUID
	Latitude          *float64
	Longitude         *float64
	GeofenceRadiusM   *int32
}

// Branch returns branch details within tx.
func (s *Service) Branch(ctx context.Context, tx pgx.Tx, id uuid.UUID) (BranchInfo, error) {
	b, err := store.New(tx).GetBranch(ctx, id)
	if err != nil {
		return BranchInfo{}, mapErr(err)
	}
	return BranchInfo{ID: b.ID, TimeZone: b.TimeZone, HolidayCalendarID: b.HolidayCalendarID, Latitude: b.Latitude, Longitude: b.Longitude, GeofenceRadiusM: b.GeofenceRadiusM}, nil
}

// WeeklyOffDays returns a calendar's weekly off days (ISO weekdays).
func (s *Service) WeeklyOffDays(ctx context.Context, tx pgx.Tx, calendarID uuid.UUID) ([]int, error) {
	c, err := store.New(tx).GetHolidayCalendar(ctx, calendarID)
	if err != nil {
		return nil, err
	}
	out := make([]int, 0, len(c.WeeklyOffDays))
	for _, d := range c.WeeklyOffDays {
		out = append(out, int(d))
	}
	return out, nil
}

// Holiday is a holiday in a calendar.
type Holiday struct {
	ID         uuid.UUID
	CalendarID uuid.UUID
	Date       civil.Date
	Name       string
	Optional   bool
	recurring  bool
}
