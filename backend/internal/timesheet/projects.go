package timesheet

import (
	"context"
	"errors"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/sourcei/ringi/backend/internal/platform/authz"
	"github.com/sourcei/ringi/backend/internal/platform/db"
	"github.com/sourcei/ringi/backend/internal/platform/ids"
	"github.com/sourcei/ringi/backend/internal/platform/page"
	"github.com/sourcei/ringi/backend/internal/platform/problem"
	"github.com/sourcei/ringi/backend/internal/timesheet/store"
)

// ListParams pages through clients or projects.
type ListParams struct {
	IncludeArchived bool
	Page            page.Request
}

// --- Clients -----------------------------------------------------------------

// ListClients lists clients by name, for anyone who may create projects.
func (s *Service) ListClients(ctx context.Context, lp ListParams) (rows []store.Client, next *string, err error) {
	err = s.tx(ctx, func(ctx context.Context, tx pgx.Tx, q *store.Queries, p authz.Principal) error {
		if _, err := s.canCreate(ctx, tx, q, p); err != nil {
			return err
		}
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
	Members []Member
}

// Member is someone on a project.
type Member struct {
	Person
	Lead bool
}

// ProjectInput is the writable part of a project.
type ProjectInput struct {
	Name string
	// Key prefixes issue numbers (PRT-42); nil derives one for a new project
	// and keeps the current one otherwise.
	Key *string
	// TrackTime offers the project in timesheets; nil means yes for a new
	// project and keeps the current setting otherwise.
	TrackTime     *bool
	Code          *string
	Description   *string
	ClientID      *uuid.UUID
	BudgetMinutes *int32
}

// selfID is the caller's employee id, nil without an employee record.
func (s *Service) selfID(ctx context.Context, tx pgx.Tx, p authz.Principal) (*uuid.UUID, error) {
	sc, err := s.people.Scope(ctx, tx, p)
	return sc.Self, err
}

// canCreate checks that the caller may create projects and returns their
// employee id.
func (s *Service) canCreate(ctx context.Context, tx pgx.Tx, q *store.Queries, p authz.Principal) (*uuid.UUID, error) {
	self, err := s.selfID(ctx, tx, p)
	if err != nil {
		return nil, err
	}
	leads := false
	if self != nil {
		if leads, err = q.LeadsAny(ctx, *self); err != nil {
			return nil, err
		}
	}
	return self, s.policy.CanCreateProject(p, leads)
}

// manageProject runs fn for HR and the project's leads. Others on the project
// are refused; to anyone else it does not exist.
func (s *Service) manageProject(ctx context.Context, id uuid.UUID, fn func(ctx context.Context, tx pgx.Tx, q *store.Queries, p authz.Principal) error) error {
	return s.tx(ctx, func(ctx context.Context, tx pgx.Tx, q *store.Queries, p authz.Principal) error {
		if err := s.checkManage(ctx, tx, q, p, id); err != nil {
			return err
		}
		return fn(ctx, tx, q, p)
	})
}

func (s *Service) checkManage(ctx context.Context, tx pgx.Tx, q *store.Queries, p authz.Principal, id uuid.UUID) error {
	if s.policy.IsHR(p) {
		return nil
	}
	a, err := s.ProjectAccess(ctx, tx, p, id)
	if err != nil {
		return err
	}
	return s.policy.CanManageProject(p, a.Lead)
}

// ProjectAccess is a project and what the caller is on it.
type ProjectAccess struct {
	Project Project
	Lead    bool // leads it, or is HR
	Self    *uuid.UUID
}

// ProjectAccess returns a project the caller is on (HR: any), else
// ErrNotFound.
func (s *Service) ProjectAccess(ctx context.Context, tx pgx.Tx, p authz.Principal, id uuid.UUID) (ProjectAccess, error) {
	q := store.New(tx)
	out := ProjectAccess{Lead: s.policy.IsHR(p)}
	var err error
	if out.Self, err = s.selfID(ctx, tx, p); err != nil {
		return out, err
	}
	if !out.Lead {
		if out.Self == nil {
			return out, ErrNotFound
		}
		m, err := q.GetMember(ctx, store.GetMemberParams{ProjectID: id, EmployeeID: *out.Self})
		if err != nil {
			return out, mapErr(err)
		}
		out.Lead = m.Lead
	}
	out.Project, err = q.GetProject(ctx, id)
	return out, mapErr(err)
}

// ProjectMembers lists who is on a project, by name.
func (s *Service) ProjectMembers(ctx context.Context, tx pgx.Tx, id uuid.UUID) ([]Member, error) {
	rows, err := store.New(tx).ListMembers(ctx, id)
	if err != nil {
		return nil, err
	}
	memberIDs := make([]uuid.UUID, 0, len(rows))
	for _, r := range rows {
		memberIDs = append(memberIDs, r.EmployeeID)
	}
	people, err := s.people.People(ctx, tx, memberIDs)
	if err != nil {
		return nil, err
	}
	out := make([]Member, 0, len(rows))
	for _, r := range rows {
		if p, ok := people[r.EmployeeID]; ok {
			out = append(out, Member{Person: p, Lead: r.Lead})
		}
	}
	sort.Slice(out, func(i, j int) bool { return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name) })
	return out, nil
}

// MemberProjectsPage lists the projects the caller is on (HR: all), tracked
// or not.
func (s *Service) MemberProjectsPage(ctx context.Context, tx pgx.Tx, p authz.Principal, lp ListParams) (out []Project, next *string, canCreate bool, err error) {
	q := store.New(tx)
	self, err := s.canCreate(ctx, tx, q, p)
	canCreate = err == nil
	if err != nil && !errors.Is(err, problem.ErrForbidden) {
		return nil, nil, false, err
	}
	var member *uuid.UUID
	if !s.policy.IsHR(p) {
		if self == nil {
			return nil, nil, canCreate, nil
		}
		member = self
	}
	out, next, err = s.listProjects(ctx, q, lp, nil, member)
	return out, next, canCreate, err
}

func (s *Service) listProjects(ctx context.Context, q *store.Queries, lp ListParams, lead, member *uuid.UUID) ([]Project, *string, error) {
	key, after := lp.Page.AfterKey()
	rows, err := q.ListProjects(ctx, store.ListProjectsParams{IncludeArchived: lp.IncludeArchived, LeadID: lead, MemberID: member, AfterKey: key, AfterID: after, RowLimit: lp.Page.Fetch()})
	out := make([]Project, 0, len(rows))
	for _, r := range rows {
		out = append(out, Project(r))
	}
	out, next := page.Trim(lp.Page, out, func(r Project) (string, uuid.UUID) { return strings.ToLower(r.Name), r.ID })
	return out, next, err
}

// Candidates finds active people by name or code, so a lead can add them to
// the project. It returns at most 20.
func (s *Service) Candidates(ctx context.Context, id uuid.UUID, query string) (out []Person, err error) {
	err = s.manageProject(ctx, id, func(ctx context.Context, tx pgx.Tx, _ *store.Queries, _ authz.Principal) error {
		people, err := s.people.Active(ctx, tx)
		if err != nil {
			return err
		}
		needle := strings.ToLower(strings.TrimSpace(query))
		for _, p := range people {
			if strings.Contains(strings.ToLower(p.Name), needle) || strings.Contains(strings.ToLower(p.Code), needle) {
				out = append(out, p)
			}
		}
		sort.Slice(out, func(i, j int) bool { return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name) })
		out = out[:min(len(out), 20)]
		return nil
	})
	return out, err
}

