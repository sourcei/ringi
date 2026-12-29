package timesheet

import (
	"context"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/sourcei/ringi/backend/internal/platform/authz"
	"github.com/sourcei/ringi/backend/internal/platform/civil"
	"github.com/sourcei/ringi/backend/internal/platform/db"
	"github.com/sourcei/ringi/backend/internal/platform/ids"
	"github.com/sourcei/ringi/backend/internal/platform/problem"
	"github.com/sourcei/ringi/backend/internal/timesheet/store"
)

// To-do statuses. Overdue is derived: unfinished and past its due date.
const (
	TodoOpen    = "open"
	TodoDone    = "done"
	TodoOverdue = "overdue"
)

// To-do errors.
var (
	ErrTodoNeedsTask = problem.Validation(problem.FieldError{Field: "task_id", Code: "required"})
	ErrTodoOrder     = problem.New(http.StatusUnprocessableEntity, "order_mismatch", "The order must list every to-do planned for that day")
)

// TodoLog is one logging of a to-do's time to the timesheet.
type TodoLog struct {
	TaskID    uuid.UUID
	Date      civil.Date
	Minutes   int
	WeekStart civil.Date
	LoggedAt  time.Time
}

// Todo is a to-do with its derived status and logged time.
type Todo struct {
	store.GetTodoRow
	Status string
	Logged int
	Logs   []TodoLog
}

// TodoDay is a day's to-dos, plus unfinished earlier ones when it is today.
type TodoDay struct {
	Day     civil.Date
	Today   civil.Date
	Items   []Todo
	Carried []Todo
}

// TodoInput is what a person sets on a to-do.
type TodoInput struct {
	Title     string
	Note      *string
	Day       civil.Date
	DueDate   *civil.Date
	Estimate  *int
	ProjectID *uuid.UUID
	TaskID    *uuid.UUID
}

// TodoLogInput logs a to-do's time.
type TodoLogInput struct {
	Minutes int
	TaskID  *uuid.UUID
	Date    *civil.Date
}

func todoStatus(t store.GetTodoRow, today civil.Date) string {
	switch {
	case t.DoneAt != nil:
		return TodoDone
	case t.DueDate != nil && t.DueDate.Before(today):
		return TodoOverdue
	}
	return TodoOpen
}

// todos attaches status and logs to rows.
func todos(ctx context.Context, q *store.Queries, rows []store.GetTodoRow, today civil.Date) ([]Todo, error) {
	out := make([]Todo, 0, len(rows))
	if len(rows) == 0 {
		return out, nil
	}
	idList := make([]uuid.UUID, 0, len(rows))
	for _, r := range rows {
		idList = append(idList, r.ID)
	}
	logs, err := q.TodoLogs(ctx, idList)
	if err != nil {
		return nil, err
	}
	byTodo := map[uuid.UUID][]TodoLog{}
	for _, l := range logs {
		byTodo[l.TodoID] = append(byTodo[l.TodoID], TodoLog{TaskID: l.TaskID, Date: l.WorkDate, Minutes: int(l.Minutes), WeekStart: l.WeekStart, LoggedAt: l.LoggedAt})
	}
	for _, r := range rows {
		t := Todo{GetTodoRow: r, Status: todoStatus(r, today), Logs: byTodo[r.ID]}
		if t.Logs == nil {
			t.Logs = []TodoLog{}
		}
		for _, l := range t.Logs {
			t.Logged += l.Minutes
		}
		out = append(out, t)
	}
	return out, nil
}

// myTodo loads one of the caller's to-dos; anyone else's is not found.
func (s *Service) myTodo(ctx context.Context, q *store.Queries, me Person, id uuid.UUID, today civil.Date) (Todo, error) {
	row, err := q.GetTodo(ctx, id)
	if err != nil {
		return Todo{}, err
	}
	if !s.policy.OwnsTodo(me.ID, row.EmployeeID) {
		return Todo{}, ErrNotFound
	}
	out, err := todos(ctx, q, []store.GetTodoRow{row}, today)
	if err != nil {
		return Todo{}, err
	}
	return out[0], nil
}

