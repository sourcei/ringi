package planner

import (
	"context"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/sourcei/ringi/backend/internal/planner/store"
	"github.com/sourcei/ringi/backend/internal/platform/authz"
	"github.com/sourcei/ringi/backend/internal/platform/civil"
	"github.com/sourcei/ringi/backend/internal/platform/db"
	"github.com/sourcei/ringi/backend/internal/platform/ids"
	"github.com/sourcei/ringi/backend/internal/platform/page"
	"github.com/sourcei/ringi/backend/internal/platform/problem"
)

// positionGap is the space left between neighbours in a column.
const positionGap = 1024

// Issue is an issue with its key and people's names.
type Issue struct {
	Row          store.Issue
	Key          string
	AssigneeName *string
	ReporterName *string
	CanDelete    bool
}

// IssueInput is the writable part of an issue.
type IssueInput struct {
	Title       string
	Description *string
	Type        string
	Priority    string
	AssigneeID  *uuid.UUID
	DueDate     *civil.Date
	Estimate    *int32
	Labels      []string
	ColumnID    *uuid.UUID // only when creating
}

// IssueFilter narrows an issue list.
type IssueFilter struct {
	Query      string
	ColumnID   *uuid.UUID
	AssigneeID *uuid.UUID
	Type       *string
	Priority   *string
	Label      *string
	OpenOnly   bool
	Page       page.Request
}

// clean trims the input and drops labels repeated in another case.
func (in *IssueInput) clean() error {
	in.Title = strings.TrimSpace(in.Title)
	if in.Title == "" {
		return problem.Validation(problem.FieldError{Field: "title", Code: "required"})
	}
	if in.Description != nil && strings.TrimSpace(*in.Description) == "" {
		in.Description = nil
	}
	labels := []string{}
	for _, l := range in.Labels {
		l = strings.TrimSpace(l)
		if l != "" && !slices.ContainsFunc(labels, func(x string) bool { return strings.EqualFold(x, l) }) {
			labels = append(labels, l)
		}
	}
	in.Labels = labels
	return nil
}

// issueNumber reads a search such as "42" or "PRT-42" as an issue number.
func issueNumber(query, projectKey string) *int32 {
	query = strings.TrimSpace(query)
	if k := projectKey + "-"; len(query) > len(k) && strings.EqualFold(query[:len(k)], k) {
		query = query[len(k):]
	}
	n, err := strconv.ParseInt(query, 10, 32)
	if err != nil || n < 1 {
		return nil
	}
	v := int32(n)
	return &v
}

func (s *Service) issues(ctx context.Context, tx pgx.Tx, p authz.Principal, a Access, rows []store.Issue) ([]Issue, error) {
	var people []uuid.UUID
	for _, r := range rows {
		for _, id := range []*uuid.UUID{r.AssigneeID, r.ReporterID} {
			if id != nil && !slices.Contains(people, *id) {
				people = append(people, *id)
			}
		}
	}
	names := map[uuid.UUID]string{}
	if len(people) > 0 {
		var err error
		if names, err = s.projects.Names(ctx, tx, people); err != nil {
			return nil, err
		}
	}
	name := func(id *uuid.UUID) *string {
		if id == nil {
			return nil
		}
		if n, ok := names[*id]; ok {
			return &n
		}
		return nil
	}
	out := make([]Issue, 0, len(rows))
	for _, r := range rows {
		out = append(out, Issue{Row: r, Key: a.Project.Key + "-" + strconv.Itoa(int(r.Number)), AssigneeName: name(r.AssigneeID),
			ReporterName: name(r.ReporterID), CanDelete: a.Project.ArchivedAt == nil && s.policy.CanDelete(a, p.UserID, r.CreatedBy)})
	}
	return out, nil
}

func (s *Service) issue(ctx context.Context, tx pgx.Tx, p authz.Principal, a Access, r store.Issue) (Issue, error) {
	out, err := s.issues(ctx, tx, p, a, []store.Issue{r})
	if err != nil {
		return Issue{}, err
	}
	return out[0], nil
}

