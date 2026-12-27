package app_test

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// timesheetFixture adds, to the attendance fixture, a client and a project
// with a billable and a non-billable task; Eve is the only member.
type timesheetFixture struct {
	attendanceFixture
	client, project, build, meetings string
	other, otherTask                 string // a project Eve is not on
}

func (h *harness) timesheetFixture(prefix string) timesheetFixture {
	h.t.Helper()
	f := timesheetFixture{attendanceFixture: h.attendanceFixture(prefix)}
	hana := f.hana
	f.client = h.expect(h.do("POST", "/api/v1/clients", hana, map[string]any{"name": "Globex"}), http.StatusCreated).Body["id"].(string)
	p := h.expect(h.do("POST", "/api/v1/projects", hana, map[string]any{"name": "Portal", "code": "PRT", "client_id": f.client,
		"budget_minutes": 6000}), http.StatusCreated)
	f.project = p.Body["id"].(string)
	if p.Body["client_name"] != "Globex" {
		h.t.Fatalf("client name: %s", p.Raw)
	}
	f.build = h.expect(h.do("POST", "/api/v1/projects/"+f.project+"/tasks", hana, map[string]any{"name": "Build", "billable": true}), http.StatusCreated).Body["id"].(string)
	f.meetings = h.expect(h.do("POST", "/api/v1/projects/"+f.project+"/tasks", hana, map[string]any{"name": "Meetings", "billable": false}), http.StatusCreated).Body["id"].(string)
	h.expect(h.do("PUT", "/api/v1/projects/"+f.project+"/members", hana, map[string]any{"employee_ids": []string{f.eveID}}), http.StatusOK)
	f.other = h.expect(h.do("POST", "/api/v1/projects", hana, map[string]any{"name": "Internal"}), http.StatusCreated).Body["id"].(string)
	f.otherTask = h.expect(h.do("POST", "/api/v1/projects/"+f.other+"/tasks", hana, map[string]any{"name": "Admin", "billable": false}), http.StatusCreated).Body["id"].(string)
	return f
}

func entry(task, date string, minutes int, note ...string) map[string]any {
	e := map[string]any{"task_id": task, "date": date, "minutes": minutes}
	if len(note) > 0 {
		e["note"] = note[0]
	}
	return e
}

func dayWarnings(r resp) map[string]string {
	out := map[string]string{}
	for _, it := range r.Body["days"].([]any) {
		d := it.(map[string]any)
		if w, ok := d["warning"].(string); ok {
			out[d["date"].(string)] = w
		}
	}
	return out
}

