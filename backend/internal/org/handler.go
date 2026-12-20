package org

import (
	"context"

	"github.com/sourcei/ringi/backend/internal/api"
	"github.com/sourcei/ringi/backend/internal/org/store"
	"github.com/sourcei/ringi/backend/internal/platform/civil"
	"github.com/sourcei/ringi/backend/internal/platform/page"
)

// Handler implements the org operations of api.StrictServerInterface.
type Handler struct {
	svc *Service
}

// NewHandler returns the org HTTP handler.
func NewHandler(s *Service) *Handler { return &Handler{svc: s} }

func listParams(cursor *string, limit *int, archived *bool) (ListParams, error) {
	pr, err := page.Parse(cursor, limit)
	return ListParams{Page: pr, IncludeArchived: archived != nil && *archived}, err
}

func companyDTO(c store.Company) api.Company {
	return api.Company{Id: c.ID, Name: c.Name, LegalName: c.LegalName, CountryCode: c.CountryCode, CurrencyCode: c.CurrencyCode,
		Archived: c.ArchivedAt != nil, CreatedAt: c.CreatedAt, UpdatedAt: c.UpdatedAt}
}

func branchDTO(b store.Branch) api.Branch {
	var radius *int
	if b.GeofenceRadiusM != nil {
		v := int(*b.GeofenceRadiusM)
		radius = &v
	}
	return api.Branch{Id: b.ID, CompanyId: b.CompanyID, Name: b.Name, Address: b.Address, TimeZone: b.TimeZone,
		HolidayCalendarId: b.HolidayCalendarID, Latitude: b.Latitude, Longitude: b.Longitude, GeofenceRadiusM: radius, Region: b.Region,
		Archived: b.ArchivedAt != nil, CreatedAt: b.CreatedAt, UpdatedAt: b.UpdatedAt}
}

func departmentDTO(d store.Department) api.Department {
	return api.Department{Id: d.ID, CompanyId: d.CompanyID, ParentId: d.ParentID, Name: d.Name, Archived: d.ArchivedAt != nil, CreatedAt: d.CreatedAt, UpdatedAt: d.UpdatedAt}
}

func designationDTO(d store.Designation) api.Designation {
	return api.Designation{Id: d.ID, Name: d.Name, Grade: d.Grade, Archived: d.ArchivedAt != nil, CreatedAt: d.CreatedAt, UpdatedAt: d.UpdatedAt}
}

func calendarDTO(c store.HolidayCalendar) api.HolidayCalendar {
	off := make([]int, 0, len(c.WeeklyOffDays))
	for _, d := range c.WeeklyOffDays {
		off = append(off, int(d))
	}
	return api.HolidayCalendar{Id: c.ID, Name: c.Name, CountryCode: c.CountryCode, WeeklyOffDays: &off, Archived: c.ArchivedAt != nil, CreatedAt: c.CreatedAt, UpdatedAt: c.UpdatedAt}
}

func holidayDTO(h store.Holiday) api.Holiday {
	regions := h.Regions
	if regions == nil {
		regions = []string{}
	}
	return api.Holiday{Id: h.ID, CalendarId: h.CalendarID, Date: h.Date.API(), Name: h.Name, Optional: h.Optional, Recurring: &h.Recurring, Regions: &regions}
}

func holidayIn(b *api.HolidayInput) HolidayInput {
	in := HolidayInput{Date: civil.FromAPI(b.Date), Name: b.Name, Optional: b.Optional != nil && *b.Optional, Recurring: b.Recurring != nil && *b.Recurring}
	if b.Regions != nil {
		in.Regions = *b.Regions
	}
	return in
}

func mapSlice[T, U any](in []T, f func(T) U) []U {
	out := make([]U, 0, len(in))
	for _, v := range in {
		out = append(out, f(v))
	}
	return out
}

// Companies.

func (h *Handler) ListCompanies(ctx context.Context, r api.ListCompaniesRequestObject) (api.ListCompaniesResponseObject, error) {
	lp, err := listParams(r.Params.Cursor, r.Params.Limit, r.Params.IncludeArchived)
	if err != nil {
		return nil, err
	}
	rows, next, err := h.svc.ListCompanies(ctx, lp)
	if err != nil {
		return nil, err
	}
	return api.ListCompanies200JSONResponse{Items: mapSlice(rows, companyDTO), NextCursor: next}, nil
}

func companyIn(b *api.CompanyInput) CompanyInput {
	return CompanyInput{Name: b.Name, LegalName: b.LegalName, CountryCode: b.CountryCode, CurrencyCode: b.CurrencyCode}
}

