package app_test

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

func todoTitles(r resp, key string) []string {
	var out []string
	for _, it := range r.Body[key].([]any) {
		out = append(out, it.(map[string]any)["title"].(string))
	}
	return out
}

func TestTodos(t *testing.T) {
	h := newHarness(t)
	f := h.timesheetFixture("todos")
	slug := f.a.slug
	ist, _ := time.LoadLocation("Asia/Kolkata")
	h.clock.Set(time.Date(2026, 3, 4, 10, 0, 0, 0, ist)) // Wednesday
	eve := h.loginAs(slug, "eve@example.com")

	// Validation: a title is needed, links must be to Eve's own projects.
	h.expectProblem(h.do("POST", "/api/v1/me/todos", eve, map[string]any{"title": "  ", "day": "2026-03-04"}), http.StatusUnprocessableEntity, "validation_failed")
	h.expectProblem(h.do("POST", "/api/v1/me/todos", eve, map[string]any{"title": "X", "day": "2026-03-04", "project_id": f.other}), http.StatusUnprocessableEntity, "validation_failed")
	h.expectProblem(h.do("POST", "/api/v1/me/todos", eve, map[string]any{"title": "X", "day": "2026-03-04", "project_id": f.project, "task_id": f.otherTask}), http.StatusUnprocessableEntity, "validation_failed")
	h.expectProblem(h.do("POST", "/api/v1/me/todos", eve, map[string]any{"title": "X", "day": "2026-03-04", "task_id": f.build}), http.StatusUnprocessableEntity, "validation_failed")

	// Yesterday's unfinished to-do with a past due date is carried over and overdue.
	old := h.expect(h.do("POST", "/api/v1/me/todos", eve, map[string]any{"title": "Send report", "day": "2026-03-03", "due_date": "2026-03-03"}), http.StatusCreated).Body
	if old["status"] != "overdue" {
		t.Fatalf("overdue: %v", old)
	}
	a := h.expect(h.do("POST", "/api/v1/me/todos", eve, map[string]any{"title": "Fix login bug", "day": "2026-03-04", "estimate_minutes": 90,
		"project_id": f.project, "task_id": f.build}), http.StatusCreated).Body
	b := h.expect(h.do("POST", "/api/v1/me/todos", eve, map[string]any{"title": "Plan sprint", "day": "2026-03-04", "note": "with Max"}), http.StatusCreated).Body
	if a["task_name"] != "Build" || a["project_name"] != "Portal" || a["status"] != "open" {
		t.Fatalf("linked todo: %v", a)
	}
	day := h.expect(h.do("GET", "/api/v1/me/todos", eve, nil), http.StatusOK)
	if day.Body["day"] != "2026-03-04" || day.Body["today"] != "2026-03-04" {
		t.Fatalf("today: %s", day.Raw)
	}
	if got := todoTitles(day, "items"); len(got) != 2 || got[0] != "Fix login bug" || got[1] != "Plan sprint" {
		t.Fatalf("items: %v", got)
	}
	if got := todoTitles(day, "carried_over"); len(got) != 1 || got[0] != "Send report" {
		t.Fatalf("carried: %v", got)
	}
	// Another day shows only its own to-dos.
	if r := h.expect(h.do("GET", "/api/v1/me/todos?day=2026-03-03", eve, nil), http.StatusOK); len(r.Body["carried_over"].([]any)) != 0 || len(r.Body["items"].([]any)) != 1 {
		t.Fatalf("yesterday: %s", r.Raw)
	}

	// Reorder, then move the carried-over to-do to today (goes to the end) and finish it.
	h.expectProblem(h.do("PUT", "/api/v1/me/todos/order", eve, map[string]any{"day": "2026-03-04", "ids": []string{b["id"].(string)}}), http.StatusUnprocessableEntity, "order_mismatch")
	h.expect(h.do("PUT", "/api/v1/me/todos/order", eve, map[string]any{"day": "2026-03-04", "ids": []string{b["id"].(string), a["id"].(string)}}), http.StatusNoContent)
	moved := h.expect(h.do("PUT", "/api/v1/me/todos/"+old["id"].(string), eve, map[string]any{"title": "Send report", "day": "2026-03-04", "due_date": "2026-03-03", "done": true}), http.StatusOK).Body
	if moved["status"] != "done" || moved["done_at"] == nil {
		t.Fatalf("done: %v", moved)
	}
	day = h.expect(h.do("GET", "/api/v1/me/todos", eve, nil), http.StatusOK)
	if got := todoTitles(day, "items"); len(got) != 3 || got[0] != "Plan sprint" || got[1] != "Fix login bug" || got[2] != "Send report" {
		t.Fatalf("order after move: %v", got)
	}
	if len(day.Body["carried_over"].([]any)) != 0 {
		t.Fatalf("carried after move: %s", day.Raw)
	}
	// Reopening clears done.
	if r := h.expect(h.do("PUT", "/api/v1/me/todos/"+old["id"].(string), eve, map[string]any{"title": "Send report", "day": "2026-03-04", "done": false}), http.StatusOK); r.Body["status"] != "open" {
		t.Fatalf("reopen: %s", r.Raw)
	}

	// Logging: an unlinked to-do needs a task; future dates are refused.
	h.expectProblem(h.do("POST", "/api/v1/me/todos/"+b["id"].(string)+"/log", eve, map[string]any{"minutes": 30}), http.StatusUnprocessableEntity, "validation_failed")
	h.expectProblem(h.do("POST", "/api/v1/me/todos/"+a["id"].(string)+"/log", eve, map[string]any{"minutes": 30, "date": "2026-03-05"}), http.StatusUnprocessableEntity, "validation_failed")
	h.expectProblem(h.do("POST", "/api/v1/me/todos/"+b["id"].(string)+"/log", eve, map[string]any{"minutes": 30, "task_id": f.otherTask}), http.StatusUnprocessableEntity, "validation_failed")

	// Eve already has 60 minutes on Build today with a note; logging adds to it.
	week := "/api/v1/me/timesheets/2026-03-02"
	h.expect(h.do("PUT", week, eve, map[string]any{"entries": []any{entry(f.build, "2026-03-04", 60, "standup fixes")}}), http.StatusOK)
	la := h.expect(h.do("POST", "/api/v1/me/todos/"+a["id"].(string)+"/log", eve, map[string]any{"minutes": 90}), http.StatusOK).Body
	if la["logged_minutes"] != 90.0 || len(la["logs"].([]any)) != 1 {
		t.Fatalf("logged: %v", la)
	}
	// Logging the unlinked to-do against Meetings links it.
	lb := h.expect(h.do("POST", "/api/v1/me/todos/"+b["id"].(string)+"/log", eve, map[string]any{"minutes": 30, "task_id": f.meetings, "date": "2026-03-03"}), http.StatusOK).Body
	if lb["task_id"] != f.meetings || lb["project_id"] != f.project {
		t.Fatalf("linked by logging: %v", lb)
	}
	sheet := h.expect(h.do("GET", week, eve, nil), http.StatusOK)
	if sheet.Body["logged_minutes"] != 180.0 {
		t.Fatalf("sheet total: %s", sheet.Raw)
	}
	for _, it := range sheet.Body["entries"].([]any) {
		e := it.(map[string]any)
		switch {
		case e["task_id"] == f.build && e["date"] == "2026-03-04":
			if e["minutes"] != 150.0 || e["note"] != "standup fixes; Fix login bug" || len(e["todo_titles"].([]any)) != 1 {
				t.Fatalf("build entry: %v", e)
			}
		case e["task_id"] == f.meetings && e["date"] == "2026-03-03":
			if e["minutes"] != 30.0 || e["note"] != "Plan sprint" {
				t.Fatalf("meetings entry: %v", e)
			}
		default:
			t.Fatalf("unexpected entry: %v", e)
		}
	}
	// No more than 24 hours in a day.
	h.expectProblem(h.do("POST", "/api/v1/me/todos/"+a["id"].(string)+"/log", eve, map[string]any{"minutes": 1440}), http.StatusUnprocessableEntity, "validation_failed")

	// The manager sees the logged to-do titles through the timesheet, not the to-dos.
	sheetID := sheet.Body["id"].(string)
	maxTok := h.loginAs(slug, "max@example.com")
	viewed := h.expect(h.do("GET", "/api/v1/timesheets/"+sheetID, maxTok, nil), http.StatusOK)
	if len(viewed.Body["entries"].([]any)) != 2 {
		t.Fatalf("manager view: %s", viewed.Raw)
	}

	// A submitted week refuses logging.
	h.expect(h.do("POST", week+"/submit", eve, nil), http.StatusOK)
	h.expectProblem(h.do("POST", "/api/v1/me/todos/"+a["id"].(string)+"/log", eve, map[string]any{"minutes": 10}), http.StatusConflict, "timesheet_submitted")

	// To-dos are private: the manager, HR and a colleague cannot read or change them.
	hana := h.loginAs(slug, "hana@example.com")
	nia := h.loginAs(slug, "nia@example.com")
	for _, tok := range []string{maxTok, hana, nia} {
		h.expectProblem(h.do("PUT", "/api/v1/me/todos/"+a["id"].(string), tok, map[string]any{"title": "Mine", "day": "2026-03-04", "done": false}), http.StatusNotFound, "not_found")
		h.expectProblem(h.do("DELETE", "/api/v1/me/todos/"+a["id"].(string), tok, nil), http.StatusNotFound, "not_found")
		h.expectProblem(h.do("POST", "/api/v1/me/todos/"+a["id"].(string)+"/log", tok, map[string]any{"minutes": 10, "task_id": f.build}), http.StatusNotFound, "not_found")
		h.expectProblem(h.do("PUT", "/api/v1/me/todos/order", tok, map[string]any{"day": "2026-03-04", "ids": []string{a["id"].(string)}}), http.StatusUnprocessableEntity, "order_mismatch")
	}
	if r := h.expect(h.do("GET", "/api/v1/me/todos", nia, nil), http.StatusOK); len(r.Body["items"].([]any)) != 0 || len(r.Body["carried_over"].([]any)) != 0 {
		t.Fatalf("Nia sees Eve's to-dos: %s", r.Raw)
	}

	// Deleting a to-do keeps the logged time.
	h.expect(h.do("DELETE", "/api/v1/me/todos/"+a["id"].(string), eve, nil), http.StatusNoContent)
	if r := h.expect(h.do("GET", week, eve, nil), http.StatusOK); r.Body["logged_minutes"] != 180.0 {
		t.Fatalf("time kept after delete: %s", r.Raw)
	}
	h.expectProblem(h.do("DELETE", "/api/v1/me/todos/"+a["id"].(string), eve, nil), http.StatusNotFound, "not_found")

	// Audit: events are recorded without the to-do's text.
	var n int
	err := h.env.DB.InTx(context.Background(), uuid.MustParse(f.a.tenantID), func(ctx context.Context, tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT count(*) FROM audit_events WHERE action IN ('timesheet.todo_created', 'timesheet.todo_completed',
			'timesheet.todo_reopened', 'timesheet.todo_logged', 'timesheet.todo_deleted', 'timesheet.todos_reordered')`).Scan(&n)
	})
	if err != nil || n < 9 {
		t.Fatalf("audit events: %d (err %v)", n, err)
	}
	err = h.env.DB.InTx(context.Background(), uuid.MustParse(f.a.tenantID), func(ctx context.Context, tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT count(*) FROM audit_events WHERE action LIKE 'timesheet.todo%' AND data::text LIKE '%Fix login bug%'`).Scan(&n)
	})
	if err != nil || n != 0 {
		t.Fatalf("audit leaks to-do titles: %d (err %v)", n, err)
	}
}