func TestTimesheets(t *testing.T) {
	h := newHarness(t)
	f := h.timesheetFixture("tsheet")
	slug := f.a.slug
	ist, _ := time.LoadLocation("Asia/Kolkata")

	// Only HR manages projects.
	eve := h.loginAs(slug, "eve@example.com")
	h.expectProblem(h.do("POST", "/api/v1/projects", eve, map[string]any{"name": "Mine"}), http.StatusForbidden, "forbidden")
	h.expectProblem(h.do("GET", "/api/v1/projects", eve, nil), http.StatusForbidden, "forbidden")
	h.expectProblem(h.do("POST", "/api/v1/projects", f.hana, map[string]any{"name": "portal"}), http.StatusConflict, "name_taken")
	detail := h.expect(h.do("GET", "/api/v1/projects/"+f.project, f.hana, nil), http.StatusOK)
	if len(detail.Body["tasks"].([]any)) != 2 || len(detail.Body["members"].([]any)) != 1 {
		t.Fatalf("project detail: %s", detail.Raw)
	}

	// Eve works Monday 2 March (8 hours) and Tuesday morning (4 hours);
	// Wednesday 4 March is Holi.
	h.expect(h.punchAt(slug, "eve@example.com", time.Date(2026, 3, 2, 9, 0, 0, 0, ist), "in", blrLat, blrLng), http.StatusCreated)
	h.expect(h.punchAt(slug, "eve@example.com", time.Date(2026, 3, 2, 17, 0, 0, 0, ist), "out", blrLat, blrLng), http.StatusCreated)
	h.expect(h.punchAt(slug, "eve@example.com", time.Date(2026, 3, 3, 9, 0, 0, 0, ist), "in", blrLat, blrLng), http.StatusCreated)
	h.expect(h.punchAt(slug, "eve@example.com", time.Date(2026, 3, 3, 13, 0, 0, 0, ist), "out", blrLat, blrLng), http.StatusCreated)
	h.runAttendance(f.a.tenantID, time.Date(2026, 3, 6, 0, 0, 0, 0, time.UTC))
	h.clock.Set(time.Date(2026, 3, 6, 10, 0, 0, 0, ist)) // Friday
	eve = h.loginAs(slug, "eve@example.com")
	f.hana = h.loginAs(slug, "hana@example.com") // tokens issued before the jump have expired

	mine := h.expect(h.do("GET", "/api/v1/me/projects", eve, nil), http.StatusOK)
	items := mine.Body["items"].([]any)
	if len(items) != 1 || len(items[0].(map[string]any)["tasks"].([]any)) != 2 {
		t.Fatalf("my projects: %s", mine.Raw)
	}

	week := "/api/v1/me/timesheets/2026-03-02"
	h.expectProblem(h.do("GET", "/api/v1/me/timesheets/2026-03-03", eve, nil), http.StatusUnprocessableEntity, "validation_failed")
	r := h.expect(h.do("GET", week, eve, nil), http.StatusOK)
	if r.Body["status"] != "not_started" || len(r.Body["days"].([]any)) != 7 || r.Body["week_end"] != "2026-03-08" {
		t.Fatalf("empty week: %s", r.Raw)
	}
	h.expectProblem(h.do("POST", week+"/submit", eve, nil), http.StatusUnprocessableEntity, "timesheet_empty")

	// Validation: future days, days outside the week, projects Eve is not on,
	// duplicates and more than 24 hours a day.
	for _, bad := range []map[string]any{
		entry(f.build, "2026-03-07", 60),
		entry(f.build, "2026-03-09", 60),
		entry(f.otherTask, "2026-03-02", 60),
	} {
		r = h.expectProblem(h.do("PUT", week, eve, map[string]any{"entries": []any{bad}}), http.StatusUnprocessableEntity, "validation_failed")
	}
	h.expectProblem(h.do("PUT", week, eve, map[string]any{"entries": []any{entry(f.build, "2026-03-02", 60), entry(f.build, "2026-03-02", 30)}}),
		http.StatusUnprocessableEntity, "validation_failed")
	h.expectProblem(h.do("PUT", week, eve, map[string]any{"entries": []any{entry(f.build, "2026-03-02", 1000), entry(f.meetings, "2026-03-02", 500)}}),
		http.StatusUnprocessableEntity, "validation_failed")

	// A real week: Monday matches attendance, Tuesday logs more than attended,
	// Wednesday is a holiday.
	entries := []any{
		entry(f.build, "2026-03-02", 420, "Login page"),
		entry(f.meetings, "2026-03-02", 60),
		entry(f.build, "2026-03-03", 360),
		entry(f.meetings, "2026-03-04", 60),
	}
	r = h.expect(h.do("PUT", week, eve, map[string]any{"entries": entries}), http.StatusOK)
	if r.Body["status"] != "draft" || r.Body["logged_minutes"] != 900.0 || r.Body["billable_minutes"] != 780.0 || r.Body["warnings"] != 2.0 {
		t.Fatalf("saved week: %s", r.Raw)
	}
	w := dayWarnings(r)
	if w["2026-03-03"] != "more_than_attended" || w["2026-03-04"] != "logged_on_holiday" || len(w) != 2 {
		t.Fatalf("warnings: %v", w)
	}
	sheetID := r.Body["id"].(string)

	// Submitted weeks are locked until withdrawn.
	r = h.expect(h.do("POST", week+"/submit", eve, nil), http.StatusOK)
	firstApproval := r.Body["approval_id"].(string)
	if r.Body["status"] != "submitted" {
		t.Fatalf("submit: %s", r.Raw)
	}
	h.expectProblem(h.do("PUT", week, eve, map[string]any{"entries": entries}), http.StatusConflict, "timesheet_submitted")
	h.expectProblem(h.do("POST", week+"/submit", eve, nil), http.StatusConflict, "timesheet_submitted")

	// Max sees his team's week; Eve is not a manager.
	maxTok := h.loginAs(slug, "max@example.com")
	team := h.expect(h.do("GET", "/api/v1/timesheets?week_start=2026-03-02", maxTok, nil), http.StatusOK)
	rows := team.Body["items"].([]any)
	if len(rows) != 1 || rows[0].(map[string]any)["status"] != "submitted" || rows[0].(map[string]any)["employee_name"] != "Eve Test" {
		t.Fatalf("team week: %s", team.Raw)
	}
	h.expectProblem(h.do("GET", "/api/v1/timesheets?week_start=2026-03-02", eve, nil), http.StatusForbidden, "forbidden")
	h.expect(h.do("GET", "/api/v1/timesheets/"+sheetID, maxTok, nil), http.StatusOK)
	nia := h.loginAs(slug, "nia@example.com")
	h.expectProblem(h.do("GET", "/api/v1/timesheets/"+sheetID, nia, nil), http.StatusNotFound, "not_found")

	// The approver's inbox summarises the week.
	inbox := h.expect(h.do("GET", "/api/v1/inbox", maxTok, nil), http.StatusOK)
	var summary map[string]any
	for _, it := range inbox.Body["items"].([]any) {
		m := it.(map[string]any)
		if m["approval_id"] == firstApproval {
			summary = m["summary"].(map[string]any)
		}
	}
	if summary == nil || summary["logged_minutes"] != "900" || summary["warnings"] != "2" || summary["timesheet_id"] != sheetID {
		t.Fatalf("inbox summary: %s", inbox.Raw)
	}

	// Withdraw, resubmit: a new approval each time.
	r = h.expect(h.do("POST", week+"/withdraw", eve, nil), http.StatusOK)
	if r.Body["status"] != "draft" {
		t.Fatalf("withdraw: %s", r.Raw)
	}
	r = h.expect(h.do("POST", week+"/submit", eve, nil), http.StatusOK)
	second := r.Body["approval_id"].(string)
	if second == firstApproval {
		t.Fatal("resubmission reused the old approval")
	}

	// Max rejects with a reason; Eve fixes Tuesday and resubmits; Max approves.
	h.expect(h.do("POST", "/api/v1/approval-tasks/"+h.taskFor(maxTok, second)+"/reject", maxTok, map[string]any{"comment": "Tuesday looks high"}), http.StatusOK)
	r = h.expect(h.do("GET", week, eve, nil), http.StatusOK)
	if r.Body["status"] != "rejected" || r.Body["decision_note"] != "Tuesday looks high" {
		t.Fatalf("rejected: %s", r.Raw)
	}
	entries[2] = entry(f.build, "2026-03-03", 240)
	r = h.expect(h.do("PUT", week, eve, map[string]any{"entries": entries}), http.StatusOK)
	if r.Body["warnings"] != 1.0 || r.Body["status"] != "draft" {
		t.Fatalf("fixed week: %s", r.Raw)
	}
	third := h.expect(h.do("POST", week+"/submit", eve, nil), http.StatusOK).Body["approval_id"].(string)
	h.expect(h.do("POST", "/api/v1/approval-tasks/"+h.taskFor(maxTok, third)+"/approve", maxTok, nil), http.StatusOK)
	r = h.expect(h.do("GET", week, eve, nil), http.StatusOK)
	if r.Body["status"] != "approved" {
		t.Fatalf("approved: %s", r.Raw)
	}
	h.expectProblem(h.do("PUT", week, eve, map[string]any{"entries": entries}), http.StatusConflict, "timesheet_approved")
	h.expectProblem(h.do("POST", week+"/withdraw", eve, nil), http.StatusConflict, "timesheet_not_submitted")

	list := h.expect(h.do("GET", "/api/v1/me/timesheets", eve, nil), http.StatusOK)
	if its := list.Body["items"].([]any); len(its) != 1 || its[0].(map[string]any)["status"] != "approved" || its[0].(map[string]any)["logged_minutes"] != 780.0 {
		t.Fatalf("my timesheets: %s", list.Raw)
	}

	// Archiving a task or removing Eve from the project keeps logged time.
	h.expect(h.do("DELETE", "/api/v1/project-tasks/"+f.meetings, f.hana, nil), http.StatusNoContent)
	h.expect(h.do("PUT", "/api/v1/projects/"+f.project+"/members", f.hana, map[string]any{"employee_ids": []string{}}), http.StatusOK)
	r = h.expect(h.do("GET", week, eve, nil), http.StatusOK)
	if len(r.Body["entries"].([]any)) != 4 {
		t.Fatalf("entries after archive: %s", r.Raw)
	}
	if n := len(h.expect(h.do("GET", "/api/v1/me/projects", eve, nil), http.StatusOK).Body["items"].([]any)); n != 0 {
		t.Fatalf("Eve still has %d projects", n)
	}

	// Reports count approved time only.
	util := h.expect(h.do("GET", "/api/v1/reports/timesheet-utilisation?from=2026-03-01&to=2026-03-31", f.hana, nil), http.StatusOK)
	var eveRow map[string]any
	for _, it := range util.Body["items"].([]any) {
		if m := it.(map[string]any); m["employee_id"] == f.eveID {
			eveRow = m
		}
	}
	if eveRow == nil || eveRow["logged_minutes"] != 780.0 || eveRow["billable_minutes"] != 660.0 || eveRow["non_billable_minutes"] != 120.0 ||
		eveRow["attended_minutes"] != 720.0 || eveRow["utilisation_percent"] != 84.0 {
		t.Fatalf("utilisation: %s", util.Raw)
	}
	csv := h.do("GET", "/api/v1/reports/timesheet-utilisation?from=2026-03-01&to=2026-03-31&format=csv", f.hana, nil)
	if csv.Status != http.StatusOK || len(csv.Raw) == 0 {
		t.Fatalf("utilisation csv: %d", csv.Status)
	}
	hours := h.expect(h.do("GET", "/api/v1/reports/project-hours?from=2026-03-01&to=2026-03-31", f.hana, nil), http.StatusOK)
	var portal map[string]any
	for _, it := range hours.Body["items"].([]any) {
		if m := it.(map[string]any); m["project_id"] == f.project {
			portal = m
		}
	}
	if portal == nil || portal["logged_minutes"] != 780.0 || portal["total_logged_minutes"] != 780.0 || portal["budget_used_percent"] != 13.0 ||
		portal["client_name"] != "Globex" {
		t.Fatalf("project hours: %s", hours.Raw)
	}
	h.expectProblem(h.do("GET", "/api/v1/reports/project-hours?from=2026-03-01&to=2026-03-31", maxTok, nil), http.StatusForbidden, "forbidden")

	got := h.auditActions(f.a.tenantID)
	for _, want := range []string{"timesheet.project_created", "timesheet.task_created", "timesheet.project_members_set", "timesheet.saved",
		"timesheet.submitted", "timesheet.withdrawn", "timesheet.rejected", "timesheet.approved"} {
		if !contains(got, want) {
			t.Errorf("missing audit %s", want)
		}
	}
}

