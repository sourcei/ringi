// Package workflow is the shared approval engine (rule 8). Modules register a
// request type with default steps and callbacks; the engine routes requests
// through ordered steps, records every decision and notifies the people
// involved. No module implements its own approve/reject logic.
package workflow

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/sourcei/ringi/backend/internal/audit"
	"github.com/sourcei/ringi/backend/internal/notify"
	"github.com/sourcei/ringi/backend/internal/platform/authz"
	"github.com/sourcei/ringi/backend/internal/platform/clock"
	"github.com/sourcei/ringi/backend/internal/platform/db"
	"github.com/sourcei/ringi/backend/internal/platform/ids"
	"github.com/sourcei/ringi/backend/internal/platform/problem"
	"github.com/sourcei/ringi/backend/internal/workflow/store"
)

// Resolvers.
const (
	ResolverDirectManager = "direct_manager"
	ResolverNthManager    = "nth_manager"
	ResolverRole          = "role"
	ResolverUser          = "user"
)

// Errors.
var (
	ErrNotFound      = problem.New(http.StatusNotFound, "not_found", "Approval not found")
	ErrNotAssignee   = problem.New(http.StatusForbidden, "not_assignee", "This task is not assigned to you")
	ErrTaskClosed    = problem.New(http.StatusConflict, "task_closed", "This task has already been handled")
	ErrNoApprover    = problem.New(http.StatusUnprocessableEntity, "no_approver", "No one is available to approve this request; ask HR to check the approval workflow")
	ErrUnknownType   = problem.New(http.StatusNotFound, "unknown_request_type", "Unknown request type")
	ErrReasonMissing = problem.Validation(problem.FieldError{Field: "comment", Code: "required"})
)

// Step is one approval step.
type Step struct {
	Resolver     string     `json:"resolver"`
	ManagerLevel int        `json:"manager_level,omitempty"`
	Role         string     `json:"role,omitempty"`
	UserID       *uuid.UUID `json:"user_id,omitempty"`
}

// Handler is implemented by the module that owns a request type. Callbacks run
// inside the engine's transaction, so the module's change and the decision
// commit together.
type Handler interface {
	OnApproved(ctx context.Context, tx pgx.Tx, subjectID uuid.UUID) error
	OnRejected(ctx context.Context, tx pgx.Tx, subjectID uuid.UUID, reason string) error
	// Summary returns a masked, display-only description for inboxes.
	Summary(ctx context.Context, tx pgx.Tx, subjectID uuid.UUID) (map[string]string, error)
}

// RequestType registers a kind of request.
type RequestType struct {
	Key          string
	DefaultName  string
	DefaultSteps []Step
	Handler      Handler
}

// People is what the engine needs to know about the organisation.
type People interface {
	// ManagerUsers returns the logins of the employee's managers, nearest
	// first; an entry is nil when that manager has no login.
	ManagerUsers(ctx context.Context, tx pgx.Tx, employeeID uuid.UUID) ([]*uuid.UUID, error)
	EmployeeForUser(ctx context.Context, tx pgx.Tx, userID uuid.UUID) (uuid.UUID, bool, error)
	UserForEmployee(ctx context.Context, tx pgx.Tx, employeeID uuid.UUID) (*uuid.UUID, error)
	EmployeeName(ctx context.Context, tx pgx.Tx, employeeID uuid.UUID) (string, error)
	UserNames(ctx context.Context, tx pgx.Tx, userIDs []uuid.UUID) (map[uuid.UUID]string, error)
	UsersWithRole(ctx context.Context, tx pgx.Tx, role authz.Role) ([]uuid.UUID, error)
}

// Notifier delivers notifications.
type Notifier interface {
	Notify(ctx context.Context, tx pgx.Tx, n notify.Notice) error
}

// Auditor records audit events.
type Auditor interface {
	Record(ctx context.Context, tx pgx.Tx, e audit.Event) error
}

// Engine runs approvals.
type Engine struct {
	db     *db.DB
	clock  clock.Clock
	people People
	notify Notifier
	audit  Auditor
	policy Policy

	mu    sync.RWMutex
	types map[string]RequestType
	order []string
}

// NewEngine returns an engine. Register request types before serving.
func NewEngine(d *db.DB, c clock.Clock, p People, n Notifier, a Auditor) *Engine {
	return &Engine{db: d, clock: c, people: p, notify: n, audit: a, types: map[string]RequestType{}}
}

