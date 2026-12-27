package timesheet

import (
	"context"
	"sort"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/sourcei/ringi/backend/internal/platform/authz"
	"github.com/sourcei/ringi/backend/internal/platform/db"
	"github.com/sourcei/ringi/backend/internal/platform/ids"
	"github.com/sourcei/ringi/backend/internal/platform/page"
	"github.com/sourcei/ringi/backend/internal/timesheet/store"
)

// ListParams pages through clients or projects.
type ListParams struct {
	IncludeArchived bool
	Page            page.Request
}

// --- Clients -----------------------------------------------------------------

// ListClients lists clients by name.
func (s *Service) ListClients(ctx context.Context, lp ListParams) (rows []store.Client, next *string, err error) {
	err = s.manage(ctx, func(ctx context.Context, _ pgx.Tx, q *store.Queries, _ authz.Principal) error {
		key, after := lp.Page.AfterKey()
		rows, err = q.ListClients(ctx, store.ListClientsParams{IncludeArchived: lp.IncludeArchived, AfterKey: key, AfterID: after, RowLimit: lp.Page.Fetch()})
		return err
	})
	rows, next = page.Trim(lp.Page, rows, func(r store.Client) (string, uuid.UUID) { return strings.ToLower(r.Name), r.ID })
	return rows, next, err
}

// CreateClient adds a client.
func (s *Service) CreateClient(ctx context.Context, name string) (c store.Client, err error) {
	err = s.manage(ctx, func(ctx context.Context, tx pgx.Tx, q *store.Queries, p authz.Principal) error {
		c, err = q.CreateClient(ctx, store.CreateClientParams{ID: ids.New(), TenantID: p.TenantID, Name: strings.TrimSpace(name), Now: s.clock.Now()})
		if err != nil {
			return err
		}
		return s.record(ctx, tx, "client_created", "client", c.ID, map[string]any{"name": c.Name})
	})
	return c, err
}

// UpdateClient renames a client.
func (s *Service) UpdateClient(ctx context.Context, id uuid.UUID, name string) (c store.Client, err error) {
	err = s.manage(ctx, func(ctx context.Context, tx pgx.Tx, q *store.Queries, _ authz.Principal) error {
		c, err = q.UpdateClient(ctx, store.UpdateClientParams{ID: id, Name: strings.TrimSpace(name), Now: s.clock.Now()})
		if err != nil {
			return err
		}
		return s.record(ctx, tx, "client_updated", "client", c.ID, map[string]any{"name": c.Name})
	})
	return c, err
}

// ArchiveClient archives a client.
func (s *Service) ArchiveClient(ctx context.Context, id uuid.UUID) error {
	return s.manage(ctx, func(ctx context.Context, tx pgx.Tx, q *store.Queries, _ authz.Principal) error {
		n, err := q.ArchiveClient(ctx, store.ArchiveClientParams{ID: id, Now: s.clock.Now()})
		if err != nil {
			return err
		}
		if n == 0 {
			return ErrNotFound
		}
		return s.record(ctx, tx, "client_archived", "client", id, nil)
	})
}

// --- Projects ----------------------------------------------------------------

// Project is a project with its client's name.
type Project = store.GetProjectRow

// ProjectDetail is a project with its tasks and members.
type ProjectDetail struct {
	Project Project
	Tasks   []store.ProjectTask
	Members []Person
}

// ProjectInput is the writable part of a project.
type ProjectInput struct {
	Name          string
	Code          *string
	Description   *string
	ClientID      *uuid.UUID
	BudgetMinutes *int32
}

// ListProjects lists projects by name.
func (s *Service) ListProjects(ctx context.Context, lp ListParams) (out []Project, next *string, err error) {
	err = s.manage(ctx, func(ctx context.Context, _ pgx.Tx, q *store.Queries, _ authz.Principal) error {
		key, after := lp.Page.AfterKey()
		rows, err := q.ListProjects(ctx, store.ListProjectsParams{IncludeArchived: lp.IncludeArchived, AfterKey: key, AfterID: after, RowLimit: lp.Page.Fetch()})
		for _, r := range rows {
			out = append(out, Project(r))
		}
		return err
	})
	out, next = page.Trim(lp.Page, out, func(r Project) (string, uuid.UUID) { return strings.ToLower(r.Name), r.ID })
	if out == nil {
		out = []Project{}
	}
	return out, next, err
}

// GetProject returns a project with its tasks and members.
func (s *Service) GetProject(ctx context.Context, id uuid.UUID) (out ProjectDetail, err error) {
	err = s.manage(ctx, func(ctx context.Context, tx pgx.Tx, q *store.Queries, _ authz.Principal) error {
		out, err = s.detail(ctx, tx, q, id)
		return err
	})
	return out, err
}

