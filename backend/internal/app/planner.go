package app

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/sourcei/ringi/backend/internal/employee"
	"github.com/sourcei/ringi/backend/internal/planner"
	"github.com/sourcei/ringi/backend/internal/platform/authz"
	"github.com/sourcei/ringi/backend/internal/platform/page"
	"github.com/sourcei/ringi/backend/internal/timesheet"
)

// plannerProjects adapts the timesheet module's projects to planner.Projects.
type plannerProjects struct {
	ts  *timesheet.Service
	dir employee.Directory
}

func toPlannerProject(p timesheet.Project) planner.Project {
	return planner.Project{ID: p.ID, Key: p.Key, Name: p.Name, TrackTime: p.TrackTime, Code: p.Code, Description: p.Description, ClientID: p.ClientID,
		ClientName: p.ClientName, BudgetMinutes: p.BudgetMinutes, CreatedAt: p.CreatedAt, UpdatedAt: p.UpdatedAt, ArchivedAt: p.ArchivedAt}
}

func (a plannerProjects) Access(ctx context.Context, tx pgx.Tx, p authz.Principal, id uuid.UUID) (planner.Access, error) {
	x, err := a.ts.ProjectAccess(ctx, tx, p, id)
	return planner.Access{Project: toPlannerProject(x.Project), Lead: x.Lead, Self: x.Self}, err
}

func (a plannerProjects) List(ctx context.Context, tx pgx.Tx, p authz.Principal, archived bool, pg page.Request) ([]planner.Project, *string, bool, error) {
	rows, next, canCreate, err := a.ts.MemberProjectsPage(ctx, tx, p, timesheet.ListParams{IncludeArchived: archived, Page: pg})
	out := make([]planner.Project, 0, len(rows))
	for _, r := range rows {
		out = append(out, toPlannerProject(r))
	}
	return out, next, canCreate, err
}

func (a plannerProjects) Members(ctx context.Context, tx pgx.Tx, id uuid.UUID) ([]planner.Member, error) {
	rows, err := a.ts.ProjectMembers(ctx, tx, id)
	out := make([]planner.Member, 0, len(rows))
	for _, m := range rows {
		out = append(out, planner.Member{ID: m.ID, Name: m.Name, Code: m.Code, Lead: m.Lead})
	}
	return out, err
}

func (a plannerProjects) Names(ctx context.Context, tx pgx.Tx, ids []uuid.UUID) (map[uuid.UUID]string, error) {
	people, err := a.dir.ByIDs(ctx, tx, ids)
	out := make(map[uuid.UUID]string, len(people))
	for id, p := range people {
		out[id] = p.Name
	}
	return out, err
}