// ListIssues lists a project's issues, newest first.
func (s *Service) ListIssues(ctx context.Context, projectID uuid.UUID, f IssueFilter) (out []Issue, next *string, err error) {
	err = s.tx(ctx, func(ctx context.Context, tx pgx.Tx, q *store.Queries, p authz.Principal) error {
		a, err := s.projects.Access(ctx, tx, p, projectID)
		if err != nil {
			return err
		}
		arg := store.ListIssuesParams{ProjectID: projectID, ColumnID: f.ColumnID, AssigneeID: f.AssigneeID, Type: f.Type, Priority: f.Priority,
			Label: f.Label, OpenOnly: f.OpenOnly, Q: strings.TrimSpace(f.Query), QNumber: issueNumber(f.Query, a.Project.Key), RowLimit: f.Page.Fetch()}
		if f.Page.After != nil {
			n, err := strconv.ParseInt(f.Page.After.Key, 10, 32)
			if err != nil {
				return page.ErrBadCursor
			}
			v := int32(n)
			arg.AfterNumber = &v
		}
		rows, err := q.ListIssues(ctx, arg)
		if err != nil {
			return err
		}
		rows, next = page.Trim(f.Page, rows, func(r store.Issue) (string, uuid.UUID) { return strconv.Itoa(int(r.Number)), r.ID })
		out, err = s.issues(ctx, tx, p, a, rows)
		return err
	})
	return out, next, err
}

// GetIssue returns an issue.
func (s *Service) GetIssue(ctx context.Context, id uuid.UUID) (out Issue, err error) {
	err = s.tx(ctx, func(ctx context.Context, tx pgx.Tx, q *store.Queries, p authz.Principal) error {
		r, err := q.GetIssue(ctx, id)
		if err != nil {
			return err
		}
		a, err := s.projects.Access(ctx, tx, p, r.ProjectID)
		if err != nil {
			return err
		}
		out, err = s.issue(ctx, tx, p, a, r)
		return err
	})
	return out, err
}

// checkAssignee allows people on the project, and whoever already has it.
func (s *Service) checkAssignee(ctx context.Context, tx pgx.Tx, projectID uuid.UUID, id, current *uuid.UUID) error {
	if id == nil || (current != nil && *current == *id) {
		return nil
	}
	members, err := s.projects.Members(ctx, tx, projectID)
	if err != nil {
		return err
	}
	if !slices.ContainsFunc(members, func(m Member) bool { return m.ID == *id }) {
		return problem.Validation(problem.FieldError{Field: "assignee_id", Code: "not_member"})
	}
	return nil
}

// CreateIssue adds an issue at the end of a column.
func (s *Service) CreateIssue(ctx context.Context, projectID uuid.UUID, in IssueInput) (out Issue, err error) {
	if err := in.clean(); err != nil {
		return out, err
	}
	err = s.tx(ctx, func(ctx context.Context, tx pgx.Tx, q *store.Queries, p authz.Principal) error {
		a, err := s.writable(ctx, tx, p, projectID)
		if err != nil {
			return err
		}
		if err := s.checkAssignee(ctx, tx, projectID, in.AssigneeID, nil); err != nil {
			return err
		}
		columnID := in.ColumnID
		if columnID == nil {
			cols, err := q.ListColumns(ctx, projectID)
			if err != nil {
				return err
			}
			if len(cols) == 0 {
				return ErrNotFound
			}
			columnID = &cols[0].ID
		}
		col, err := s.lockColumn(ctx, q, projectID, *columnID)
		if err != nil {
			return err
		}
		pos, err := q.LastPosition(ctx, store.LastPositionParams{ColumnID: col.ID, ExceptID: uuid.Nil})
		if err != nil {
			return err
		}
		n, err := q.NextIssueNumber(ctx, store.NextIssueNumberParams{TenantID: p.TenantID, ProjectID: projectID})
		if err != nil {
			return err
		}
		now := s.clock.Now()
		r, err := q.CreateIssue(ctx, store.CreateIssueParams{ID: ids.New(), TenantID: p.TenantID, ProjectID: projectID, Number: n, Title: in.Title,
			Description: in.Description, Type: in.Type, Priority: in.Priority, ColumnID: col.ID, Position: pos + positionGap, AssigneeID: in.AssigneeID,
			ReporterID: a.Self, CreatedBy: p.UserID, DueDate: in.DueDate, EstimateMinutes: in.Estimate, Labels: in.Labels, Now: now,
			ClosedAt: closedAt(col, nil, now)})
		if err != nil {
			return err
		}
		if out, err = s.issue(ctx, tx, p, a, r); err != nil {
			return err
		}
		return s.record(ctx, tx, "issue_created", "issue", r.ID, map[string]any{"project_id": projectID, "key": out.Key, "column": col.Name})
	})
	return out, err
}