func (s *Service) detail(ctx context.Context, tx pgx.Tx, q *store.Queries, id uuid.UUID) (ProjectDetail, error) {
	p, err := q.GetProject(ctx, id)
	if err != nil {
		return ProjectDetail{}, err
	}
	tasks, err := q.ListTasks(ctx, []uuid.UUID{id})
	if err != nil {
		return ProjectDetail{}, err
	}
	memberIDs, err := q.ListMembers(ctx, id)
	if err != nil {
		return ProjectDetail{}, err
	}
	people, err := s.people.People(ctx, tx, memberIDs)
	if err != nil {
		return ProjectDetail{}, err
	}
	members := make([]Person, 0, len(people))
	for _, m := range people {
		members = append(members, m)
	}
	sort.Slice(members, func(i, j int) bool { return strings.ToLower(members[i].Name) < strings.ToLower(members[j].Name) })
	return ProjectDetail{Project: p, Tasks: tasks, Members: members}, nil
}

// checkClient refuses an archived client unless the project already has it.
func checkClient(ctx context.Context, q *store.Queries, clientID, current *uuid.UUID) error {
	if clientID == nil || (current != nil && *current == *clientID) {
		return nil
	}
	c, err := q.GetClient(ctx, *clientID)
	if db.IsNoRows(err) {
		return ErrClientMissing
	}
	if err != nil {
		return mapErr(err)
	}
	if c.ArchivedAt != nil {
		return ErrClientArchive
	}
	return nil
}

// CreateProject adds a project.
func (s *Service) CreateProject(ctx context.Context, in ProjectInput) (out ProjectDetail, err error) {
	err = s.manage(ctx, func(ctx context.Context, tx pgx.Tx, q *store.Queries, p authz.Principal) error {
		if err := checkClient(ctx, q, in.ClientID, nil); err != nil {
			return err
		}
		id, err := q.CreateProject(ctx, store.CreateProjectParams{ID: ids.New(), TenantID: p.TenantID, ClientID: in.ClientID, Name: strings.TrimSpace(in.Name),
			Code: trimPtr(in.Code), Description: trimPtr(in.Description), BudgetMinutes: in.BudgetMinutes, Now: s.clock.Now()})
		if err != nil {
			return err
		}
		if err := s.record(ctx, tx, "project_created", "project", id, map[string]any{"name": strings.TrimSpace(in.Name)}); err != nil {
			return err
		}
		out, err = s.detail(ctx, tx, q, id)
		return err
	})
	return out, err
}

// UpdateProject replaces a project's details.
func (s *Service) UpdateProject(ctx context.Context, id uuid.UUID, in ProjectInput) (out ProjectDetail, err error) {
	err = s.manage(ctx, func(ctx context.Context, tx pgx.Tx, q *store.Queries, _ authz.Principal) error {
		cur, err := q.GetProject(ctx, id)
		if err != nil {
			return err
		}
		if err := checkClient(ctx, q, in.ClientID, cur.ClientID); err != nil {
			return err
		}
		if _, err := q.UpdateProject(ctx, store.UpdateProjectParams{ID: id, ClientID: in.ClientID, Name: strings.TrimSpace(in.Name), Code: trimPtr(in.Code),
			Description: trimPtr(in.Description), BudgetMinutes: in.BudgetMinutes, Now: s.clock.Now()}); err != nil {
			return err
		}
		if err := s.record(ctx, tx, "project_updated", "project", id, map[string]any{"name": strings.TrimSpace(in.Name)}); err != nil {
			return err
		}
		out, err = s.detail(ctx, tx, q, id)
		return err
	})
	return out, err
}

// ArchiveProject archives a project; its logged time stays.
func (s *Service) ArchiveProject(ctx context.Context, id uuid.UUID) error {
	return s.manage(ctx, func(ctx context.Context, tx pgx.Tx, q *store.Queries, _ authz.Principal) error {
		n, err := q.ArchiveProject(ctx, store.ArchiveProjectParams{ID: id, Now: s.clock.Now()})
		if err != nil {
			return err
		}
		if n == 0 {
			return ErrNotFound
		}
		return s.record(ctx, tx, "project_archived", "project", id, nil)
	})
}