// MyTodos returns the caller's to-dos for a day (today when nil).
func (s *Service) MyTodos(ctx context.Context, day *civil.Date) (out TodoDay, err error) {
	err = s.tx(ctx, func(ctx context.Context, tx pgx.Tx, q *store.Queries, p authz.Principal) error {
		me, err := s.me(ctx, tx, p)
		if err != nil {
			return err
		}
		today, err := s.today(ctx, tx, me.ID)
		if err != nil {
			return err
		}
		out.Today, out.Day = today, today
		if day != nil {
			out.Day = *day
		}
		rows, err := q.ListTodosForDay(ctx, store.ListTodosForDayParams{EmployeeID: me.ID, Day: out.Day})
		if err != nil {
			return err
		}
		items := make([]store.GetTodoRow, 0, len(rows))
		for _, r := range rows {
			items = append(items, store.GetTodoRow(r))
		}
		if out.Items, err = todos(ctx, q, items, today); err != nil {
			return err
		}
		out.Carried = []Todo{}
		if out.Day == today {
			rows, err := q.CarriedTodos(ctx, store.CarriedTodosParams{EmployeeID: me.ID, Before: today})
			if err != nil {
				return err
			}
			carried := make([]store.GetTodoRow, 0, len(rows))
			for _, r := range rows {
				carried = append(carried, store.GetTodoRow(r))
			}
			if out.Carried, err = todos(ctx, q, carried, today); err != nil {
				return err
			}
		}
		return nil
	})
	return out, err
}

// checkTodoLink requires a project the caller is a member of and, if given,
// one of its tasks.
func (s *Service) checkTodoLink(ctx context.Context, q *store.Queries, me Person, in TodoInput, keep *store.Todo) error {
	if in.ProjectID == nil {
		if in.TaskID != nil {
			return problem.Validation(problem.FieldError{Field: "project_id", Code: "required"})
		}
		return nil
	}
	// An unchanged link stays valid even after the person leaves the project.
	if keep != nil && keep.ProjectID != nil && *keep.ProjectID == *in.ProjectID &&
		((in.TaskID == nil && keep.TaskID == nil) || (in.TaskID != nil && keep.TaskID != nil && *in.TaskID == *keep.TaskID)) {
		return nil
	}
	projects, err := s.memberProjects(ctx, q, me.ID)
	if err != nil {
		return err
	}
	for _, p := range projects {
		if p.Project.ID != *in.ProjectID {
			continue
		}
		if in.TaskID == nil {
			return nil
		}
		for _, t := range p.Tasks {
			if t.ID == *in.TaskID {
				return nil
			}
		}
		return problem.Validation(problem.FieldError{Field: "task_id", Code: "not_allowed"})
	}
	return problem.Validation(problem.FieldError{Field: "project_id", Code: "not_allowed"})
}

func int32Ptr(v *int) *int32 {
	if v == nil {
		return nil
	}
	x := int32(*v)
	return &x
}

func (in *TodoInput) clean() {
	in.Title = strings.TrimSpace(in.Title)
	in.Note = trimPtr(in.Note)
}

func (in TodoInput) validate() error {
	if in.Title == "" {
		return problem.Validation(problem.FieldError{Field: "title", Code: "required"})
	}
	return nil
}

// CreateMyTodo adds a to-do at the end of its day.
func (s *Service) CreateMyTodo(ctx context.Context, in TodoInput) (out Todo, err error) {
	in.clean()
	if err := in.validate(); err != nil {
		return out, err
	}
	err = s.tx(ctx, func(ctx context.Context, tx pgx.Tx, q *store.Queries, p authz.Principal) error {
		me, err := s.me(ctx, tx, p)
		if err != nil {
			return err
		}
		if err := s.checkTodoLink(ctx, q, me, in, nil); err != nil {
			return err
		}
		pos, err := q.NextTodoPosition(ctx, store.NextTodoPositionParams{EmployeeID: me.ID, Day: in.Day})
		if err != nil {
			return err
		}
		id := ids.New()
		if err := q.CreateTodo(ctx, store.CreateTodoParams{ID: id, TenantID: p.TenantID, EmployeeID: me.ID, Day: in.Day, Position: pos,
			Title: in.Title, Note: in.Note, DueDate: in.DueDate, EstimateMinutes: int32Ptr(in.Estimate), ProjectID: in.ProjectID, TaskID: in.TaskID,
			Now: s.clock.Now()}); err != nil {
			return err
		}
		// Titles are personal; the audit event records the fact, not the text.
		if err := s.record(ctx, tx, "todo_created", "todo", id, map[string]any{"day": in.Day.String(), "linked": in.ProjectID != nil}); err != nil {
			return err
		}
		today, err := s.today(ctx, tx, me.ID)
		if err != nil {
			return err
		}
		out, err = s.myTodo(ctx, q, me, id, today)
		return err
	})
	return out, err
}

