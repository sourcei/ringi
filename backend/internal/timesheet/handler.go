package timesheet

import (
	"context"

	"github.com/sourcei/ringi/backend/internal/api"
	"github.com/sourcei/ringi/backend/internal/platform/civil"
	"github.com/sourcei/ringi/backend/internal/platform/page"
	"github.com/sourcei/ringi/backend/internal/timesheet/store"
)

// Handler implements the timesheet operations of api.StrictServerInterface.
type Handler struct{ svc *Service }

// NewHandler returns the timesheet HTTP handler.
func NewHandler(s *Service) *Handler { return &Handler{svc: s} }

func listParams(cursor *string, limit *int, archived *bool) (ListParams, error) {
	pg, err := page.Parse(cursor, limit)
	return ListParams{Page: pg, IncludeArchived: archived != nil && *archived}, err
}

func clientDTO(c store.Client) api.Client {
	return api.Client{Id: c.ID, Name: c.Name, Archived: c.ArchivedAt != nil, CreatedAt: c.CreatedAt, UpdatedAt: c.UpdatedAt}
}

func minutesPtr(v *int32) *api.Minutes {
	if v == nil {
		return nil
	}
	m := int(*v)
	return &m
}

func projectDTO(p Project) api.Project {
	return api.Project{Id: p.ID, Name: p.Name, Key: p.Key, TrackTime: p.TrackTime, Code: p.Code, Description: p.Description, ClientId: p.ClientID, ClientName: p.ClientName,
		BudgetMinutes: minutesPtr(p.BudgetMinutes), Archived: p.ArchivedAt != nil, CreatedAt: p.CreatedAt, UpdatedAt: p.UpdatedAt}
}

func taskDTO(t store.ProjectTask) api.ProjectTask {
	return api.ProjectTask{Id: t.ID, ProjectId: t.ProjectID, Name: t.Name, Billable: t.Billable, Archived: t.ArchivedAt != nil}
}

func tasksDTO(ts []store.ProjectTask) []api.ProjectTask {
	out := make([]api.ProjectTask, 0, len(ts))
	for _, t := range ts {
		out = append(out, taskDTO(t))
	}
	return out
}

func detailDTO(d ProjectDetail) api.ProjectDetail {
	p := projectDTO(d.Project)
	out := api.ProjectDetail{Id: p.Id, Name: p.Name, Key: p.Key, TrackTime: p.TrackTime, Code: p.Code, Description: p.Description, ClientId: p.ClientId, ClientName: p.ClientName,
		BudgetMinutes: p.BudgetMinutes, Archived: p.Archived, CreatedAt: p.CreatedAt, UpdatedAt: p.UpdatedAt, Tasks: tasksDTO(d.Tasks),
		Members: make([]api.ProjectMember, 0, len(d.Members))}
	for _, m := range d.Members {
		x := memberDTO(m.Person)
		x.Lead = &m.Lead
		out.Members = append(out.Members, x)
	}
	return out
}

func memberDTO(p Person) api.ProjectMember {
	x := api.ProjectMember{EmployeeId: p.ID, EmployeeName: p.Name}
	if p.Code != "" {
		x.EmployeeCode = &p.Code
	}
	return x
}

func projectInput(b api.ProjectInput) ProjectInput {
	in := ProjectInput{Name: b.Name, Key: b.Key, TrackTime: b.TrackTime, Code: b.Code, Description: b.Description, ClientID: b.ClientId}
	if b.BudgetMinutes != nil {
		v := int32(*b.BudgetMinutes)
		in.BudgetMinutes = &v
	}
	return in
}

func summaryDTO(s Summary) api.TimesheetSummary {
	return api.TimesheetSummary{Id: s.ID, EmployeeId: s.EmployeeID, EmployeeName: s.EmployeeName, WeekStart: s.WeekStart.API(),
		Status: api.TimesheetStatus(s.Status), LoggedMinutes: s.Logged, BillableMinutes: s.Billable, Warnings: s.Warnings,
		SubmittedAt: s.SubmittedAt, ApprovalId: s.ApprovalID}
}

func pageDTO(items []Summary, next *string) api.TimesheetPage {
	out := api.TimesheetPage{Items: make([]api.TimesheetSummary, 0, len(items)), NextCursor: next}
	for _, s := range items {
		out.Items = append(out.Items, summaryDTO(s))
	}
	return out
}