// SetMembers replaces who may log time on a project.
func (s *Service) SetMembers(ctx context.Context, id uuid.UUID, employeeIDs []uuid.UUID) (out ProjectDetail, err error) {
	err = s.manage(ctx, func(ctx context.Context, tx pgx.Tx, q *store.Queries, p authz.Principal) error {
		if _, err := q.GetProject(ctx, id); err != nil {
			return err
		}
		if employeeIDs == nil {
			employeeIDs = []uuid.UUID{}
		}
		if err := q.DeleteMembersExcept(ctx, store.DeleteMembersExceptParams{ProjectID: id, Keep: employeeIDs}); err != nil {
			return err
		}
		if err := q.AddMembers(ctx, store.AddMembersParams{TenantID: p.TenantID, ProjectID: id, EmployeeIds: employeeIDs, Now: s.clock.Now()}); err != nil {
			return err
		}
		if err := s.record(ctx, tx, "project_members_set", "project", id, map[string]any{"members": len(employeeIDs)}); err != nil {
			return err
		}
		out, err = s.detail(ctx, tx, q, id)
		return err
	})
	return out, err
}

// --- Tasks -------------------------------------------------------------------

// TaskInput is the writable part of a task.
type TaskInput struct {
	Name     string
	Billable bool
}

// CreateTask adds a task to a project.
func (s *Service) CreateTask(ctx context.Context, projectID uuid.UUID, in TaskInput) (t store.ProjectTask, err error) {
	err = s.manage(ctx, func(ctx context.Context, tx pgx.Tx, q *store.Queries, p authz.Principal) error {
		if _, err := q.GetProject(ctx, projectID); err != nil {
			return err
		}
		t, err = q.CreateTask(ctx, store.CreateTaskParams{ID: ids.New(), TenantID: p.TenantID, ProjectID: projectID, Name: strings.TrimSpace(in.Name),
			Billable: in.Billable, Now: s.clock.Now()})
		if err != nil {
			return err
		}
		return s.record(ctx, tx, "task_created", "project_task", t.ID, map[string]any{"name": t.Name, "billable": t.Billable, "project_id": projectID})
	})
	return t, err
}

// UpdateTask renames a task or changes whether it is billable.
func (s *Service) UpdateTask(ctx context.Context, id uuid.UUID, in TaskInput) (t store.ProjectTask, err error) {
	err = s.manage(ctx, func(ctx context.Context, tx pgx.Tx, q *store.Queries, _ authz.Principal) error {
		t, err = q.UpdateTask(ctx, store.UpdateTaskParams{ID: id, Name: strings.TrimSpace(in.Name), Billable: in.Billable, Now: s.clock.Now()})
		if err != nil {
			return err
		}
		return s.record(ctx, tx, "task_updated", "project_task", t.ID, map[string]any{"name": t.Name, "billable": t.Billable})
	})
	return t, err
}

// ArchiveTask archives a task.
func (s *Service) ArchiveTask(ctx context.Context, id uuid.UUID) error {
	return s.manage(ctx, func(ctx context.Context, tx pgx.Tx, q *store.Queries, _ authz.Principal) error {
		n, err := q.ArchiveTask(ctx, store.ArchiveTaskParams{ID: id, Now: s.clock.Now()})
		if err != nil {
			return err
		}
		if n == 0 {
			return ErrNotFound
		}
		return s.record(ctx, tx, "task_archived", "project_task", id, nil)
	})
}

// --- My projects -------------------------------------------------------------

// MyProject is a project the caller can log time on, with its active tasks.
type MyProject struct {
	Project Project
	Tasks   []store.ProjectTask
}

// MyProjects lists the caller's active projects with their active tasks.
func (s *Service) MyProjects(ctx context.Context) (out []MyProject, err error) {
	err = s.tx(ctx, func(ctx context.Context, tx pgx.Tx, q *store.Queries, p authz.Principal) error {
		me, err := s.me(ctx, tx, p)
		if err != nil {
			return err
		}
		out, err = s.memberProjects(ctx, q, me.ID)
		return err
	})
	if out == nil {
		out = []MyProject{}
	}
	return out, err
}

func (s *Service) memberProjects(ctx context.Context, q *store.Queries, employeeID uuid.UUID) ([]MyProject, error) {
	rows, err := q.MemberProjects(ctx, employeeID)
	if err != nil {
		return nil, err
	}
	pids := make([]uuid.UUID, 0, len(rows))
	for _, r := range rows {
		pids = append(pids, r.ID)
	}
	tasks, err := q.ListTasks(ctx, pids)
	if err != nil {
		return nil, err
	}
	byProject := map[uuid.UUID][]store.ProjectTask{}
	for _, t := range tasks {
		if t.ArchivedAt == nil {
			byProject[t.ProjectID] = append(byProject[t.ProjectID], t)
		}
	}
	out := make([]MyProject, 0, len(rows))
	for _, r := range rows {
		out = append(out, MyProject{Project: Project(r), Tasks: byProject[r.ID]})
	}
	return out, nil
}
