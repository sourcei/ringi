package workflow

import (
	"context"
	"errors"

	"github.com/google/uuid"

	"github.com/sourcei/ringi/backend/internal/api"
	"github.com/sourcei/ringi/backend/internal/platform/problem"
)

// HTTPHandler implements the approval operations of api.StrictServerInterface.
type HTTPHandler struct {
	engine *Engine
}

// NewHandler returns the approvals HTTP handler.
func NewHandler(e *Engine) *HTTPHandler { return &HTTPHandler{engine: e} }

func stepDTO(s StepView) api.WorkflowStep {
	out := api.WorkflowStep{Resolver: api.WorkflowStepResolver(s.Resolver), EmployeeId: s.EmployeeID}
	if s.ManagerLevel > 0 {
		l := s.ManagerLevel
		out.ManagerLevel = &l
	}
	if s.Role != "" {
		r := api.WorkflowStepRole(s.Role)
		out.Role = &r
	}
	if s.EmployeeName != "" {
		n := s.EmployeeName
		out.EmployeeName = &n
	}
	return out
}

// InstanceDTO maps an approval to the API.
func InstanceDTO(i Instance) api.ApprovalInstance {
	out := api.ApprovalInstance{Id: i.ID, RequestType: i.RequestType, SubjectId: i.SubjectID, EmployeeId: i.EmployeeID, EmployeeName: i.EmployeeName,
		Status: api.ApprovalInstanceStatus(i.Status), CurrentStep: i.CurrentStep, Summary: i.Summary, CreatedAt: i.CreatedAt, DecidedAt: i.DecidedAt,
		Steps: make([]api.WorkflowStep, 0, len(i.Steps)), Tasks: make([]api.ApprovalTask, 0, len(i.Tasks))}
	for _, s := range i.Steps {
		out.Steps = append(out.Steps, stepDTO(s))
	}
	for _, t := range i.Tasks {
		out.Tasks = append(out.Tasks, api.ApprovalTask{Id: t.ID, Step: t.Step, AssigneeName: t.AssigneeName, Status: api.ApprovalTaskStatus(t.Status),
			Origin: api.ApprovalTaskOrigin(t.Origin), Comment: t.Comment, CreatedAt: t.CreatedAt, DecidedAt: t.DecidedAt})
	}
	return out
}

func (h *HTTPHandler) ListInbox(ctx context.Context, _ api.ListInboxRequestObject) (api.ListInboxResponseObject, error) {
	tasks, err := h.engine.Inbox(ctx)
	if err != nil {
		return nil, err
	}
	items := make([]api.InboxTask, 0, len(tasks))
	for _, t := range tasks {
		items = append(items, api.InboxTask{Id: t.ID, ApprovalId: t.ApprovalID, RequestType: t.RequestType, EmployeeId: t.EmployeeID,
			EmployeeName: t.EmployeeName, Summary: t.Summary, Step: t.Step, TotalSteps: t.TotalSteps, Origin: api.InboxTaskOrigin(t.Origin),
			CreatedAt: t.CreatedAt, DueAt: t.DueAt})
	}
	return api.ListInbox200JSONResponse{Items: items}, nil
}

func (h *HTTPHandler) ApproveTask(ctx context.Context, r api.ApproveTaskRequestObject) (api.ApproveTaskResponseObject, error) {
	var comment *string
	if r.Body != nil && r.Body.Note != nil && *r.Body.Note != "" {
		comment = r.Body.Note
	}
	i, err := h.engine.Decide(ctx, r.Id, true, comment)
	if err != nil {
		return nil, err
	}
	return api.ApproveTask200JSONResponse(InstanceDTO(i)), nil
}