func sheetDTO(sh Sheet) api.Timesheet {
	s := summaryDTO(sh.Summary)
	out := api.Timesheet{Id: s.Id, EmployeeId: s.EmployeeId, EmployeeName: s.EmployeeName, WeekStart: s.WeekStart, Status: s.Status,
		LoggedMinutes: s.LoggedMinutes, BillableMinutes: s.BillableMinutes, Warnings: s.Warnings, SubmittedAt: s.SubmittedAt, ApprovalId: s.ApprovalId,
		WeekEnd: sh.WeekEnd.API(), DecisionNote: sh.DecisionNote, DecidedAt: sh.DecidedAt,
		Entries: make([]api.TimesheetEntry, 0, len(sh.Entries)), Days: make([]api.TimesheetDay, 0, len(sh.Days))}
	for _, e := range sh.Entries {
		out.Entries = append(out.Entries, api.TimesheetEntry{TaskId: e.TaskID, TaskName: e.TaskName, ProjectId: e.ProjectID, ProjectName: e.ProjectName,
			ClientName: e.ClientName, Billable: e.Billable, Date: e.WorkDate.API(), Minutes: int(e.Minutes), Note: e.Note,
			TodoTitles: titlesPtr(sh.TodoTitles[entryKey(e.TaskID, e.WorkDate)])})
	}
	for _, d := range sh.Days {
		day := api.TimesheetDay{Date: d.Date.API(), LoggedMinutes: d.Logged, AttendedMinutes: d.Attended, HolidayName: d.HolidayName}
		if d.AttStatus != nil {
			st := api.AttendanceStatus(*d.AttStatus)
			day.AttendanceStatus = &st
		}
		if d.Warning != nil {
			w := api.TimesheetDayWarning(*d.Warning)
			day.Warning = &w
		}
		out.Days = append(out.Days, day)
	}
	return out
}

func titlesPtr(t []string) *[]string {
	if len(t) == 0 {
		return nil
	}
	return &t
}

// --- Clients -----------------------------------------------------------------

// ListClients implements api.StrictServerInterface.
func (h *Handler) ListClients(ctx context.Context, r api.ListClientsRequestObject) (api.ListClientsResponseObject, error) {
	lp, err := listParams(r.Params.Cursor, r.Params.Limit, r.Params.IncludeArchived)
	if err != nil {
		return nil, err
	}
	rows, next, err := h.svc.ListClients(ctx, lp)
	if err != nil {
		return nil, err
	}
	out := api.ListClients200JSONResponse{Items: make([]api.Client, 0, len(rows)), NextCursor: next}
	for _, c := range rows {
		out.Items = append(out.Items, clientDTO(c))
	}
	return out, nil
}

// CreateClient implements api.StrictServerInterface.
func (h *Handler) CreateClient(ctx context.Context, r api.CreateClientRequestObject) (api.CreateClientResponseObject, error) {
	c, err := h.svc.CreateClient(ctx, r.Body.Name)
	if err != nil {
		return nil, err
	}
	return api.CreateClient201JSONResponse(clientDTO(c)), nil
}

// UpdateClient implements api.StrictServerInterface.
func (h *Handler) UpdateClient(ctx context.Context, r api.UpdateClientRequestObject) (api.UpdateClientResponseObject, error) {
	c, err := h.svc.UpdateClient(ctx, r.Id, r.Body.Name)
	if err != nil {
		return nil, err
	}
	return api.UpdateClient200JSONResponse(clientDTO(c)), nil
}

// ArchiveClient implements api.StrictServerInterface.
func (h *Handler) ArchiveClient(ctx context.Context, r api.ArchiveClientRequestObject) (api.ArchiveClientResponseObject, error) {
	if err := h.svc.ArchiveClient(ctx, r.Id); err != nil {
		return nil, err
	}
	return api.ArchiveClient204Response{}, nil
}

// --- Projects ----------------------------------------------------------------

// ListProjects implements api.StrictServerInterface.
func (h *Handler) ListProjects(ctx context.Context, r api.ListProjectsRequestObject) (api.ListProjectsResponseObject, error) {
	lp, err := listParams(r.Params.Cursor, r.Params.Limit, r.Params.IncludeArchived)
	if err != nil {
		return nil, err
	}
	rows, next, err := h.svc.ListProjects(ctx, lp)
	if err != nil {
		return nil, err
	}
	out := api.ListProjects200JSONResponse{Items: make([]api.Project, 0, len(rows)), NextCursor: next}
	for _, p := range rows {
		out.Items = append(out.Items, projectDTO(p))
	}
	return out, nil
}