// UpdateMyTodo changes a to-do; a new day puts it at the end of that day.
func (s *Service) UpdateMyTodo(ctx context.Context, id uuid.UUID, in TodoInput, done bool) (out Todo, err error) {
	in.clean()
	if err := in.validate(); err != nil {
		return out, err
	}
	err = s.tx(ctx, func(ctx context.Context, tx pgx.Tx, q *store.Queries, p authz.Principal) error {
		me, err := s.me(ctx, tx, p)
		if err != nil {
			return err
		}
		cur, err := q.LockTodo(ctx, id)
		if err != nil {
			return err
		}
		if !s.policy.OwnsTodo(me.ID, cur.EmployeeID) {
			return ErrNotFound
		}
		if err := s.checkTodoLink(ctx, q, me, in, &cur); err != nil {
			return err
		}
		now := s.clock.Now()
		pos := cur.Position
		if in.Day != cur.Day {
			if pos, err = q.NextTodoPosition(ctx, store.NextTodoPositionParams{EmployeeID: me.ID, Day: in.Day}); err != nil {
				return err
			}
		}
		doneAt := cur.DoneAt
		switch {
		case done && doneAt == nil:
			doneAt = &now
		case !done:
			doneAt = nil
		}
		if err := q.UpdateTodo(ctx, store.UpdateTodoParams{ID: id, Day: in.Day, Position: pos, Title: in.Title, Note: in.Note, DueDate: in.DueDate,
			EstimateMinutes: int32Ptr(in.Estimate), ProjectID: in.ProjectID, TaskID: in.TaskID, DoneAt: doneAt, Now: now}); err != nil {
			return err
		}
		action := "todo_updated"
		switch {
		case done && cur.DoneAt == nil:
			action = "todo_completed"
		case !done && cur.DoneAt != nil:
			action = "todo_reopened"
		}
		if err := s.record(ctx, tx, action, "todo", id, map[string]any{"day": in.Day.String(), "linked": in.ProjectID != nil}); err != nil {
			return err
		}
		today, err := s.today(ctx, tx, me.ID)
		if err != nil {
			return err
		}
		out, err = s.myTodo(ctx, q, me, id, today)
		return err
	})
	return out, err
}

// ReorderMyTodos sets the order of a day's to-dos.
func (s *Service) ReorderMyTodos(ctx context.Context, day civil.Date, order []uuid.UUID) error {
	return s.tx(ctx, func(ctx context.Context, tx pgx.Tx, q *store.Queries, p authz.Principal) error {
		me, err := s.me(ctx, tx, p)
		if err != nil {
			return err
		}
		have, err := q.DayTodoIDs(ctx, store.DayTodoIDsParams{EmployeeID: me.ID, Day: day})
		if err != nil {
			return err
		}
		if len(have) != len(order) {
			return ErrTodoOrder
		}
		set := map[uuid.UUID]bool{}
		for _, id := range have {
			set[id] = true
		}
		now := s.clock.Now()
		for i, id := range order {
			if !set[id] {
				return ErrTodoOrder
			}
			delete(set, id)
			if err := q.SetTodoPosition(ctx, store.SetTodoPositionParams{ID: id, Position: int32(i + 1), Now: now}); err != nil {
				return err
			}
		}
		return s.record(ctx, tx, "todos_reordered", "employee", me.ID, map[string]any{"day": day.String(), "count": len(order)})
	})
}

// DeleteMyTodo removes a to-do. Time logged from it stays in the timesheet.
func (s *Service) DeleteMyTodo(ctx context.Context, id uuid.UUID) error {
	return s.tx(ctx, func(ctx context.Context, tx pgx.Tx, q *store.Queries, p authz.Principal) error {
		me, err := s.me(ctx, tx, p)
		if err != nil {
			return err
		}
		cur, err := q.LockTodo(ctx, id)
		if err != nil {
			return err
		}
		if !s.policy.OwnsTodo(me.ID, cur.EmployeeID) {
			return ErrNotFound
		}
		if _, err := q.DeleteTodo(ctx, id); err != nil {
			return err
		}
		return s.record(ctx, tx, "todo_deleted", "todo", id, map[string]any{"day": cur.Day.String()})
	})
}

// noteWith adds a to-do's title to an entry's note, within the 500-character
// limit.
func noteWith(note *string, title string) *string {
	n := title
	if note != nil && *note != "" {
		if strings.Contains(*note, title) {
			return note
		}
		n = *note + "; " + title
	}
	if r := []rune(n); len(r) > 500 {
		n = string(r[:500])
	}
	return &n
}