func TestTimesheetsCrossTenant(t *testing.T) {
	h := newHarness(t)
	a := h.timesheetFixture("tsxa")
	ist, _ := time.LoadLocation("Asia/Kolkata")
	h.clock.Set(time.Date(2026, 3, 6, 10, 0, 0, 0, ist))
	eveA := h.loginAs(a.a.slug, "eve@example.com")
	a.hana = h.loginAs(a.a.slug, "hana@example.com")
	sheet := h.expect(h.do("PUT", "/api/v1/me/timesheets/2026-03-02", eveA, map[string]any{"entries": []any{entry(a.build, "2026-03-02", 120)}}), http.StatusOK)
	sheetA := sheet.Body["id"].(string)

	b := h.approvalFixture("tsxb")
	bProject := h.expect(h.do("POST", "/api/v1/projects", b.hana, map[string]any{"name": "Portal"}), http.StatusCreated).Body["id"].(string)
	bTask := h.expect(h.do("POST", "/api/v1/projects/"+bProject+"/tasks", b.hana, map[string]any{"name": "Build", "billable": true}), http.StatusCreated).Body["id"].(string)

	// B's HR cannot see or change A's clients, projects or tasks.
	h.expectProblem(h.do("GET", "/api/v1/projects/"+a.project, b.hana, nil), http.StatusNotFound, "not_found")
	h.expectProblem(h.do("PUT", "/api/v1/projects/"+a.project, b.hana, map[string]any{"name": "Taken"}), http.StatusNotFound, "not_found")
	h.expectProblem(h.do("DELETE", "/api/v1/projects/"+a.project, b.hana, nil), http.StatusNotFound, "not_found")
	h.expectProblem(h.do("PUT", "/api/v1/projects/"+a.project+"/members", b.hana, map[string]any{"employee_ids": []string{b.eveID}}), http.StatusNotFound, "not_found")
	h.expectProblem(h.do("POST", "/api/v1/projects/"+a.project+"/tasks", b.hana, map[string]any{"name": "X", "billable": true}), http.StatusNotFound, "not_found")
	h.expectProblem(h.do("PUT", "/api/v1/project-tasks/"+a.build, b.hana, map[string]any{"name": "X", "billable": false}), http.StatusNotFound, "not_found")
	h.expectProblem(h.do("DELETE", "/api/v1/project-tasks/"+a.build, b.hana, nil), http.StatusNotFound, "not_found")
	h.expectProblem(h.do("PUT", "/api/v1/clients/"+a.client, b.hana, map[string]any{"name": "X"}), http.StatusNotFound, "not_found")
	h.expectProblem(h.do("DELETE", "/api/v1/clients/"+a.client, b.hana, nil), http.StatusNotFound, "not_found")
	// A's client and A's employees cannot be attached to B's project.
	h.expectProblem(h.do("PUT", "/api/v1/projects/"+bProject, b.hana, map[string]any{"name": "Portal", "client_id": a.client}), http.StatusUnprocessableEntity, "validation_failed")
	h.expectProblem(h.do("PUT", "/api/v1/projects/"+bProject+"/members", b.hana, map[string]any{"employee_ids": []string{a.eveID}}), http.StatusUnprocessableEntity, "validation_failed")
	for _, path := range []string{"/api/v1/projects", "/api/v1/clients"} {
		for _, it := range h.expect(h.do("GET", path+"?include_archived=true", b.hana, nil), http.StatusOK).Body["items"].([]any) {
			if id := it.(map[string]any)["id"]; id == a.project || id == a.client || id == a.other {
				t.Fatalf("B lists A's %s", path)
			}
		}
	}

	// B's people cannot read A's timesheet or log time on A's tasks.
	h.expectProblem(h.do("GET", "/api/v1/timesheets/"+sheetA, b.hana, nil), http.StatusNotFound, "not_found")
	h.expect(h.do("PUT", "/api/v1/projects/"+bProject+"/members", b.hana, map[string]any{"employee_ids": []string{b.eveID}}), http.StatusOK)
	h.expectProblem(h.do("PUT", "/api/v1/me/timesheets/2026-03-02", b.eve, map[string]any{"entries": []any{entry(a.build, "2026-03-02", 60)}}),
		http.StatusUnprocessableEntity, "validation_failed")
	h.expect(h.do("PUT", "/api/v1/me/timesheets/2026-03-02", b.eve, map[string]any{"entries": []any{entry(bTask, "2026-03-02", 60)}}), http.StatusOK)

	// Team lists and reports stay within each organisation.
	for _, it := range h.expect(h.do("GET", "/api/v1/timesheets?week_start=2026-03-02", b.hana, nil), http.StatusOK).Body["items"].([]any) {
		if it.(map[string]any)["employee_id"] == a.eveID {
			t.Fatal("B's team list shows A's employee")
		}
	}
	for _, it := range h.expect(h.do("GET", "/api/v1/reports/project-hours?from=2026-03-01&to=2026-03-31", b.hana, nil), http.StatusOK).Body["items"].([]any) {
		if it.(map[string]any)["project_id"] == a.project {
			t.Fatal("B's project report shows A's project")
		}
	}
	for _, it := range h.expect(h.do("GET", "/api/v1/timesheets?week_start=2026-03-02", a.hana, nil), http.StatusOK).Body["items"].([]any) {
		if it.(map[string]any)["employee_id"] == b.eveID {
			t.Fatal("A's team list shows B's employee")
		}
	}

	// Row-level security: without a tenant context the app role sees nothing,
	// and inside B's context none of A's rows.
	for _, table := range []string{"clients", "projects", "project_tasks", "project_members", "timesheets", "timesheet_entries", "timesheet_submissions"} {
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