func (s *Service) lockColumn(ctx context.Context, q *store.Queries, projectID, id uuid.UUID) (store.IssueColumn, error) {
	c, err := q.LockColumn(ctx, store.LockColumnParams{ProjectID: projectID, ID: id})
	if db.IsNoRows(err) {
		return c, problem.Validation(problem.FieldError{Field: "column_id", Code: "not_found"})
	}
	return c, err
}

// closedAt is when an issue in col was finished: it keeps the time it already
// had, and open columns clear it.
func closedAt(col store.IssueColumn, current *time.Time, now time.Time) *time.Time {
	switch {
	case col.Category != CategoryDone:
		return nil
	case current != nil:
		return current
	}
	return &now
}

// UpdateIssue replaces an issue's details.
func (s *Service) UpdateIssue(ctx context.Context, id uuid.UUID, in IssueInput) (out Issue, err error) {
	if err := in.clean(); err != nil {
		return out, err
	}
	err = s.tx(ctx, func(ctx context.Context, tx pgx.Tx, q *store.Queries, p authz.Principal) error {
		was, err := q.LockIssue(ctx, id)
		if err != nil {
			return err
		}
		a, err := s.writable(ctx, tx, p, was.ProjectID)
		if err != nil {
			return err
		}
		if err := s.checkAssignee(ctx, tx, was.ProjectID, in.AssigneeID, was.AssigneeID); err != nil {
			return err
		}
		r, err := q.UpdateIssue(ctx, store.UpdateIssueParams{ID: id, Title: in.Title, Description: in.Description, Type: in.Type, Priority: in.Priority,
			AssigneeID: in.AssigneeID, DueDate: in.DueDate, EstimateMinutes: in.Estimate, Labels: in.Labels, Now: s.clock.Now()})
		if err != nil {
			return err
		}
		if changes := diff(was, r); len(changes) > 0 {
			if err := s.record(ctx, tx, "issue_updated", "issue", id, map[string]any{"changes": changes}); err != nil {
				return err
			}
		}
		out, err = s.issue(ctx, tx, p, a, r)
		return err
	})
	return out, err
}

// diff lists what changed, as field → {from, to}. Titles and descriptions are
// free text, so only the fact that they changed is recorded.
func diff(a, b store.Issue) map[string]any {
	out := map[string]any{}
	set := func(field string, changed bool, from, to any) {
		if changed {
			out[field] = map[string]any{"from": from, "to": to}
		}
	}
	if a.Title != b.Title {
		out["title"] = map[string]any{}
	}
	if !same(a.Description, b.Description) {
		out["description"] = map[string]any{}
	}
	set("type", a.Type != b.Type, a.Type, b.Type)
	set("priority", a.Priority != b.Priority, a.Priority, b.Priority)
	set("assignee_id", !same(a.AssigneeID, b.AssigneeID), a.AssigneeID, b.AssigneeID)
	set("due_date", !same(a.DueDate, b.DueDate), dateString(a.DueDate), dateString(b.DueDate))
	set("estimate_minutes", !same(a.EstimateMinutes, b.EstimateMinutes), a.EstimateMinutes, b.EstimateMinutes)
	set("labels", !slices.Equal(a.Labels, b.Labels), a.Labels, b.Labels)
	return out
}

func same[T comparable](a, b *T) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}

func dateString(d *civil.Date) *string {
	if d == nil {
		return nil
	}
	v := d.String()
	return &v
}