func (h *Handler) CreateCompany(ctx context.Context, r api.CreateCompanyRequestObject) (api.CreateCompanyResponseObject, error) {
	c, err := h.svc.CreateCompany(ctx, companyIn(r.Body))
	if err != nil {
		return nil, err
	}
	return api.CreateCompany201JSONResponse(companyDTO(c)), nil
}

func (h *Handler) GetCompany(ctx context.Context, r api.GetCompanyRequestObject) (api.GetCompanyResponseObject, error) {
	c, err := h.svc.GetCompany(ctx, r.Id)
	if err != nil {
		return nil, err
	}
	return api.GetCompany200JSONResponse(companyDTO(c)), nil
}

func (h *Handler) UpdateCompany(ctx context.Context, r api.UpdateCompanyRequestObject) (api.UpdateCompanyResponseObject, error) {
	c, err := h.svc.UpdateCompany(ctx, r.Id, companyIn(r.Body))
	if err != nil {
		return nil, err
	}
	return api.UpdateCompany200JSONResponse(companyDTO(c)), nil
}

func (h *Handler) ArchiveCompany(ctx context.Context, r api.ArchiveCompanyRequestObject) (api.ArchiveCompanyResponseObject, error) {
	if err := h.svc.ArchiveCompany(ctx, r.Id); err != nil {
		return nil, err
	}
	return api.ArchiveCompany204Response{}, nil
}

// Branches.

func (h *Handler) ListBranches(ctx context.Context, r api.ListBranchesRequestObject) (api.ListBranchesResponseObject, error) {
	lp, err := listParams(r.Params.Cursor, r.Params.Limit, r.Params.IncludeArchived)
	if err != nil {
		return nil, err
	}
	lp.CompanyID = r.Params.CompanyId
	rows, next, err := h.svc.ListBranches(ctx, lp)
	if err != nil {
		return nil, err
	}
	return api.ListBranches200JSONResponse{Items: mapSlice(rows, branchDTO), NextCursor: next}, nil
}

func branchIn(b *api.BranchInput) BranchInput {
	var radius *int32
	if b.GeofenceRadiusM != nil {
		v := int32(*b.GeofenceRadiusM)
		radius = &v
	}
	return BranchInput{CompanyID: b.CompanyId, Name: b.Name, Address: b.Address, TimeZone: b.TimeZone, HolidayCalendarID: b.HolidayCalendarId,
		Latitude: b.Latitude, Longitude: b.Longitude, GeofenceRadiusM: radius, Region: b.Region}
}

func (h *Handler) CreateBranch(ctx context.Context, r api.CreateBranchRequestObject) (api.CreateBranchResponseObject, error) {
	b, err := h.svc.CreateBranch(ctx, branchIn(r.Body))
	if err != nil {
		return nil, err
	}
	return api.CreateBranch201JSONResponse(branchDTO(b)), nil
}

func (h *Handler) GetBranch(ctx context.Context, r api.GetBranchRequestObject) (api.GetBranchResponseObject, error) {
	b, err := h.svc.GetBranch(ctx, r.Id)
	if err != nil {
		return nil, err
	}
	return api.GetBranch200JSONResponse(branchDTO(b)), nil
}

func (h *Handler) UpdateBranch(ctx context.Context, r api.UpdateBranchRequestObject) (api.UpdateBranchResponseObject, error) {
	b, err := h.svc.UpdateBranch(ctx, r.Id, branchIn(r.Body))
	if err != nil {
		return nil, err
	}
	return api.UpdateBranch200JSONResponse(branchDTO(b)), nil
}

func (h *Handler) ArchiveBranch(ctx context.Context, r api.ArchiveBranchRequestObject) (api.ArchiveBranchResponseObject, error) {
	if err := h.svc.ArchiveBranch(ctx, r.Id); err != nil {
		return nil, err
	}
	return api.ArchiveBranch204Response{}, nil
}

// Departments.

func (h *Handler) ListDepartments(ctx context.Context, r api.ListDepartmentsRequestObject) (api.ListDepartmentsResponseObject, error) {
	lp, err := listParams(r.Params.Cursor, r.Params.Limit, r.Params.IncludeArchived)
	if err != nil {
		return nil, err
	}
	lp.CompanyID = r.Params.CompanyId
	rows, next, err := h.svc.ListDepartments(ctx, lp)
	if err != nil {
		return nil, err
	}
	return api.ListDepartments200JSONResponse{Items: mapSlice(rows, departmentDTO), NextCursor: next}, nil
}