func TestTodosCrossTenant(t *testing.T) {
	h := newHarness(t)
	a := h.timesheetFixture("tdxa")
	ist, _ := time.LoadLocation("Asia/Kolkata")
	h.clock.Set(time.Date(2026, 3, 4, 10, 0, 0, 0, ist))
	eveA := h.loginAs(a.a.slug, "eve@example.com")
	todoA := h.expect(h.do("POST", "/api/v1/me/todos", eveA, map[string]any{"title": "Secret plan", "day": "2026-03-04", "project_id": a.project, "task_id": a.build}), http.StatusCreated).Body["id"].(string)
	h.expect(h.do("POST", "/api/v1/me/todos/"+todoA+"/log", eveA, map[string]any{"minutes": 30}), http.StatusOK)

	b := h.timesheetFixture("tdxb")
	eveB := h.loginAs(b.a.slug, "eve@example.com")
	hanaB := h.loginAs(b.a.slug, "hana@example.com")
	for _, tok := range []string{eveB, hanaB} {
		h.expectProblem(h.do("PUT", "/api/v1/me/todos/"+todoA, tok, map[string]any{"title": "Taken", "day": "2026-03-04", "done": true}), http.StatusNotFound, "not_found")
		h.expectProblem(h.do("DELETE", "/api/v1/me/todos/"+todoA, tok, nil), http.StatusNotFound, "not_found")
		h.expectProblem(h.do("POST", "/api/v1/me/todos/"+todoA+"/log", tok, map[string]any{"minutes": 10, "task_id": b.build}), http.StatusNotFound, "not_found")
	}
	// B cannot link its to-dos to A's projects or log to A's tasks.
	h.expectProblem(h.do("POST", "/api/v1/me/todos", eveB, map[string]any{"title": "X", "day": "2026-03-04", "project_id": a.project}), http.StatusUnprocessableEntity, "validation_failed")
	mine := h.expect(h.do("POST", "/api/v1/me/todos", eveB, map[string]any{"title": "Mine", "day": "2026-03-04"}), http.StatusCreated).Body["id"].(string)
	h.expectProblem(h.do("POST", "/api/v1/me/todos/"+mine+"/log", eveB, map[string]any{"minutes": 10, "task_id": a.build}), http.StatusUnprocessableEntity, "validation_failed")
	// The fixture moves the clock, so ask for the day explicitly. B sees only
	// its own to-do, never A's.
	if r := h.expect(h.do("GET", "/api/v1/me/todos?day=2026-03-04", eveB, nil), http.StatusOK); len(r.Body["items"].([]any)) != 1 || r.Body["items"].([]any)[0].(map[string]any)["id"] != mine {
		t.Fatalf("B sees: %s", r.Raw)
	}

	for _, table := range []string{"todos", "todo_time_logs"} {
		var n int
		if err := h.env.DB.Pool.QueryRow(t.Context(), "SELECT count(*) FROM "+table).Scan(&n); err == nil && n > 0 {
			t.Fatalf("app role read %d %s rows without a tenant context", n, table)
		}
		err := h.env.DB.InTx(context.Background(), uuid.MustParse(b.a.tenantID), func(ctx context.Context, tx pgx.Tx) error {
			return tx.QueryRow(ctx, "SELECT count(*) FROM "+table+" WHERE tenant_id = $1", a.a.tenantID).Scan(&n)
		})
		if err != nil || n != 0 {
			t.Fatalf("B's context sees %d of A's %s rows (err %v)", n, table, err)
		}
	}
}