// BulkApproveTasks approves each task in its own transaction, so a task that
// fails (already decided, not the caller's) doesn't undo the others.
func (h *HTTPHandler) BulkApproveTasks(ctx context.Context, r api.BulkApproveTasksRequestObject) (api.BulkApproveTasksResponseObject, error) {
	var note *string
	if r.Body.Note != nil && *r.Body.Note != "" {
		note = r.Body.Note
	}
	out := api.BulkApproveResult{Results: make([]api.BulkApproveItem, 0, len(r.Body.TaskIds))}
	seen := map[uuid.UUID]bool{}
	for _, id := range r.Body.TaskIds {
		if seen[id] {
			continue
		}
		seen[id] = true
		_, err := h.engine.Decide(ctx, id, true, note)
		res := api.BulkApproveItem{TaskId: id, Ok: err == nil}
		if err != nil {
			var pe *problem.Error
			if !errors.As(err, &pe) {
				return nil, err // infrastructure failure: report it, don't hide it per task
			}
			code := pe.Code
			res.Code = &code
		}
		out.Results = append(out.Results, res)
	}
	return api.BulkApproveTasks200JSONResponse(out), nil
}

func (h *HTTPHandler) RejectTask(ctx context.Context, r api.RejectTaskRequestObject) (api.RejectTaskResponseObject, error) {
	i, err := h.engine.Decide(ctx, r.Id, false, &r.Body.Comment)
	if err != nil {
		return nil, err
	}
	return api.RejectTask200JSONResponse(InstanceDTO(i)), nil
}

func (h *HTTPHandler) DelegateTask(ctx context.Context, r api.DelegateTaskRequestObject) (api.DelegateTaskResponseObject, error) {
	i, err := h.engine.Delegate(ctx, r.Id, r.Body.EmployeeId, r.Body.Comment)
	if err != nil {
		return nil, err
	}
	return api.DelegateTask200JSONResponse(InstanceDTO(i)), nil
}

func (h *HTTPHandler) GetApproval(ctx context.Context, r api.GetApprovalRequestObject) (api.GetApprovalResponseObject, error) {
	i, err := h.engine.Get(ctx, r.Id)
	if err != nil {
		return nil, err
	}
	return api.GetApproval200JSONResponse(InstanceDTO(i)), nil
}

func definitionDTO(d Definition) api.WorkflowDefinition {
	out := api.WorkflowDefinition{RequestType: d.RequestType, Name: d.Name, Customised: d.Customised, Steps: make([]api.WorkflowStep, 0, len(d.Steps))}
	if d.EscalateAfterHours != nil {
		h := int(*d.EscalateAfterHours)
		out.EscalateAfterHours = &h
	}
	for _, s := range d.Steps {
		out.Steps = append(out.Steps, stepDTO(s))
	}
	return out
}

func (h *HTTPHandler) ListWorkflowDefinitions(ctx context.Context, _ api.ListWorkflowDefinitionsRequestObject) (api.ListWorkflowDefinitionsResponseObject, error) {
	defs, err := h.engine.Definitions(ctx)
	if err != nil {
		return nil, err
	}
	items := make([]api.WorkflowDefinition, 0, len(defs))
	for _, d := range defs {
		items = append(items, definitionDTO(d))
	}
	return api.ListWorkflowDefinitions200JSONResponse{Items: items}, nil
}

func (h *HTTPHandler) SetWorkflowDefinition(ctx context.Context, r api.SetWorkflowDefinitionRequestObject) (api.SetWorkflowDefinitionResponseObject, error) {
	in := DefinitionInput{Name: r.Body.Name}
	if r.Body.EscalateAfterHours != nil {
		v := int32(*r.Body.EscalateAfterHours)
		in.EscalateAfterHours = &v
	}
	for _, s := range r.Body.Steps {
		si := StepInput{Resolver: string(s.Resolver), EmployeeID: s.EmployeeId}
		if s.ManagerLevel != nil {
			si.ManagerLevel = *s.ManagerLevel
		}
		if s.Role != nil {
			si.Role = string(*s.Role)
		}
		in.Steps = append(in.Steps, si)
	}
	d, err := h.engine.SetDefinition(ctx, r.RequestType, in)
	if err != nil {
		return nil, err
	}
	return api.SetWorkflowDefinition200JSONResponse(definitionDTO(d)), nil
}
