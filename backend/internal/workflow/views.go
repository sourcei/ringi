package workflow

import (
	"context"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/sourcei/ringi/backend/internal/audit"
	"github.com/sourcei/ringi/backend/internal/platform/authz"
	"github.com/sourcei/ringi/backend/internal/platform/db"
	"github.com/sourcei/ringi/backend/internal/platform/ids"
	"github.com/sourcei/ringi/backend/internal/platform/problem"
	"github.com/sourcei/ringi/backend/internal/workflow/store"
)

// Policy decides access to approvals.
type Policy struct{}

// CanManageDefinitions allows HR and tenant admins to edit workflows.
func (Policy) CanManageDefinitions(p authz.Principal) error {
	if p.HasAny(authz.RoleHRAdmin, authz.RoleTenantAdmin) {
		return nil
	}
	return problem.New(http.StatusForbidden, "forbidden", "You do not have permission to do this")
}

// CanView allows the requester, anyone assigned a task and HR to see an approval.
func (Policy) CanView(p authz.Principal, requester bool, involved bool) bool {
	return requester || involved || p.HasAny(authz.RoleHRAdmin, authz.RoleTenantAdmin)
}

// Task is a task in an approval timeline.
type Task struct {
	ID           uuid.UUID
	Step         int
	AssigneeName string
	Status       string
	Origin       string
	Comment      *string
	CreatedAt    time.Time
	DecidedAt    *time.Time
}

// StepView is a step with display names.
type StepView struct {
	Step
	EmployeeID   *uuid.UUID
	EmployeeName string
}

// Instance is an approval with its timeline.
type Instance struct {
	ID           uuid.UUID
	RequestType  string
	SubjectID    uuid.UUID
	EmployeeID   uuid.UUID
	EmployeeName string
	Status       string
	CurrentStep  int
	Steps        []StepView
	Tasks        []Task
	Summary      map[string]string
	CreatedAt    time.Time
	DecidedAt    *time.Time
}

func (e *Engine) stepViews(ctx context.Context, tx pgx.Tx, steps []Step) ([]StepView, error) {
	out := make([]StepView, 0, len(steps))
	var users []uuid.UUID
	for _, s := range steps {
		if s.UserID != nil {
			users = append(users, *s.UserID)
		}
	}
	names, err := e.people.UserNames(ctx, tx, users)
	if err != nil {
		return nil, err
	}
	for _, s := range steps {
		v := StepView{Step: s}
		if s.UserID != nil {
			v.EmployeeName = names[*s.UserID]
			if emp, ok, err := e.people.EmployeeForUser(ctx, tx, *s.UserID); err != nil {
				return nil, err
			} else if ok {
				v.EmployeeID = &emp
			}
		}
		out = append(out, v)
	}
	return out, nil
}

func (e *Engine) load(ctx context.Context, tx pgx.Tx, q *store.Queries, id uuid.UUID) (Instance, error) {
	inst, err := q.GetInstance(ctx, id)
	if db.IsNoRows(err) {
		return Instance{}, ErrNotFound
	}
	if err != nil {
		return Instance{}, err
	}
	tasks, err := q.ListTasksForInstance(ctx, id)
	if err != nil {
		return Instance{}, err
	}
	var users []uuid.UUID
	for _, t := range tasks {
		users = append(users, t.AssigneeUserID)
	}
	names, err := e.people.UserNames(ctx, tx, users)
	if err != nil {
		return Instance{}, err
	}
	name, err := e.people.EmployeeName(ctx, tx, inst.EmployeeID)
	if err != nil {
		return Instance{}, err
	}
	steps, err := e.stepViews(ctx, tx, stepsOf(inst))
	if err != nil {
		return Instance{}, err
	}
	out := Instance{ID: inst.ID, RequestType: inst.RequestType, SubjectID: inst.SubjectID, EmployeeID: inst.EmployeeID, EmployeeName: name,
		Status: inst.Status, CurrentStep: int(inst.CurrentStep), Steps: steps, CreatedAt: inst.CreatedAt, DecidedAt: inst.DecidedAt, Summary: map[string]string{}}
	for _, t := range tasks {
		out.Tasks = append(out.Tasks, Task{ID: t.ID, Step: int(t.Step), AssigneeName: names[t.AssigneeUserID], Status: t.Status, Origin: t.Origin,
			Comment: t.Comment, CreatedAt: t.CreatedAt, DecidedAt: t.DecidedAt})
	}
	if rt, err := e.requestType(inst.RequestType); err == nil {
		if s, err := rt.Handler.Summary(ctx, tx, inst.SubjectID); err == nil {
			out.Summary = s
		}
	}
	return out, nil
}