// Register adds a request type.
func (e *Engine) Register(rt RequestType) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if _, ok := e.types[rt.Key]; !ok {
		e.order = append(e.order, rt.Key)
	}
	e.types[rt.Key] = rt
}

func (e *Engine) requestType(key string) (RequestType, error) {
	e.mu.RLock()
	defer e.mu.RUnlock()
	rt, ok := e.types[key]
	if !ok {
		return rt, ErrUnknownType
	}
	return rt, nil
}

// definition returns the tenant's steps for a type, or the defaults.
func (e *Engine) definition(ctx context.Context, q *store.Queries, rt RequestType) (steps []Step, escalateHours *int32, err error) {
	d, err := q.GetDefinitionByType(ctx, rt.Key)
	if db.IsNoRows(err) {
		return rt.DefaultSteps, nil, nil
	}
	if err != nil {
		return nil, nil, err
	}
	rows, err := q.ListSteps(ctx, d.ID)
	if err != nil {
		return nil, nil, err
	}
	for _, r := range rows {
		s := Step{Resolver: r.Resolver, Role: deref(r.Role), UserID: r.UserID}
		if r.ManagerLevel != nil {
			s.ManagerLevel = int(*r.ManagerLevel)
		}
		steps = append(steps, s)
	}
	return steps, d.EscalateAfterHours, nil
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

// Start opens an approval for a subject within the caller's transaction. The
// requester is the signed-in user; employeeID is whose request it is.
func (e *Engine) Start(ctx context.Context, tx pgx.Tx, requestType string, subjectID, employeeID uuid.UUID) (uuid.UUID, error) {
	p, err := authz.MustFromContext(ctx)
	if err != nil {
		return uuid.Nil, err
	}
	rt, err := e.requestType(requestType)
	if err != nil {
		return uuid.Nil, err
	}
	q := store.New(tx)
	steps, hours, err := e.definition(ctx, q, rt)
	if err != nil {
		return uuid.Nil, err
	}
	raw, err := json.Marshal(steps)
	if err != nil {
		return uuid.Nil, err
	}
	tenantID, _ := db.TenantID(ctx)
	inst, err := q.CreateInstance(ctx, store.CreateInstanceParams{ID: ids.New(), TenantID: tenantID, RequestType: rt.Key, SubjectID: subjectID,
		EmployeeID: employeeID, RequesterUserID: p.UserID, Steps: raw, EscalateAfterHours: hours, Now: e.clock.Now()})
	if err != nil {
		return uuid.Nil, err
	}
	if err := e.audit.Record(ctx, tx, audit.Event{Action: "approval.started", EntityType: "approval", EntityID: inst.ID,
		Data: map[string]any{"request_type": rt.Key, "subject_id": subjectID}}); err != nil {
		return uuid.Nil, err
	}
	return inst.ID, e.activate(ctx, tx, q, inst, 1)
}

func stepsOf(inst store.ApprovalInstance) []Step {
	var steps []Step
	_ = json.Unmarshal(inst.Steps, &steps)
	return steps
}

// resolve returns who approves a step, never including the requester. Steps
// that resolve to no one fall back to HR admins, then tenant admins, so a
// request is never approved without a person deciding.
func (e *Engine) resolve(ctx context.Context, tx pgx.Tx, inst store.ApprovalInstance, step Step) ([]uuid.UUID, error) {
	var users []uuid.UUID
	switch step.Resolver {
	case ResolverDirectManager, ResolverNthManager:
		level := 1
		if step.Resolver == ResolverNthManager {
			level = step.ManagerLevel
		}
		chain, err := e.people.ManagerUsers(ctx, tx, inst.EmployeeID)
		if err != nil {
			return nil, err
		}
		if level <= len(chain) && chain[level-1] != nil {
			users = []uuid.UUID{*chain[level-1]}
		}
	case ResolverRole:
		r, err := e.people.UsersWithRole(ctx, tx, authz.Role(step.Role))
		if err != nil {
			return nil, err
		}
		users = r
	case ResolverUser:
		if step.UserID != nil {
			users = []uuid.UUID{*step.UserID}
		}
	}
	users = slices.DeleteFunc(users, func(u uuid.UUID) bool { return u == inst.RequesterUserID })
	for _, fallback := range []authz.Role{authz.RoleHRAdmin, authz.RoleTenantAdmin} {
		if len(users) > 0 {
			break
		}
		r, err := e.people.UsersWithRole(ctx, tx, fallback)
		if err != nil {
			return nil, err
		}
		users = slices.DeleteFunc(r, func(u uuid.UUID) bool { return u == inst.RequesterUserID })
	}
	if len(users) == 0 {
		return nil, ErrNoApprover
	}
	return users, nil
}

func (e *Engine) dueAt(inst store.ApprovalInstance) *time.Time {
	if inst.EscalateAfterHours == nil {
		return nil
	}
	t := e.clock.Now().Add(time.Duration(*inst.EscalateAfterHours) * time.Hour)
	return &t
}

// activate creates the tasks for a step and notifies the approvers.
func (e *Engine) activate(ctx context.Context, tx pgx.Tx, q *store.Queries, inst store.ApprovalInstance, step int) error {
	steps := stepsOf(inst)
	if step > len(steps) {
		return fmt.Errorf("workflow: step %d out of range", step)
	}
	users, err := e.resolve(ctx, tx, inst, steps[step-1])
	if err != nil {
		return err
	}
	if err := q.AdvanceInstance(ctx, store.AdvanceInstanceParams{ID: inst.ID, CurrentStep: int32(step)}); err != nil {
		return err
	}
	tenantID, _ := db.TenantID(ctx)
	for _, u := range users {
		if _, err := q.CreateTask(ctx, store.CreateTaskParams{ID: ids.New(), TenantID: tenantID, InstanceID: inst.ID, Step: int32(step),
			AssigneeUserID: u, Origin: "assigned", DueAt: e.dueAt(inst), Now: e.clock.Now()}); err != nil {
			return err
		}
	}
	return e.notifyUsers(ctx, tx, inst, users, "approval.task_assigned", nil)
}

func (e *Engine) notifyUsers(ctx context.Context, tx pgx.Tx, inst store.ApprovalInstance, users []uuid.UUID, kind string, extra map[string]string) error {
	name, err := e.people.EmployeeName(ctx, tx, inst.EmployeeID)
	if err != nil {
		return err
	}
	data := map[string]string{"request_type": inst.RequestType, "employee_name": name, "approval_id": inst.ID.String()}
	for k, v := range extra {
		data[k] = v
	}
	link := "/inbox"
	if kind == "approval.approved" || kind == "approval.rejected" {
		link = "/approvals/" + inst.ID.String()
	}
	return e.notify.Notify(ctx, tx, notify.Notice{UserIDs: users, Kind: kind, Data: data, Link: link})
}

// Decide approves or rejects a task assigned to the caller.
func (e *Engine) Decide(ctx context.Context, taskID uuid.UUID, approve bool, comment *string) (out Instance, err error) {
	if !approve && (comment == nil || *comment == "") {
		return out, ErrReasonMissing
	}
	p, err := authz.MustFromContext(ctx)
	if err != nil {
		return out, err
	}
	err = e.db.InTx(ctx, p.TenantID, func(ctx context.Context, tx pgx.Tx) error {
		q := store.New(tx)
		task, inst, err := e.lockTask(ctx, q, taskID, p.UserID)
		if err != nil {
			return err
		}
		rt, err := e.requestType(inst.RequestType)
		if err != nil {
			return err
		}
		now := e.clock.Now()
		status := "rejected"
		if approve {
			status = "approved"
		}
		if err := q.DecideTask(ctx, store.DecideTaskParams{ID: task.ID, Status: status, Comment: comment, DecidedBy: &p.UserID, Now: now}); err != nil {
			return err
		}
		if err := q.CloseOpenTasks(ctx, store.CloseOpenTasksParams{InstanceID: inst.ID, Now: now}); err != nil {
			return err
		}
		if err := e.audit.Record(ctx, tx, audit.Event{Action: "approval.task_" + status, EntityType: "approval", EntityID: inst.ID,
			Data: map[string]any{"step": task.Step, "task_id": task.ID}}); err != nil {
			return err
		}
		switch {
		case !approve:
			if err := e.finish(ctx, tx, q, inst, "rejected"); err != nil {
				return err
			}
			if err := rt.Handler.OnRejected(ctx, tx, inst.SubjectID, *comment); err != nil {
				return err
			}
			if err := e.notifyUsers(ctx, tx, inst, []uuid.UUID{inst.RequesterUserID}, "approval.rejected", map[string]string{"comment": *comment}); err != nil {
				return err
			}
		case int(inst.CurrentStep) < len(stepsOf(inst)):
			if err := e.activate(ctx, tx, q, inst, int(inst.CurrentStep)+1); err != nil {
				return err
			}
		default:
			if err := e.finish(ctx, tx, q, inst, "approved"); err != nil {
				return err
			}
			if err := rt.Handler.OnApproved(ctx, tx, inst.SubjectID); err != nil {
				return err
			}
			if err := e.notifyUsers(ctx, tx, inst, []uuid.UUID{inst.RequesterUserID}, "approval.approved", nil); err != nil {
				return err
			}
		}
		out, err = e.load(ctx, tx, q, inst.ID)
		return err
	})
	return out, err
}

func (e *Engine) lockTask(ctx context.Context, q *store.Queries, taskID, userID uuid.UUID) (store.ApprovalTask, store.ApprovalInstance, error) {
	task, err := q.GetTaskForUpdate(ctx, taskID)
	if db.IsNoRows(err) {
		return task, store.ApprovalInstance{}, ErrNotFound
	}
	if err != nil {
		return task, store.ApprovalInstance{}, err
	}
	if task.AssigneeUserID != userID {
		// Hide tasks of others entirely rather than revealing they exist.
		return task, store.ApprovalInstance{}, ErrNotFound
	}
	inst, err := q.GetInstanceForUpdate(ctx, task.InstanceID)
	if err != nil {
		return task, inst, err
	}
	if task.Status != "pending" || inst.Status != "pending" {
		return task, inst, ErrTaskClosed
	}
	return task, inst, nil
}

func (e *Engine) finish(ctx context.Context, tx pgx.Tx, q *store.Queries, inst store.ApprovalInstance, status string) error {
	if err := q.FinishInstance(ctx, store.FinishInstanceParams{ID: inst.ID, Status: status, Now: e.clock.Now()}); err != nil {
		return err
	}
	return e.audit.Record(ctx, tx, audit.Event{Action: "approval." + status, EntityType: "approval", EntityID: inst.ID,
		Data: map[string]any{"request_type": inst.RequestType, "subject_id": inst.SubjectID}})
}

// Delegate hands the caller's task to another employee's login.
func (e *Engine) Delegate(ctx context.Context, taskID, employeeID uuid.UUID, comment *string) (out Instance, err error) {
	p, err := authz.MustFromContext(ctx)
	if err != nil {
		return out, err
	}
	err = e.db.InTx(ctx, p.TenantID, func(ctx context.Context, tx pgx.Tx) error {
		q := store.New(tx)
		task, inst, err := e.lockTask(ctx, q, taskID, p.UserID)
		if err != nil {
			return err
		}
		to, err := e.people.UserForEmployee(ctx, tx, employeeID)
		if err != nil {
			return err
		}
		if to == nil || *to == p.UserID || *to == inst.RequesterUserID {
			return problem.Validation(problem.FieldError{Field: "employee_id", Code: "invalid_delegate"})
		}
		now := e.clock.Now()
		if err := q.DecideTask(ctx, store.DecideTaskParams{ID: task.ID, Status: "delegated", Comment: comment, DecidedBy: &p.UserID, Now: now}); err != nil {
			return err
		}
		tenantID, _ := db.TenantID(ctx)
		if _, err := q.CreateTask(ctx, store.CreateTaskParams{ID: ids.New(), TenantID: tenantID, InstanceID: inst.ID, Step: task.Step,
			AssigneeUserID: *to, Origin: "delegated", OriginTaskID: &task.ID, DueAt: e.dueAt(inst), Now: now}); err != nil {
			return err
		}
		if err := e.audit.Record(ctx, tx, audit.Event{Action: "approval.delegated", EntityType: "approval", EntityID: inst.ID,
			Data: map[string]any{"task_id": task.ID, "to_user_id": *to}}); err != nil {
			return err
		}
		if err := e.notifyUsers(ctx, tx, inst, []uuid.UUID{*to}, "approval.delegated", nil); err != nil {
			return err
		}
		out, err = e.load(ctx, tx, q, inst.ID)
		return err
	})
	return out, err
}

// Cancel withdraws a pending approval within the caller's transaction; the
// owning module has already checked the caller may cancel its subject.
func (e *Engine) Cancel(ctx context.Context, tx pgx.Tx, requestType string, subjectID uuid.UUID) error {
	q := store.New(tx)
	inst, err := q.GetInstanceBySubjectForUpdate(ctx, store.GetInstanceBySubjectForUpdateParams{RequestType: requestType, SubjectID: subjectID})
	if db.IsNoRows(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if inst.Status != "pending" {
		return ErrTaskClosed
	}
	if err := q.CloseOpenTasks(ctx, store.CloseOpenTasksParams{InstanceID: inst.ID, Now: e.clock.Now()}); err != nil {
		return err
	}
	return e.finish(ctx, tx, q, inst, "cancelled")
}

// InstanceFor returns the approval id tracking a subject, if any.
func (e *Engine) InstanceFor(ctx context.Context, tx pgx.Tx, requestType string, subjectID uuid.UUID) (*uuid.UUID, error) {
	var id uuid.UUID
	err := tx.QueryRow(ctx, `SELECT id FROM approval_instances WHERE request_type = $1 AND subject_id = $2`, requestType, subjectID).Scan(&id)
	if db.IsNoRows(err) {
		return nil, nil
	}
	return &id, err
}

// Escalate moves overdue tasks to the approver's manager (or HR when they have
// none). It runs inside a tenant transaction from the escalation job.
func (e *Engine) Escalate(ctx context.Context, tx pgx.Tx) (int, error) {
	q := store.New(tx)
	now := e.clock.Now()
	overdue, err := q.OverdueTasks(ctx, &now)
	if err != nil {
		return 0, err
	}
	n := 0
	for _, t := range overdue {
		inst, err := q.GetInstanceForUpdate(ctx, t.InstanceID)
		if err != nil {
			return n, err
		}
		if inst.Status != "pending" {
			continue
		}
		targets, err := e.escalationTargets(ctx, tx, inst, t.AssigneeUserID)
		if err != nil {
			return n, err
		}
		if len(targets) == 0 {
			continue // no one above; leave the task where it is
		}
		if err := q.DecideTask(ctx, store.DecideTaskParams{ID: t.ID, Status: "escalated", Now: now}); err != nil {
			return n, err
		}
		tenantID, _ := db.TenantID(ctx)
		for _, u := range targets {
			if _, err := q.CreateTask(ctx, store.CreateTaskParams{ID: ids.New(), TenantID: tenantID, InstanceID: inst.ID, Step: t.Step,
				AssigneeUserID: u, Origin: "escalated", OriginTaskID: &t.ID, DueAt: e.dueAt(inst), Now: now}); err != nil {
				return n, err
			}
		}
		if err := e.audit.Record(ctx, tx, audit.Event{Action: "approval.escalated", EntityType: "approval", EntityID: inst.ID,
			Data: map[string]any{"task_id": t.ID}}); err != nil {
			return n, err
		}
		if err := e.notifyUsers(ctx, tx, inst, targets, "approval.escalated", nil); err != nil {
			return n, err
		}
		n++
	}
	return n, nil
}

func (e *Engine) escalationTargets(ctx context.Context, tx pgx.Tx, inst store.ApprovalInstance, assignee uuid.UUID) ([]uuid.UUID, error) {
	exclude := func(us []uuid.UUID) []uuid.UUID {
		return slices.DeleteFunc(us, func(u uuid.UUID) bool { return u == assignee || u == inst.RequesterUserID })
	}
	if emp, ok, err := e.people.EmployeeForUser(ctx, tx, assignee); err != nil {
		return nil, err
	} else if ok {
		chain, err := e.people.ManagerUsers(ctx, tx, emp)
		if err != nil {
			return nil, err
		}
		for _, m := range chain {
			if m != nil {
				if out := exclude([]uuid.UUID{*m}); len(out) > 0 {
					return out, nil
				}
			}
		}
	}
	hr, err := e.people.UsersWithRole(ctx, tx, authz.RoleHRAdmin)
	if err != nil {
		return nil, err
	}
	return exclude(hr), nil
}