// CreateProject implements api.StrictServerInterface.
func (h *Handler) CreateProject(ctx context.Context, r api.CreateProjectRequestObject) (api.CreateProjectResponseObject, error) {
	d, err := h.svc.CreateProject(ctx, projectInput(*r.Body))
	if err != nil {
		return nil, err
	}
	return api.CreateProject201JSONResponse(detailDTO(d)), nil
}

// GetProject implements api.StrictServerInterface.
func (h *Handler) GetProject(ctx context.Context, r api.GetProjectRequestObject) (api.GetProjectResponseObject, error) {
	d, err := h.svc.GetProject(ctx, r.Id)
	if err != nil {
		return nil, err
	}
	return api.GetProject200JSONResponse(detailDTO(d)), nil
}

// UpdateProject implements api.StrictServerInterface.
func (h *Handler) UpdateProject(ctx context.Context, r api.UpdateProjectRequestObject) (api.UpdateProjectResponseObject, error) {
	d, err := h.svc.UpdateProject(ctx, r.Id, projectInput(*r.Body))
	if err != nil {
		return nil, err
	}
	return api.UpdateProject200JSONResponse(detailDTO(d)), nil
}

// ArchiveProject implements api.StrictServerInterface.
func (h *Handler) ArchiveProject(ctx context.Context, r api.ArchiveProjectRequestObject) (api.ArchiveProjectResponseObject, error) {
	if err := h.svc.ArchiveProject(ctx, r.Id); err != nil {
		return nil, err
	}
	return api.ArchiveProject204Response{}, nil
}

// SetProjectMembers implements api.StrictServerInterface.
func (h *Handler) SetProjectMembers(ctx context.Context, r api.SetProjectMembersRequestObject) (api.SetProjectMembersResponseObject, error) {
	d, err := h.svc.SetMembers(ctx, r.Id, r.Body.EmployeeIds, r.Body.LeadIds)
	if err != nil {
		return nil, err
	}
	return api.SetProjectMembers200JSONResponse(detailDTO(d)), nil
}

// CreateProjectTask implements api.StrictServerInterface.
func (h *Handler) CreateProjectTask(ctx context.Context, r api.CreateProjectTaskRequestObject) (api.CreateProjectTaskResponseObject, error) {
	t, err := h.svc.CreateTask(ctx, r.Id, TaskInput{Name: r.Body.Name, Billable: r.Body.Billable})
	if err != nil {
		return nil, err
	}
	return api.CreateProjectTask201JSONResponse(taskDTO(t)), nil
}

// UpdateProjectTask implements api.StrictServerInterface.
func (h *Handler) UpdateProjectTask(ctx context.Context, r api.UpdateProjectTaskRequestObject) (api.UpdateProjectTaskResponseObject, error) {
	t, err := h.svc.UpdateTask(ctx, r.Id, TaskInput{Name: r.Body.Name, Billable: r.Body.Billable})
	if err != nil {
		return nil, err
	}
	return api.UpdateProjectTask200JSONResponse(taskDTO(t)), nil
}

// ArchiveProjectTask implements api.StrictServerInterface.
func (h *Handler) ArchiveProjectTask(ctx context.Context, r api.ArchiveProjectTaskRequestObject) (api.ArchiveProjectTaskResponseObject, error) {
	if err := h.svc.ArchiveTask(ctx, r.Id); err != nil {
		return nil, err
	}
	return api.ArchiveProjectTask204Response{}, nil
}

// ListMyProjects implements api.StrictServerInterface.
func (h *Handler) ListMyProjects(ctx context.Context, _ api.ListMyProjectsRequestObject) (api.ListMyProjectsResponseObject, error) {
	rows, err := h.svc.MyProjects(ctx)
	if err != nil {
		return nil, err
	}
	out := api.ListMyProjects200JSONResponse{Items: make([]api.MyProject, 0, len(rows))}
	for _, p := range rows {
		out.Items = append(out.Items, api.MyProject{Id: p.Project.ID, Name: p.Project.Name, Code: p.Project.Code, ClientName: p.Project.ClientName, Tasks: tasksDTO(p.Tasks)})
	}
	return out, nil
}

// --- Timesheets --------------------------------------------------------------

// ListMyTimesheets implements api.StrictServerInterface.
func (h *Handler) ListMyTimesheets(ctx context.Context, r api.ListMyTimesheetsRequestObject) (api.ListMyTimesheetsResponseObject, error) {
	pg, err := page.Parse(r.Params.Cursor, r.Params.Limit)
	if err != nil {
		return nil, err
	}
	items, next, err := h.svc.ListMyTimesheets(ctx, pg)
	if err != nil {
		return nil, err
	}
	return api.ListMyTimesheets200JSONResponse(pageDTO(items, next)), nil
}