// Get returns an approval the caller may see.
func (e *Engine) Get(ctx context.Context, id uuid.UUID) (out Instance, err error) {
	p, err := authz.MustFromContext(ctx)
	if err != nil {
		return out, err
	}
	err = e.db.InTx(ctx, p.TenantID, func(ctx context.Context, tx pgx.Tx) error {
		q := store.New(tx)
		inst, err := q.GetInstance(ctx, id)
		if db.IsNoRows(err) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		involved, err := q.IsInvolved(ctx, store.IsInvolvedParams{InstanceID: id, UserID: p.UserID})
		if err != nil {
			return err
		}
		if !e.policy.CanView(p, inst.RequesterUserID == p.UserID, involved) {
			return ErrNotFound
		}
		out, err = e.load(ctx, tx, q, id)
		return err
	})
	return out, err
}

// InboxTask is a pending task with display details.
type InboxTask struct {
	ID           uuid.UUID
	ApprovalID   uuid.UUID
	RequestType  string
	EmployeeID   uuid.UUID
	EmployeeName string
	Summary      map[string]string
	Step         int
	TotalSteps   int
	Origin       string
	CreatedAt    time.Time
	DueAt        *time.Time
}

// Inbox lists tasks waiting for the caller.
func (e *Engine) Inbox(ctx context.Context) (out []InboxTask, err error) {
	p, err := authz.MustFromContext(ctx)
	if err != nil {
		return nil, err
	}
	err = e.db.InTx(ctx, p.TenantID, func(ctx context.Context, tx pgx.Tx) error {
		rows, err := store.New(tx).ListInbox(ctx, p.UserID)
		if err != nil {
			return err
		}
		for _, r := range rows {
			name, err := e.people.EmployeeName(ctx, tx, r.EmployeeID)
			if err != nil {
				return err
			}
			summary := map[string]string{}
			if rt, err := e.requestType(r.RequestType); err == nil {
				if s, err := rt.Handler.Summary(ctx, tx, r.SubjectID); err == nil {
					summary = s
				}
			}
			out = append(out, InboxTask{ID: r.ID, ApprovalID: r.InstanceID, RequestType: r.RequestType, EmployeeID: r.EmployeeID, EmployeeName: name,
				Summary: summary, Step: int(r.Step), TotalSteps: len(stepsOf(store.ApprovalInstance{Steps: r.Steps})), Origin: r.Origin,
				CreatedAt: r.CreatedAt, DueAt: r.DueAt})
		}
		return nil
	})
	return out, err
}

// Definition is a workflow for a request type.
type Definition struct {
	RequestType        string
	Name               string
	EscalateAfterHours *int32
	Steps              []StepView
	Customised         bool
}

// Definitions lists the workflow for every registered request type.
func (e *Engine) Definitions(ctx context.Context) (out []Definition, err error) {
	p, err := authz.MustFromContext(ctx)
	if err != nil {
		return nil, err
	}
	if err := e.policy.CanManageDefinitions(p); err != nil {
		return nil, err
	}
	e.mu.RLock()
	order := append([]string(nil), e.order...)
	e.mu.RUnlock()
	err = e.db.InTx(ctx, p.TenantID, func(ctx context.Context, tx pgx.Tx) error {
		q := store.New(tx)
		for _, key := range order {
			d, err := e.definitionView(ctx, tx, q, key)
			if err != nil {
				return err
			}
			out = append(out, d)
		}
		return nil
	})
	return out, err
}