// LogMyTodo adds a to-do's time to the timesheet entry for its task and day.
func (s *Service) LogMyTodo(ctx context.Context, id uuid.UUID, in TodoLogInput) (out Todo, err error) {
	err = s.tx(ctx, func(ctx context.Context, tx pgx.Tx, q *store.Queries, p authz.Principal) error {
		me, err := s.me(ctx, tx, p)
		if err != nil {
			return err
		}
		cur, err := q.LockTodo(ctx, id)
		if err != nil {
			return err
		}
		if !s.policy.OwnsTodo(me.ID, cur.EmployeeID) {
			return ErrNotFound
		}
		taskID := cur.TaskID
		if in.TaskID != nil {
			taskID = in.TaskID
		}
		if taskID == nil {
			return ErrTodoNeedsTask
		}
		date := cur.Day
		if in.Date != nil {
			date = *in.Date
		}
		today, err := s.today(ctx, tx, me.ID)
		if err != nil {
			return err
		}
		if date.After(today) {
			return problem.Validation(problem.FieldError{Field: "date", Code: "must_be_past"})
		}
		task, err := q.GetTask(ctx, *taskID)
		if db.IsNoRows(err) {
			return problem.Validation(problem.FieldError{Field: "task_id", Code: "not_allowed"})
		}
		if err != nil {
			return err
		}
		if err := s.checkTodoLink(ctx, q, me, TodoInput{ProjectID: &task.ProjectID, TaskID: taskID}, nil); err != nil {
			return err
		}
		now := s.clock.Now()
		week := date.AddDays(1 - date.ISOWeekday())
		t, err := optional(q.GetTimesheetByWeekForUpdate(ctx, store.GetTimesheetByWeekForUpdateParams{EmployeeID: me.ID, WeekStart: week}))
		if err != nil {
			return err
		}
		if t != nil {
			if err := editable(t.Status); err != nil {
				return err
			}
		} else {
			row, err := q.CreateTimesheet(ctx, store.CreateTimesheetParams{ID: ids.New(), TenantID: p.TenantID, EmployeeID: me.ID, WeekStart: week, Now: now})
			if err != nil {
				return err
			}
			t = &row
		}
		dayTotal, err := q.DayMinutes(ctx, store.DayMinutesParams{TimesheetID: t.ID, WorkDate: date})
		if err != nil {
			return err
		}
		if int(dayTotal)+in.Minutes > 24*60 {
			return problem.Validation(problem.FieldError{Field: "minutes", Code: "day_over_24_hours"})
		}
		entry, err := q.GetEntryForUpdate(ctx, store.GetEntryForUpdateParams{TimesheetID: t.ID, TaskID: *taskID, WorkDate: date})
		switch {
		case db.IsNoRows(err):
			if err := q.InsertEntry(ctx, store.InsertEntryParams{ID: ids.New(), TenantID: p.TenantID, TimesheetID: t.ID, TaskID: *taskID,
				WorkDate: date, Minutes: int32(in.Minutes), Note: noteWith(nil, cur.Title), Now: now}); err != nil {
				return err
			}
		case err != nil:
			return err
		default:
			if err := q.UpdateEntryMinutes(ctx, store.UpdateEntryMinutesParams{ID: entry.ID, Minutes: entry.Minutes + int32(in.Minutes),
				Note: noteWith(entry.Note, cur.Title)}); err != nil {
				return err
			}
		}
		if t.Status == StatusRejected {
			if _, err := q.SetTimesheetStatus(ctx, store.SetTimesheetStatusParams{ID: t.ID, Status: StatusDraft, Now: now}); err != nil {
				return err
			}
		}
		if err := q.InsertTodoLog(ctx, store.InsertTodoLogParams{ID: ids.New(), TenantID: p.TenantID, TodoID: id, TimesheetID: t.ID, TaskID: *taskID,
			WorkDate: date, Minutes: int32(in.Minutes), Now: now}); err != nil {
			return err
		}
		// Logging links an unlinked to-do to the task it was logged against.
		if cur.TaskID == nil {
			if err := q.SetTodoTask(ctx, store.SetTodoTaskParams{ID: id, ProjectID: &task.ProjectID, TaskID: taskID, Now: now}); err != nil {
				return err
			}
		}
		if err := s.record(ctx, tx, "todo_logged", "todo", id, map[string]any{"timesheet_id": t.ID.String(), "task_id": taskID.String(),
			"date": date.String(), "minutes": in.Minutes}); err != nil {
			return err
		}
		out, err = s.myTodo(ctx, q, me, id, today)
		return err
	})
	return out, err
}
