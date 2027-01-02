package planner

import (
	"context"

	"github.com/sourcei/ringi/backend/internal/api"
	"github.com/sourcei/ringi/backend/internal/platform/civil"
	"github.com/sourcei/ringi/backend/internal/platform/page"
)

// Handler implements the planner operations of api.StrictServerInterface.
type Handler struct{ svc *Service }

// NewHandler returns the planner HTTP handler.
func NewHandler(s *Service) *Handler { return &Handler{svc: s} }

func intPtr(v *int32) *int {
	if v == nil {
		return nil
	}
	x := int(*v)
	return &x
}

func int32Ptr(v *int) *int32 {
	if v == nil {
		return nil
	}
	x := int32(*v)
	return &x
}

func projectDTO(p Project) api.Project {
	return api.Project{Id: p.ID, Key: p.Key, Name: p.Name, TrackTime: p.TrackTime, Code: p.Code, Description: p.Description, ClientId: p.ClientID,
		ClientName: p.ClientName, BudgetMinutes: intPtr(p.BudgetMinutes), Archived: p.ArchivedAt != nil, CreatedAt: p.CreatedAt, UpdatedAt: p.UpdatedAt}
}

func issueDTO(i Issue) api.Issue {
	r := i.Row
	return api.Issue{Id: r.ID, Key: i.Key, Number: int(r.Number), ProjectId: r.ProjectID, Title: r.Title, Description: r.Description,
		Type: api.IssueType(r.Type), Priority: api.IssuePriority(r.Priority), ColumnId: r.ColumnID, AssigneeId: r.AssigneeID, AssigneeName: i.AssigneeName,
		ReporterId: r.ReporterID, ReporterName: i.ReporterName, DueDate: civil.APIPtr(r.DueDate), EstimateMinutes: intPtr(r.EstimateMinutes),
		Labels: r.Labels, CanDelete: i.CanDelete, CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt, ClosedAt: r.ClosedAt}
}

func issuesDTO(is []Issue) []api.Issue {
	out := make([]api.Issue, 0, len(is))
	for _, i := range is {
		out = append(out, issueDTO(i))
	}
	return out
}

func boardDTO(b Board) api.Board {
	out := api.Board{Project: projectDTO(b.Access.Project), CanManage: b.Access.Lead, Issues: issuesDTO(b.Issues),
		Columns: make([]api.BoardColumn, 0, len(b.Columns)), Members: make([]api.ProjectMember, 0, len(b.Members))}
	for _, c := range b.Columns {
		out.Columns = append(out.Columns, api.BoardColumn{Id: c.ID, Name: c.Name, Category: api.ColumnCategory(c.Category)})
	}
	for _, m := range b.Members {
		x := api.ProjectMember{EmployeeId: m.ID, EmployeeName: m.Name, Lead: &m.Lead}
		if m.Code != "" {
			x.EmployeeCode = &m.Code
		}
		out.Members = append(out.Members, x)
	}
	return out
}

// ListPlannerProjects implements api.StrictServerInterface.
func (h *Handler) ListPlannerProjects(ctx context.Context, r api.ListPlannerProjectsRequestObject) (api.ListPlannerProjectsResponseObject, error) {
	pg, err := page.Parse(r.Params.Cursor, r.Params.Limit)
	if err != nil {
		return nil, err
	}
	rows, next, canCreate, err := h.svc.ListProjects(ctx, r.Params.IncludeArchived != nil && *r.Params.IncludeArchived, pg)
	if err != nil {
		return nil, err
	}
	out := api.ListPlannerProjects200JSONResponse{Items: make([]api.Project, 0, len(rows)), NextCursor: next, CanCreate: canCreate}
	for _, p := range rows {
		out.Items = append(out.Items, projectDTO(p))
	}
	return out, nil
}

// GetBoard implements api.StrictServerInterface.
func (h *Handler) GetBoard(ctx context.Context, r api.GetBoardRequestObject) (api.GetBoardResponseObject, error) {
	b, err := h.svc.GetBoard(ctx, r.Id)
	if err != nil {
		return nil, err
	}
	return api.GetBoard200JSONResponse(boardDTO(b)), nil
}

