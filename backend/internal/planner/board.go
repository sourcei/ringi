package planner

import (
	"context"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/sourcei/ringi/backend/internal/planner/store"
	"github.com/sourcei/ringi/backend/internal/platform/authz"
	"github.com/sourcei/ringi/backend/internal/platform/db"
	"github.com/sourcei/ringi/backend/internal/platform/ids"
	"github.com/sourcei/ringi/backend/internal/platform/page"
	"github.com/sourcei/ringi/backend/internal/platform/problem"
)

// Board is a project's columns and issues.
type Board struct {
	Access  Access
	Columns []store.IssueColumn
	Issues  []Issue
	Members []Member
}

// ColumnInput is one column of a board, in order.
type ColumnInput struct {
	ID       *uuid.UUID
	Name     string
	Category string
}

// defaultColumns start every board. Migration 00022 gives existing projects
// the same ones.
var defaultColumns = []ColumnInput{
	{Name: "To do", Category: CategoryTodo},
	{Name: "In progress", Category: CategoryInProgress},
	{Name: "In review", Category: CategoryInProgress},
	{Name: "Done", Category: CategoryDone},
}

// ProjectCreated gives a new project its default columns.
func (s *Service) ProjectCreated(ctx context.Context, tx pgx.Tx, projectID uuid.UUID) error {
	tenantID, ok := db.TenantID(ctx)
	if !ok {
		return db.ErrNoTenant
	}
	q := store.New(tx)
	for i, c := range defaultColumns {
		if err := q.CreateColumn(ctx, store.CreateColumnParams{ID: ids.New(), TenantID: tenantID, ProjectID: projectID, Name: c.Name, Category: c.Category,
			Position: int32(i), Now: s.clock.Now()}); err != nil {
			return err
		}
	}
	return nil
}

// ListProjects lists the projects whose board the caller can open.
func (s *Service) ListProjects(ctx context.Context, archived bool, pg page.Request) (items []Project, next *string, canCreate bool, err error) {
	err = s.tx(ctx, func(ctx context.Context, tx pgx.Tx, _ *store.Queries, p authz.Principal) error {
		items, next, canCreate, err = s.projects.List(ctx, tx, p, archived, pg)
		return err
	})
	return items, next, canCreate, err
}

// GetBoard returns a project's board.
func (s *Service) GetBoard(ctx context.Context, projectID uuid.UUID) (out Board, err error) {
	err = s.tx(ctx, func(ctx context.Context, tx pgx.Tx, q *store.Queries, p authz.Principal) error {
		a, err := s.projects.Access(ctx, tx, p, projectID)
		if err != nil {
			return err
		}
		out, err = s.board(ctx, tx, q, p, a)
		return err
	})
	return out, err
}

func (s *Service) board(ctx context.Context, tx pgx.Tx, q *store.Queries, p authz.Principal, a Access) (Board, error) {
	out := Board{Access: a}
	var err error
	if out.Columns, err = q.ListColumns(ctx, a.Project.ID); err != nil {
		return out, err
	}
	rows, err := q.BoardIssues(ctx, store.BoardIssuesParams{ProjectID: a.Project.ID, ClosedSince: s.clock.Now().Add(-doneWindow)})
	if err != nil {
		return out, err
	}
	for i := range rows {
		rows[i].Description = nil
	}
	if out.Issues, err = s.issues(ctx, tx, p, a, rows); err != nil {
		return out, err
	}
	out.Members, err = s.projects.Members(ctx, tx, a.Project.ID)
	return out, err
}

// validateColumns checks names and that the board has room for both open and
// finished work.
func validateColumns(in []ColumnInput) error {
	var errs []problem.FieldError
	names, keep := map[string]bool{}, map[uuid.UUID]bool{}
	open, done := false, false
	for i := range in {
		f := func(name string) string { return fmt.Sprintf("columns.%d.%s", i, name) }
		in[i].Name = strings.TrimSpace(in[i].Name)
		n := strings.ToLower(in[i].Name)
		switch {
		case n == "":
			errs = append(errs, problem.FieldError{Field: f("name"), Code: "required"})
		case names[n]:
			errs = append(errs, problem.FieldError{Field: f("name"), Code: "name_taken"})
		}
		names[n] = true
		if id := in[i].ID; id != nil {
			if keep[*id] {
				errs = append(errs, problem.FieldError{Field: f("id"), Code: "invalid"})
			}
			keep[*id] = true
		}
		if in[i].Category == CategoryDone {
			done = true
		} else {
			open = true
		}
	}
	if !open {
		errs = append(errs, problem.FieldError{Field: "columns", Code: "no_open_column"})
	}
	if !done {
		errs = append(errs, problem.FieldError{Field: "columns", Code: "no_done_column"})
	}
	if len(errs) > 0 {
		return problem.Validation(errs...)
	}
	return nil
}

// SetColumns replaces a board's columns. Issues follow their column: when its
// category changes to or from done, they close or reopen.
func (s *Service) SetColumns(ctx context.Context, projectID uuid.UUID, in []ColumnInput) (out Board, err error) {
	if err := validateColumns(in); err != nil {
		return out, err
	}
	err = s.tx(ctx, func(ctx context.Context, tx pgx.Tx, q *store.Queries, p authz.Principal) error {
		a, err := s.writable(ctx, tx, p, projectID)
		if err != nil {
			return err
		}
		if err := s.policy.CanManageBoard(a); err != nil {
			return err
		}
		current, err := q.LockColumns(ctx, projectID)
		if err != nil {
			return err
		}
		left := make(map[uuid.UUID]store.IssueColumn, len(current))
		for _, c := range current {
			left[c.ID] = c
		}
		now := s.clock.Now()
		names := make([]string, 0, len(in))
		for i, c := range in {
			names = append(names, c.Name)
			if c.ID == nil {
				if err := q.CreateColumn(ctx, store.CreateColumnParams{ID: ids.New(), TenantID: p.TenantID, ProjectID: projectID, Name: c.Name,
					Category: c.Category, Position: int32(i), Now: now}); err != nil {
					return err
				}
				continue
			}
			was, ok := left[*c.ID]
			if !ok {
				return problem.Validation(problem.FieldError{Field: fmt.Sprintf("columns.%d.id", i), Code: "not_found"})
			}
			delete(left, *c.ID)
			if err := q.UpdateColumn(ctx, store.UpdateColumnParams{ID: *c.ID, Name: c.Name, Category: c.Category, Position: int32(i), Now: now}); err != nil {
				return err
			}
			switch {
			case c.Category == CategoryDone && was.Category != CategoryDone:
				err = q.CloseColumnIssues(ctx, store.CloseColumnIssuesParams{ColumnID: *c.ID, Now: now})
			case c.Category != CategoryDone && was.Category == CategoryDone:
				err = q.ReopenColumnIssues(ctx, *c.ID)
			}
			if err != nil {
				return err
			}
		}
		for id := range left {
			n, err := q.CountColumnIssues(ctx, id)
			if err != nil {
				return err
			}
			if n > 0 {
				return ErrColumnNotEmpty
			}
			if err := q.DeleteColumn(ctx, id); err != nil {
				return err
			}
		}
		if err := s.record(ctx, tx, "columns_set", "project", projectID, map[string]any{"columns": names}); err != nil {
			return err
		}
		out, err = s.board(ctx, tx, q, p, a)
		return err
	})
	return out, err
}