// GetMyTimesheet implements api.StrictServerInterface.
func (h *Handler) GetMyTimesheet(ctx context.Context, r api.GetMyTimesheetRequestObject) (api.GetMyTimesheetResponseObject, error) {
	sh, err := h.svc.MyTimesheet(ctx, civil.FromAPI(r.WeekStart))
	if err != nil {
		return nil, err
	}
	return api.GetMyTimesheet200JSONResponse(sheetDTO(sh)), nil
}

// SaveMyTimesheet implements api.StrictServerInterface.
func (h *Handler) SaveMyTimesheet(ctx context.Context, r api.SaveMyTimesheetRequestObject) (api.SaveMyTimesheetResponseObject, error) {
	in := make([]EntryInput, 0, len(r.Body.Entries))
	for _, e := range r.Body.Entries {
		in = append(in, EntryInput{TaskID: e.TaskId, Date: civil.FromAPI(e.Date), Minutes: e.Minutes, Note: e.Note})
	}
	sh, err := h.svc.SaveMyTimesheet(ctx, civil.FromAPI(r.WeekStart), in)
	if err != nil {
		return nil, err
	}
	return api.SaveMyTimesheet200JSONResponse(sheetDTO(sh)), nil
}

// SubmitMyTimesheet implements api.StrictServerInterface.
func (h *Handler) SubmitMyTimesheet(ctx context.Context, r api.SubmitMyTimesheetRequestObject) (api.SubmitMyTimesheetResponseObject, error) {
	sh, err := h.svc.SubmitMyTimesheet(ctx, civil.FromAPI(r.WeekStart))
	if err != nil {
		return nil, err
	}
	return api.SubmitMyTimesheet200JSONResponse(sheetDTO(sh)), nil
}

// WithdrawMyTimesheet implements api.StrictServerInterface.
func (h *Handler) WithdrawMyTimesheet(ctx context.Context, r api.WithdrawMyTimesheetRequestObject) (api.WithdrawMyTimesheetResponseObject, error) {
	sh, err := h.svc.WithdrawMyTimesheet(ctx, civil.FromAPI(r.WeekStart))
	if err != nil {
		return nil, err
	}
	return api.WithdrawMyTimesheet200JSONResponse(sheetDTO(sh)), nil
}

// ListTeamTimesheets implements api.StrictServerInterface.
func (h *Handler) ListTeamTimesheets(ctx context.Context, r api.ListTeamTimesheetsRequestObject) (api.ListTeamTimesheetsResponseObject, error) {
	pg, err := page.Parse(r.Params.Cursor, r.Params.Limit)
	if err != nil {
		return nil, err
	}
	items, next, err := h.svc.TeamTimesheets(ctx, civil.FromAPI(r.Params.WeekStart), pg)
	if err != nil {
		return nil, err
	}
	return api.ListTeamTimesheets200JSONResponse(pageDTO(items, next)), nil
}

// GetTimesheet implements api.StrictServerInterface.
func (h *Handler) GetTimesheet(ctx context.Context, r api.GetTimesheetRequestObject) (api.GetTimesheetResponseObject, error) {
	sh, err := h.svc.GetTimesheet(ctx, r.Id)
	if err != nil {
		return nil, err
	}
	return api.GetTimesheet200JSONResponse(sheetDTO(sh)), nil
}

// --- To-dos ------------------------------------------------------------------

func todoDTO(t Todo) api.Todo {
	out := api.Todo{Id: t.ID, Title: t.Title, Note: t.Note, Day: t.Day.API(), DueDate: civil.APIPtr(t.DueDate), ProjectId: t.ProjectID,
		ProjectName: t.ProjectName, TaskId: t.TaskID, TaskName: t.TaskName, Status: api.TodoStatus(t.Status), DoneAt: t.DoneAt,
		LoggedMinutes: t.Logged, Logs: make([]api.TodoLog, 0, len(t.Logs)), CreatedAt: t.CreatedAt, UpdatedAt: t.UpdatedAt}
	if t.EstimateMinutes != nil {
		e := int(*t.EstimateMinutes)
		out.EstimateMinutes = &e
	}
	for _, l := range t.Logs {
		out.Logs = append(out.Logs, api.TodoLog{TaskId: l.TaskID, Date: l.Date.API(), Minutes: l.Minutes, WeekStart: l.WeekStart.API(), LoggedAt: l.LoggedAt})
	}
	return out
}