// ListProjects lists projects by name: all for HR, else those the caller
// leads.
func (s *Service) ListProjects(ctx context.Context, lp ListParams) (out []Project, next *string, err error) {
	err = s.tx(ctx, func(ctx context.Context, tx pgx.Tx, q *store.Queries, p authz.Principal) error {
		self, err := s.canCreate(ctx, tx, q, p)
		if err != nil {
			return err
		}
		var lead *uuid.UUID
		if !s.policy.IsHR(p) {
			if self == nil {
				return ErrNoProfile
			}
			lead = self
		}
		out, next, err = s.listProjects(ctx, q, lp, lead, nil)
		return err
	})
	if out == nil {
		out = []Project{}
	}
	return out, next, err
}

// GetProject returns a project with its tasks and members.
func (s *Service) GetProject(ctx context.Context, id uuid.UUID) (out ProjectDetail, err error) {
	err = s.manageProject(ctx, id, func(ctx context.Context, tx pgx.Tx, q *store.Queries, _ authz.Principal) error {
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
	members, err := s.ProjectMembers(ctx, tx, id)
	if err != nil {
		return ProjectDetail{}, err
	}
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

// keyBase derives a project key from its code or name.
func keyBase(label string) string {
	var b strings.Builder
	for _, c := range strings.ToUpper(label) {
		if (c >= 'A' && c <= 'Z') || (b.Len() > 0 && c >= '0' && c <= '9') {
			b.WriteRune(c)
		}
		if b.Len() == 4 {
			break
		}
	}
	if b.Len() < 2 {
		return "PRJ"
	}
	return b.String()
}

func freeKey(ctx context.Context, q *store.Queries, in ProjectInput) (string, error) {
	label := in.Name
	if c := trimPtr(in.Code); c != nil {
		label = *c
	}
	base := keyBase(label)
	taken, err := q.KeysLike(ctx, base)
	if err != nil {
		return "", err
	}
	key := base
	for n := 2; slices.Contains(taken, key); n++ {
		key = base + strconv.Itoa(n)
	}
	return key, nil
}

// CreateProject adds a project. A caller with an employee record joins it as
// its lead, unless they are HR setting it up for others.
func (s *Service) CreateProject(ctx context.Context, in ProjectInput) (out ProjectDetail, err error) {
	err = s.tx(ctx, func(ctx context.Context, tx pgx.Tx, q *store.Queries, p authz.Principal) error {
		self, err := s.canCreate(ctx, tx, q, p)
		if err != nil {
			return err
		}
		hr := s.policy.IsHR(p)
		if self == nil && !hr {
			return ErrNoProfile
		}
		if err := checkClient(ctx, q, in.ClientID, nil); err != nil {
			return err
		}
		var key string
		if in.Key != nil {
			key = *in.Key
		} else if key, err = freeKey(ctx, q, in); err != nil {
			return err
		}
		id, err := q.CreateProject(ctx, store.CreateProjectParams{ID: ids.New(), TenantID: p.TenantID, ClientID: in.ClientID, Name: strings.TrimSpace(in.Name),
			Key: key, TrackTime: in.TrackTime == nil || *in.TrackTime,
			Code: trimPtr(in.Code), Description: trimPtr(in.Description), BudgetMinutes: in.BudgetMinutes, Now: s.clock.Now()})
		if err != nil {
			return err
		}
		if err := s.record(ctx, tx, "project_created", "project", id, map[string]any{"name": strings.TrimSpace(in.Name), "key": key}); err != nil {
			return err
		}
		if !hr {
			if err := q.AddMembers(ctx, store.AddMembersParams{TenantID: p.TenantID, ProjectID: id, EmployeeIds: []uuid.UUID{*self}, Now: s.clock.Now()}); err != nil {
				return err
			}
			if err := q.SetLeads(ctx, store.SetLeadsParams{ProjectID: id, Leads: []uuid.UUID{*self}}); err != nil {
				return err
			}
		}
		if s.planner != nil {
			if err := s.planner.ProjectCreated(ctx, tx, id); err != nil {
				return err
			}
		}
		out, err = s.detail(ctx, tx, q, id)
		return err
	})
	return out, err
}

// UpdateProject replaces a project's details.
func (s *Service) UpdateProject(ctx context.Context, id uuid.UUID, in ProjectInput) (out ProjectDetail, err error) {
	err = s.manageProject(ctx, id, func(ctx context.Context, tx pgx.Tx, q *store.Queries, _ authz.Principal) error {
		cur, err := q.GetProject(ctx, id)
		if err != nil {
			return err
		}
		key, track := cur.Key, cur.TrackTime
		if in.Key != nil {
			key = *in.Key
		}
		if in.TrackTime != nil {
			track = *in.TrackTime
		}
		if err := checkClient(ctx, q, in.ClientID, cur.ClientID); err != nil {
			return err
		}
		if _, err := q.UpdateProject(ctx, store.UpdateProjectParams{ID: id, ClientID: in.ClientID, Name: strings.TrimSpace(in.Name), Key: key, TrackTime: track, Code: trimPtr(in.Code),
			Description: trimPtr(in.Description), BudgetMinutes: in.BudgetMinutes, Now: s.clock.Now()}); err != nil {
			return err
		}
		if err := s.record(ctx, tx, "project_updated", "project", id, map[string]any{"name": strings.TrimSpace(in.Name), "key": key, "track_time": track}); err != nil {
			return err
		}
		out, err = s.detail(ctx, tx, q, id)
		return err
	})
	return out, err
}

// ArchiveProject archives a project; its logged time stays.
func (s *Service) ArchiveProject(ctx context.Context, id uuid.UUID) error {
	return s.manageProject(ctx, id, func(ctx context.Context, tx pgx.Tx, q *store.Queries, _ authz.Principal) error {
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

// SetMembers replaces who is on a project. leadIDs replaces its leads; nil
// keeps those who stay.
func (s *Service) SetMembers(ctx context.Context, id uuid.UUID, employeeIDs []uuid.UUID, leadIDs *[]uuid.UUID) (out ProjectDetail, err error) {
	if leadIDs != nil {
		for _, l := range *leadIDs {
			if !slices.Contains(employeeIDs, l) {
				return out, ErrLeadNotMember
			}
		}
	}
	err = s.manageProject(ctx, id, func(ctx context.Context, tx pgx.Tx, q *store.Queries, p authz.Principal) error {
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
		data := map[string]any{"members": len(employeeIDs)}
		if leadIDs != nil {
			if err := q.SetLeads(ctx, store.SetLeadsParams{ProjectID: id, Leads: append([]uuid.UUID{}, *leadIDs...)}); err != nil {
				return err
			}
			data["lead_ids"] = *leadIDs
		}
		if err := s.record(ctx, tx, "project_members_set", "project", id, data); err != nil {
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

// manageTask runs fn for HR and the leads of the task's project.
func (s *Service) manageTask(ctx context.Context, taskID uuid.UUID, fn func(ctx context.Context, tx pgx.Tx, q *store.Queries, p authz.Principal) error) error {
	return s.tx(ctx, func(ctx context.Context, tx pgx.Tx, q *store.Queries, p authz.Principal) error {
		t, err := q.GetTask(ctx, taskID)
		if err != nil {
			return err
		}
		if err := s.checkManage(ctx, tx, q, p, t.ProjectID); err != nil {
			return err
		}
		return fn(ctx, tx, q, p)
	})
}

// CreateTask adds a task to a project.
func (s *Service) CreateTask(ctx context.Context, projectID uuid.UUID, in TaskInput) (t store.ProjectTask, err error) {
	err = s.manageProject(ctx, projectID, func(ctx context.Context, tx pgx.Tx, q *store.Queries, p authz.Principal) error {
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
	err = s.manageTask(ctx, id, func(ctx context.Context, tx pgx.Tx, q *store.Queries, _ authz.Principal) error {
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
	return s.manageTask(ctx, id, func(ctx context.Context, tx pgx.Tx, q *store.Queries, _ authz.Principal) error {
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