func departmentIn(b *api.DepartmentInput) DepartmentInput {
	return DepartmentInput{CompanyID: b.CompanyId, ParentID: b.ParentId, Name: b.Name}
}

func (h *Handler) CreateDepartment(ctx context.Context, r api.CreateDepartmentRequestObject) (api.CreateDepartmentResponseObject, error) {
	d, err := h.svc.CreateDepartment(ctx, departmentIn(r.Body))
	if err != nil {
		return nil, err
	}
	return api.CreateDepartment201JSONResponse(departmentDTO(d)), nil
}

func (h *Handler) GetDepartment(ctx context.Context, r api.GetDepartmentRequestObject) (api.GetDepartmentResponseObject, error) {
	d, err := h.svc.GetDepartment(ctx, r.Id)
	if err != nil {
		return nil, err
	}
	return api.GetDepartment200JSONResponse(departmentDTO(d)), nil
}

func (h *Handler) UpdateDepartment(ctx context.Context, r api.UpdateDepartmentRequestObject) (api.UpdateDepartmentResponseObject, error) {
	d, err := h.svc.UpdateDepartment(ctx, r.Id, departmentIn(r.Body))
	if err != nil {
		return nil, err
	}
	return api.UpdateDepartment200JSONResponse(departmentDTO(d)), nil
}

func (h *Handler) ArchiveDepartment(ctx context.Context, r api.ArchiveDepartmentRequestObject) (api.ArchiveDepartmentResponseObject, error) {
	if err := h.svc.ArchiveDepartment(ctx, r.Id); err != nil {
		return nil, err
	}
	return api.ArchiveDepartment204Response{}, nil
}

// Designations.

func (h *Handler) ListDesignations(ctx context.Context, r api.ListDesignationsRequestObject) (api.ListDesignationsResponseObject, error) {
	lp, err := listParams(r.Params.Cursor, r.Params.Limit, r.Params.IncludeArchived)
	if err != nil {
		return nil, err
	}
	rows, next, err := h.svc.ListDesignations(ctx, lp)
	if err != nil {
		return nil, err
	}
	return api.ListDesignations200JSONResponse{Items: mapSlice(rows, designationDTO), NextCursor: next}, nil
}

func (h *Handler) CreateDesignation(ctx context.Context, r api.CreateDesignationRequestObject) (api.CreateDesignationResponseObject, error) {
	d, err := h.svc.CreateDesignation(ctx, DesignationInput{Name: r.Body.Name, Grade: r.Body.Grade})
	if err != nil {
		return nil, err
	}
	return api.CreateDesignation201JSONResponse(designationDTO(d)), nil
}

func (h *Handler) GetDesignation(ctx context.Context, r api.GetDesignationRequestObject) (api.GetDesignationResponseObject, error) {
	d, err := h.svc.GetDesignation(ctx, r.Id)
	if err != nil {
		return nil, err
	}
	return api.GetDesignation200JSONResponse(designationDTO(d)), nil
}

func (h *Handler) UpdateDesignation(ctx context.Context, r api.UpdateDesignationRequestObject) (api.UpdateDesignationResponseObject, error) {
	d, err := h.svc.UpdateDesignation(ctx, r.Id, DesignationInput{Name: r.Body.Name, Grade: r.Body.Grade})
	if err != nil {
		return nil, err
	}
	return api.UpdateDesignation200JSONResponse(designationDTO(d)), nil
}

func (h *Handler) ArchiveDesignation(ctx context.Context, r api.ArchiveDesignationRequestObject) (api.ArchiveDesignationResponseObject, error) {
	if err := h.svc.ArchiveDesignation(ctx, r.Id); err != nil {
		return nil, err
	}
	return api.ArchiveDesignation204Response{}, nil
}

// Holiday calendars.

func (h *Handler) ListHolidayCalendars(ctx context.Context, r api.ListHolidayCalendarsRequestObject) (api.ListHolidayCalendarsResponseObject, error) {
	lp, err := listParams(r.Params.Cursor, r.Params.Limit, r.Params.IncludeArchived)
	if err != nil {
		return nil, err
	}
	rows, next, err := h.svc.ListHolidayCalendars(ctx, lp)
	if err != nil {
		return nil, err
	}
	return api.ListHolidayCalendars200JSONResponse{Items: mapSlice(rows, calendarDTO), NextCursor: next}, nil
}