func todosDTO(ts []Todo) []api.Todo {
	out := make([]api.Todo, 0, len(ts))
	for _, t := range ts {
		out = append(out, todoDTO(t))
	}
	return out
}

// GetMyTodos implements api.StrictServerInterface.
func (h *Handler) GetMyTodos(ctx context.Context, r api.GetMyTodosRequestObject) (api.GetMyTodosResponseObject, error) {
	d, err := h.svc.MyTodos(ctx, civil.FromAPIPtr(r.Params.Day))
	if err != nil {
		return nil, err
	}
	return api.GetMyTodos200JSONResponse{Day: d.Day.API(), Today: d.Today.API(), Items: todosDTO(d.Items), CarriedOver: todosDTO(d.Carried)}, nil
}

// CreateMyTodo implements api.StrictServerInterface.
func (h *Handler) CreateMyTodo(ctx context.Context, r api.CreateMyTodoRequestObject) (api.CreateMyTodoResponseObject, error) {
	b := r.Body
	t, err := h.svc.CreateMyTodo(ctx, TodoInput{Title: b.Title, Note: b.Note, Day: civil.FromAPI(b.Day), DueDate: civil.FromAPIPtr(b.DueDate),
		Estimate: b.EstimateMinutes, ProjectID: b.ProjectId, TaskID: b.TaskId})
	if err != nil {
		return nil, err
	}
	return api.CreateMyTodo201JSONResponse(todoDTO(t)), nil
}

// UpdateMyTodo implements api.StrictServerInterface.
func (h *Handler) UpdateMyTodo(ctx context.Context, r api.UpdateMyTodoRequestObject) (api.UpdateMyTodoResponseObject, error) {
	b := r.Body
	t, err := h.svc.UpdateMyTodo(ctx, r.Id, TodoInput{Title: b.Title, Note: b.Note, Day: civil.FromAPI(b.Day), DueDate: civil.FromAPIPtr(b.DueDate),
		Estimate: b.EstimateMinutes, ProjectID: b.ProjectId, TaskID: b.TaskId}, b.Done)
	if err != nil {
		return nil, err
	}
	return api.UpdateMyTodo200JSONResponse(todoDTO(t)), nil
}

// ReorderMyTodos implements api.StrictServerInterface.
func (h *Handler) ReorderMyTodos(ctx context.Context, r api.ReorderMyTodosRequestObject) (api.ReorderMyTodosResponseObject, error) {
	if err := h.svc.ReorderMyTodos(ctx, civil.FromAPI(r.Body.Day), r.Body.Ids); err != nil {
		return nil, err
	}
	return api.ReorderMyTodos204Response{}, nil
}

// DeleteMyTodo implements api.StrictServerInterface.
func (h *Handler) DeleteMyTodo(ctx context.Context, r api.DeleteMyTodoRequestObject) (api.DeleteMyTodoResponseObject, error) {
	if err := h.svc.DeleteMyTodo(ctx, r.Id); err != nil {
		return nil, err
	}
	return api.DeleteMyTodo204Response{}, nil
}

// LogMyTodo implements api.StrictServerInterface.
func (h *Handler) LogMyTodo(ctx context.Context, r api.LogMyTodoRequestObject) (api.LogMyTodoResponseObject, error) {
	t, err := h.svc.LogMyTodo(ctx, r.Id, TodoLogInput{Minutes: r.Body.Minutes, TaskID: r.Body.TaskId, Date: civil.FromAPIPtr(r.Body.Date)})
	if err != nil {
		return nil, err
	}
	return api.LogMyTodo200JSONResponse(todoDTO(t)), nil
}

// SearchProjectCandidates implements api.StrictServerInterface.
func (h *Handler) SearchProjectCandidates(ctx context.Context, r api.SearchProjectCandidatesRequestObject) (api.SearchProjectCandidatesResponseObject, error) {
	q := ""
	if r.Params.Q != nil {
		q = *r.Params.Q
	}
	people, err := h.svc.Candidates(ctx, r.Id, q)
	if err != nil {
		return nil, err
	}
	out := api.SearchProjectCandidates200JSONResponse{Items: make([]api.ProjectMember, 0, len(people))}
	for _, p := range people {
		out.Items = append(out.Items, memberDTO(p))
	}
	return out, nil
}