func (e *Engine) definitionView(ctx context.Context, tx pgx.Tx, q *store.Queries, key string) (Definition, error) {
	rt, err := e.requestType(key)
	if err != nil {
		return Definition{}, err
	}
	steps, hours, err := e.definition(ctx, q, rt)
	if err != nil {
		return Definition{}, err
	}
	d := Definition{RequestType: key, Name: rt.DefaultName, EscalateAfterHours: hours}
	if row, err := q.GetDefinitionByType(ctx, key); err == nil {
		d.Name, d.Customised = row.Name, true
	} else if !db.IsNoRows(err) {
		return d, err
	}
	d.Steps, err = e.stepViews(ctx, tx, steps)
	return d, err
}

// DefinitionInput replaces a workflow.
type DefinitionInput struct {
	Name               string
	EscalateAfterHours *int32
	Steps              []StepInput
}

// StepInput is a step as an admin enters it (named approvers by employee).
type StepInput struct {
	Resolver     string
	ManagerLevel int
	Role         string
	EmployeeID   *uuid.UUID
}

// SetDefinition replaces the workflow for a request type. Requests already
// in flight keep the steps they started with.
func (e *Engine) SetDefinition(ctx context.Context, key string, in DefinitionInput) (out Definition, err error) {
	p, err := authz.MustFromContext(ctx)
	if err != nil {
		return out, err
	}
	if err := e.policy.CanManageDefinitions(p); err != nil {
		return out, err
	}
	if _, err := e.requestType(key); err != nil {
		return out, err
	}
	err = e.db.InTx(ctx, p.TenantID, func(ctx context.Context, tx pgx.Tx) error {
		q := store.New(tx)
		tenantID, _ := db.TenantID(ctx)
		def, err := q.UpsertDefinition(ctx, store.UpsertDefinitionParams{ID: ids.New(), TenantID: tenantID, RequestType: key,
			Name: strings.TrimSpace(in.Name), EscalateAfterHours: in.EscalateAfterHours, Now: e.clock.Now()})
		if err != nil {
			return err
		}
		if err := q.DeleteSteps(ctx, def.ID); err != nil {
			return err
		}
		for i, s := range in.Steps {
			params := store.InsertStepParams{ID: ids.New(), TenantID: tenantID, DefinitionID: def.ID, Position: int32(i + 1), Resolver: s.Resolver}
			field := func(name string) error {
				return problem.Validation(problem.FieldError{Field: "steps." + itoa(i) + "." + name, Code: "required"})
			}
			switch s.Resolver {
			case ResolverNthManager:
				if s.ManagerLevel < 1 {
					return field("manager_level")
				}
				lvl := int32(s.ManagerLevel)
				params.ManagerLevel = &lvl
			case ResolverRole:
				if s.Role == "" {
					return field("role")
				}
				params.Role = &s.Role
			case ResolverUser:
				if s.EmployeeID == nil {
					return field("employee_id")
				}
				uid, err := e.people.UserForEmployee(ctx, tx, *s.EmployeeID)
				if err != nil {
					return err
				}
				if uid == nil {
					return problem.Validation(problem.FieldError{Field: "steps." + itoa(i) + ".employee_id", Code: "no_account"})
				}
				params.UserID = uid
			}
			if err := q.InsertStep(ctx, params); err != nil {
				return err
			}
		}
		if err := e.audit.Record(ctx, tx, audit.Event{Action: "workflow.definition_set", EntityType: "workflow_definition", EntityID: def.ID,
			Data: map[string]any{"request_type": key, "steps": len(in.Steps)}}); err != nil {
			return err
		}
		out, err = e.definitionView(ctx, tx, q, key)
		return err
	})
	return out, err
}

func itoa(i int) string {
	const digits = "0123456789"
	if i < 10 {
		return digits[i : i+1]
	}
	return itoa(i/10) + digits[i%10:i%10+1]
}