// SetBoardColumns implements api.StrictServerInterface.
func (h *Handler) SetBoardColumns(ctx context.Context, r api.SetBoardColumnsRequestObject) (api.SetBoardColumnsResponseObject, error) {
	in := make([]ColumnInput, 0, len(r.Body.Columns))
	for _, c := range r.Body.Columns {
		in = append(in, ColumnInput{ID: c.Id, Name: c.Name, Category: string(c.Category)})
	}
	b, err := h.svc.SetColumns(ctx, r.Id, in)
	if err != nil {
		return nil, err
	}
	return api.SetBoardColumns200JSONResponse(boardDTO(b)), nil
}

// ListIssues implements api.StrictServerInterface.
func (h *Handler) ListIssues(ctx context.Context, r api.ListIssuesRequestObject) (api.ListIssuesResponseObject, error) {
	p := r.Params
	pg, err := page.Parse(p.Cursor, p.Limit)
	if err != nil {
		return nil, err
	}
	f := IssueFilter{ColumnID: p.ColumnId, AssigneeID: p.AssigneeId, Type: (*string)(p.Type), Priority: (*string)(p.Priority), Label: p.Label,
		OpenOnly: p.OpenOnly != nil && *p.OpenOnly, Page: pg}
	if p.Q != nil {
		f.Query = *p.Q
	}
	rows, next, err := h.svc.ListIssues(ctx, r.Id, f)
	if err != nil {
		return nil, err
	}
	return api.ListIssues200JSONResponse{Items: issuesDTO(rows), NextCursor: next}, nil
}

func labels(l *[]string) []string {
	if l == nil {
		return nil
	}
	return *l
}

// CreateIssue implements api.StrictServerInterface.
func (h *Handler) CreateIssue(ctx context.Context, r api.CreateIssueRequestObject) (api.CreateIssueResponseObject, error) {
	b := r.Body
	i, err := h.svc.CreateIssue(ctx, r.Id, IssueInput{Title: b.Title, Description: b.Description, Type: string(b.Type), Priority: string(b.Priority),
		AssigneeID: b.AssigneeId, DueDate: civil.FromAPIPtr(b.DueDate), Estimate: int32Ptr(b.EstimateMinutes), Labels: labels(b.Labels), ColumnID: b.ColumnId})
	if err != nil {
		return nil, err
	}
	return api.CreateIssue201JSONResponse(issueDTO(i)), nil
}

// GetIssue implements api.StrictServerInterface.
func (h *Handler) GetIssue(ctx context.Context, r api.GetIssueRequestObject) (api.GetIssueResponseObject, error) {
	i, err := h.svc.GetIssue(ctx, r.Id)
	if err != nil {
		return nil, err
	}
	return api.GetIssue200JSONResponse(issueDTO(i)), nil
}

// UpdateIssue implements api.StrictServerInterface.
func (h *Handler) UpdateIssue(ctx context.Context, r api.UpdateIssueRequestObject) (api.UpdateIssueResponseObject, error) {
	b := r.Body
	i, err := h.svc.UpdateIssue(ctx, r.Id, IssueInput{Title: b.Title, Description: b.Description, Type: string(b.Type), Priority: string(b.Priority),
		AssigneeID: b.AssigneeId, DueDate: civil.FromAPIPtr(b.DueDate), Estimate: int32Ptr(b.EstimateMinutes), Labels: labels(b.Labels)})
	if err != nil {
		return nil, err
	}
	return api.UpdateIssue200JSONResponse(issueDTO(i)), nil
}

// MoveIssue implements api.StrictServerInterface.
func (h *Handler) MoveIssue(ctx context.Context, r api.MoveIssueRequestObject) (api.MoveIssueResponseObject, error) {
	i, err := h.svc.MoveIssue(ctx, r.Id, r.Body.ColumnId, r.Body.BeforeId)
	if err != nil {
		return nil, err
	}
	return api.MoveIssue200JSONResponse(issueDTO(i)), nil
}

// DeleteIssue implements api.StrictServerInterface.
func (h *Handler) DeleteIssue(ctx context.Context, r api.DeleteIssueRequestObject) (api.DeleteIssueResponseObject, error) {
	if err := h.svc.DeleteIssue(ctx, r.Id); err != nil {
		return nil, err
	}
	return api.DeleteIssue204Response{}, nil
}