func (h *Handler) CreateHolidayCalendar(ctx context.Context, r api.CreateHolidayCalendarRequestObject) (api.CreateHolidayCalendarResponseObject, error) {
	c, err := h.svc.CreateHolidayCalendar(ctx, HolidayCalendarInput{Name: r.Body.Name, CountryCode: r.Body.CountryCode, WeeklyOffDays: offDays(r.Body.WeeklyOffDays)})
	if err != nil {
		return nil, err
	}
	return api.CreateHolidayCalendar201JSONResponse(calendarDTO(c)), nil
}

func (h *Handler) GetHolidayCalendar(ctx context.Context, r api.GetHolidayCalendarRequestObject) (api.GetHolidayCalendarResponseObject, error) {
	c, err := h.svc.GetHolidayCalendar(ctx, r.Id)
	if err != nil {
		return nil, err
	}
	return api.GetHolidayCalendar200JSONResponse(calendarDTO(c)), nil
}

func (h *Handler) UpdateHolidayCalendar(ctx context.Context, r api.UpdateHolidayCalendarRequestObject) (api.UpdateHolidayCalendarResponseObject, error) {
	c, err := h.svc.UpdateHolidayCalendar(ctx, r.Id, HolidayCalendarInput{Name: r.Body.Name, CountryCode: r.Body.CountryCode, WeeklyOffDays: offDays(r.Body.WeeklyOffDays)})
	if err != nil {
		return nil, err
	}
	return api.UpdateHolidayCalendar200JSONResponse(calendarDTO(c)), nil
}

func (h *Handler) ArchiveHolidayCalendar(ctx context.Context, r api.ArchiveHolidayCalendarRequestObject) (api.ArchiveHolidayCalendarResponseObject, error) {
	if err := h.svc.ArchiveHolidayCalendar(ctx, r.Id); err != nil {
		return nil, err
	}
	return api.ArchiveHolidayCalendar204Response{}, nil
}

func (h *Handler) ListHolidays(ctx context.Context, r api.ListHolidaysRequestObject) (api.ListHolidaysResponseObject, error) {
	rows, err := h.svc.ListHolidays(ctx, r.Id, r.Params.Year)
	if err != nil {
		return nil, err
	}
	return api.ListHolidays200JSONResponse{Items: mapSlice(rows, holidayDTO)}, nil
}

func (h *Handler) CreateHoliday(ctx context.Context, r api.CreateHolidayRequestObject) (api.CreateHolidayResponseObject, error) {
	hd, err := h.svc.CreateHoliday(ctx, r.Id, holidayIn(r.Body))
	if err != nil {
		return nil, err
	}
	return api.CreateHoliday201JSONResponse(holidayDTO(hd)), nil
}

func (h *Handler) UpdateHoliday(ctx context.Context, r api.UpdateHolidayRequestObject) (api.UpdateHolidayResponseObject, error) {
	hd, err := h.svc.UpdateHoliday(ctx, r.Id, r.HolidayId, holidayIn(r.Body))
	if err != nil {
		return nil, err
	}
	return api.UpdateHoliday200JSONResponse(holidayDTO(hd)), nil
}

// GetMyHolidays handles GET /me/holidays.
func (h *Handler) GetMyHolidays(ctx context.Context, r api.GetMyHolidaysRequestObject) (api.GetMyHolidaysResponseObject, error) {
	mine, err := h.svc.MyHolidaysBetween(ctx, civil.FromAPI(r.Params.From), civil.FromAPI(r.Params.To))
	if err != nil {
		return nil, err
	}
	out := api.GetMyHolidays200JSONResponse{Items: make([]api.HolidayOccurrence, 0, len(mine.Items))}
	if mine.CalendarName != "" {
		out.CalendarName = &mine.CalendarName
	}
	for _, x := range mine.Items {
		out.Items = append(out.Items, api.HolidayOccurrence{HolidayId: x.ID, Date: x.Date.API(), Name: x.Name, Optional: x.Optional})
	}
	return out, nil
}

func (h *Handler) DeleteHoliday(ctx context.Context, r api.DeleteHolidayRequestObject) (api.DeleteHolidayResponseObject, error) {
	if err := h.svc.DeleteHoliday(ctx, r.Id, r.HolidayId); err != nil {
		return nil, err
	}
	return api.DeleteHoliday204Response{}, nil
}

func offDays(in *[]int) []int16 {
	if in == nil {
		return nil
	}
	out := make([]int16, 0, len(*in))
	for _, d := range *in {
		out = append(out, int16(d))
	}
	return out
}