// MoveIssue puts an issue in a column, above beforeID or at the end. The
// column is locked before the issue, the same order SetColumns uses.
func (s *Service) MoveIssue(ctx context.Context, id, columnID uuid.UUID, beforeID *uuid.UUID) (out Issue, err error) {
	if beforeID != nil && *beforeID == id {
		return out, problem.Validation(problem.FieldError{Field: "before_id", Code: "invalid"})
	}
	err = s.tx(ctx, func(ctx context.Context, tx pgx.Tx, q *store.Queries, p authz.Principal) error {
		seen, err := q.GetIssue(ctx, id)
		if err != nil {
			return err
		}
		a, err := s.writable(ctx, tx, p, seen.ProjectID)
		if err != nil {
			return err
		}
		col, err := s.lockColumn(ctx, q, seen.ProjectID, columnID)
		if err != nil {
			return err
		}
		was, err := q.LockIssue(ctx, id)
		if err != nil {
			return err
		}
		pos, err := s.place(ctx, q, id, columnID, beforeID)
		if err != nil {
			return err
		}
		now := s.clock.Now()
		r, err := q.MoveIssue(ctx, store.MoveIssueParams{ID: id, ColumnID: columnID, Position: pos, ClosedAt: closedAt(col, was.ClosedAt, now), Now: now})
		if err != nil {
			return err
		}
		action, data := "issue_reordered", map[string]any{"column": col.Name}
		if was.ColumnID != columnID {
			cols, err := q.ListColumns(ctx, was.ProjectID)
			if err != nil {
				return err
			}
			from := ""
			for _, c := range cols {
				if c.ID == was.ColumnID {
					from = c.Name
				}
			}
			action, data = "issue_moved", map[string]any{"from": from, "to": col.Name}
		}
		if err := s.record(ctx, tx, action, "issue", id, data); err != nil {
			return err
		}
		out, err = s.issue(ctx, tx, p, a, r)
		return err
	})
	return out, err
}

// place returns the position for an issue above beforeID, or at the end,
// renumbering the column when there is no room left between neighbours.
func (s *Service) place(ctx context.Context, q *store.Queries, id, columnID uuid.UUID, beforeID *uuid.UUID) (int64, error) {
	if beforeID == nil {
		last, err := q.LastPosition(ctx, store.LastPositionParams{ColumnID: columnID, ExceptID: id})
		return last + positionGap, err
	}
	for range 2 {
		next, err := q.GetIssue(ctx, *beforeID)
		if db.IsNoRows(err) || (err == nil && next.ColumnID != columnID) {
			return 0, problem.Validation(problem.FieldError{Field: "before_id", Code: "not_found"})
		}
		if err != nil {
			return 0, err
		}
		prev, err := q.PositionBefore(ctx, store.PositionBeforeParams{ColumnID: columnID, ExceptID: id, Position: next.Position})
		if err != nil {
			return 0, err
		}
		if next.Position-prev > 1 {
			return prev + (next.Position-prev)/2, nil
		}
		if err := q.SpreadColumn(ctx, store.SpreadColumnParams{ColumnID: columnID, Gap: positionGap}); err != nil {
			return 0, err
		}
	}
	return 0, problem.Validation(problem.FieldError{Field: "before_id", Code: "invalid"})
}

// DeleteIssue removes an issue. Its number is not given out again.
func (s *Service) DeleteIssue(ctx context.Context, id uuid.UUID) error {
	return s.tx(ctx, func(ctx context.Context, tx pgx.Tx, q *store.Queries, p authz.Principal) error {
		r, err := q.LockIssue(ctx, id)
		if err != nil {
			return err
		}
		a, err := s.writable(ctx, tx, p, r.ProjectID)
		if err != nil {
			return err
		}
		if !s.policy.CanDelete(a, p.UserID, r.CreatedBy) {
			return problem.ErrForbidden
		}
		if err := q.DeleteIssue(ctx, id); err != nil {
			return err
		}
		return s.record(ctx, tx, "issue_deleted", "issue", id, map[string]any{"project_id": r.ProjectID, "key": a.Project.Key + "-" + strconv.Itoa(int(r.Number))})
	})
}
