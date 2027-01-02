package app_test

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

type boardView struct {
	columns map[string]string // name → id
	issues  map[string][]string
	raw     resp
}

// board reads a board as issue titles per column name, in order.
func (h *harness) board(token, project string) boardView {
	h.t.Helper()
	r := h.expect(h.do("GET", "/api/v1/projects/"+project+"/board", token, nil), http.StatusOK)
	v := boardView{columns: map[string]string{}, issues: map[string][]string{}, raw: r}
	names := map[string]string{}
	for _, c := range r.Body["columns"].([]any) {
		m := c.(map[string]any)
		v.columns[m["name"].(string)] = m["id"].(string)
		names[m["id"].(string)] = m["name"].(string)
	}
	for _, i := range r.Body["issues"].([]any) {
		m := i.(map[string]any)
		n := names[m["column_id"].(string)]
		v.issues[n] = append(v.issues[n], m["title"].(string))
	}
	return v
}

func (h *harness) issue(token, project, title string, extra ...any) map[string]any {
	h.t.Helper()
	body := map[string]any{"title": title, "type": "task", "priority": "medium"}
	for i := 0; i+1 < len(extra); i += 2 {
		body[extra[i].(string)] = extra[i+1]
	}
	return h.expect(h.do("POST", "/api/v1/projects/"+project+"/issues", token, body), http.StatusCreated).Body
}

func (h *harness) wantColumn(v boardView, column, want string) {
	h.t.Helper()
	if got := strings.Join(v.issues[column], ","); got != want {
		h.t.Fatalf("%s: got %q, want %q", column, got, want)
	}
}

func TestProjectLeads(t *testing.T) {
	h := newHarness(t)
	f := h.timesheetFixture("pleads")
	slug := f.a.slug
	eve, max := h.loginAs(slug, "eve@example.com"), h.loginAs(slug, "max@example.com")

	// HR's project got its key from its code, and HR is not added to it.
	d := h.expect(h.do("GET", "/api/v1/projects/"+f.project, f.hana, nil), http.StatusOK)
	if d.Body["key"] != "PRT" || d.Body["track_time"] != true || len(d.Body["members"].([]any)) != 1 {
		t.Fatalf("project: %s", d.Raw)
	}

	// Max is a manager: he can create a project and leads it. The key derived
	// from its name must not clash with PRT.
	mine := h.expect(h.do("POST", "/api/v1/projects", max, map[string]any{"name": "Prt", "track_time": false}), http.StatusCreated)
	id := mine.Body["id"].(string)
	lead := mine.Body["members"].([]any)[0].(map[string]any)
	if mine.Body["key"] != "PRT2" || lead["employee_id"] != f.maxID || lead["lead"] != true {
		t.Fatalf("created: %s", mine.Raw)
	}
	h.expectProblem(h.do("POST", "/api/v1/projects", max, map[string]any{"name": "Other", "key": "PRT"}), http.StatusUnprocessableEntity, "validation_failed")
	h.expect(h.do("GET", "/api/v1/clients", max, nil), http.StatusOK)
	h.expectProblem(h.do("POST", "/api/v1/clients", max, map[string]any{"name": "Nope"}), http.StatusForbidden, "forbidden")

	// He manages only projects he leads, and only lists those.
	if l := h.expect(h.do("GET", "/api/v1/projects", max, nil), http.StatusOK); len(l.Body["items"].([]any)) != 1 {
		t.Fatalf("led projects: %s", l.Raw)
	}
	h.expectProblem(h.do("PUT", "/api/v1/projects/"+f.project, max, map[string]any{"name": "Hijack"}), http.StatusNotFound, "not_found")
	h.expectProblem(h.do("PUT", "/api/v1/project-tasks/"+f.build, max, map[string]any{"name": "Hijack", "billable": true}), http.StatusNotFound, "not_found")

	// Eve is on Portal without leading it: she can't manage or create.
	h.expectProblem(h.do("PUT", "/api/v1/projects/"+f.project, eve, map[string]any{"name": "Hijack"}), http.StatusForbidden, "forbidden")
	h.expectProblem(h.do("GET", "/api/v1/projects/"+f.project+"/people?q=a", eve, nil), http.StatusForbidden, "forbidden")
	h.expectProblem(h.do("POST", "/api/v1/projects", eve, map[string]any{"name": "Mine"}), http.StatusForbidden, "forbidden")

	// Max finds and adds Eve, then makes her a lead too.
	found := h.expect(h.do("GET", "/api/v1/projects/"+id+"/people?q=ev", max, nil), http.StatusOK).Body["items"].([]any)
	if len(found) != 1 || found[0].(map[string]any)["employee_id"] != f.eveID {
		t.Fatalf("candidates: %v", found)
	}
	members := "/api/v1/projects/" + id + "/members"
	h.expectProblem(h.do("PUT", members, max, map[string]any{"employee_ids": []string{f.maxID}, "lead_ids": []string{f.eveID}}), http.StatusUnprocessableEntity, "validation_failed")
	h.expect(h.do("PUT", members, max, map[string]any{"employee_ids": []string{f.maxID, f.eveID}, "lead_ids": []string{f.maxID, f.eveID}}), http.StatusOK)
	// Leaving lead_ids out keeps both leads.
	kept := h.expect(h.do("PUT", members, eve, map[string]any{"employee_ids": []string{f.maxID, f.eveID}}), http.StatusOK)
	for _, m := range kept.Body["members"].([]any) {
		if m.(map[string]any)["lead"] != true {
			t.Fatalf("leads lost: %s", kept.Raw)
		}
	}
	// Leading one project lets Eve create others.
	h.expect(h.do("POST", "/api/v1/projects", eve, map[string]any{"name": "Side"}), http.StatusCreated)

	// A project that doesn't track time has a board but is not in timesheets.
	h.expect(h.do("POST", "/api/v1/projects/"+id+"/tasks", max, map[string]any{"name": "Work", "billable": false}), http.StatusCreated)
	timed := func() string {
		return string(h.expect(h.do("GET", "/api/v1/me/projects", max, nil), http.StatusOK).Raw)
	}
	if strings.Contains(timed(), id) {
		t.Fatal("untracked project offered in timesheets")
	}
	upd := h.expect(h.do("PUT", "/api/v1/projects/"+id, max, map[string]any{"name": "Prt", "track_time": true}), http.StatusOK)
	if upd.Body["key"] != "PRT2" || !strings.Contains(timed(), id) {
		t.Fatalf("tracking on: %s", upd.Raw)
	}
}

func TestPlanner(t *testing.T) {
	h := newHarness(t)
	f := h.timesheetFixture("plan")
	slug := f.a.slug
	eve, max, nia := h.loginAs(slug, "eve@example.com"), h.loginAs(slug, "max@example.com"), h.loginAs(slug, "nia@example.com")
	h.expect(h.do("PUT", "/api/v1/projects/"+f.project+"/members", f.hana, map[string]any{"employee_ids": []string{f.eveID, f.maxID}, "lead_ids": []string{f.maxID}}), http.StatusOK)

	// Boards open to members and HR only.
	mine := h.expect(h.do("GET", "/api/v1/planner/projects", eve, nil), http.StatusOK)
	if len(mine.Body["items"].([]any)) != 1 || mine.Body["can_create"] != false {
		t.Fatalf("eve's projects: %s", mine.Raw)
	}
	if all := h.expect(h.do("GET", "/api/v1/planner/projects", f.hana, nil), http.StatusOK); len(all.Body["items"].([]any)) != 2 || all.Body["can_create"] != true {
		t.Fatalf("hr's projects: %s", all.Raw)
	}
	h.expectProblem(h.do("GET", "/api/v1/projects/"+f.project+"/board", nia, nil), http.StatusNotFound, "not_found")
	b := h.board(eve, f.project)
	if len(b.columns) != 4 || b.raw.Body["can_manage"] != false {
		t.Fatalf("board: %s", b.raw.Raw)
	}

	// Create.
	issues := "/api/v1/projects/" + f.project + "/issues"
	h.expectProblem(h.do("POST", issues, eve, map[string]any{"title": "  ", "type": "task", "priority": "low"}), http.StatusUnprocessableEntity, "validation_failed")
	h.expectProblem(h.do("POST", issues, eve, map[string]any{"title": "x", "type": "task", "priority": "low", "assignee_id": f.niaID}), http.StatusUnprocessableEntity, "validation_failed")
	h.expectProblem(h.do("POST", issues, nia, map[string]any{"title": "x", "type": "task", "priority": "low"}), http.StatusNotFound, "not_found")
	a := h.issue(eve, f.project, "A", "type", "bug", "priority", "urgent", "assignee_id", f.eveID, "labels", []string{"Login", " login ", "api"},
		"due_date", "2026-03-10", "estimate_minutes", 90, "description", "Steps **here**")
	if a["key"] != "PRT-1" || a["assignee_name"] == nil || a["reporter_id"] != f.eveID || len(a["labels"].([]any)) != 2 {
		t.Fatalf("issue: %v", a)
	}
	bb := h.issue(max, f.project, "B")
	c := h.issue(f.hana, f.project, "C")
	h.wantColumn(h.board(eve, f.project), "To do", "A,B,C")
	if strings.Contains(string(h.board(eve, f.project).raw.Raw), "Steps") {
		t.Fatal("board includes descriptions")
	}

	// Move within a column and across, many times into the same gap.
	move := func(id, column string, before any) resp {
		body := map[string]any{"column_id": column}
		if before != nil {
			body["before_id"] = before
		}
		return h.do("POST", "/api/v1/issues/"+id+"/move", eve, body)
	}
	todo, done := b.columns["To do"], b.columns["Done"]
	h.expect(move(c["id"].(string), todo, a["id"]), http.StatusOK)
	h.wantColumn(h.board(eve, f.project), "To do", "C,A,B")
	for range 12 { // halving 1024 runs out of room, so this renumbers
		h.expect(move(bb["id"].(string), todo, a["id"]), http.StatusOK)
		h.wantColumn(h.board(eve, f.project), "To do", "C,B,A")
		h.expect(move(c["id"].(string), todo, a["id"]), http.StatusOK)
		h.wantColumn(h.board(eve, f.project), "To do", "B,C,A")
		h.expect(move(c["id"].(string), todo, bb["id"]), http.StatusOK)
	}
	h.expectProblem(move(a["id"].(string), done, bb["id"]), http.StatusUnprocessableEntity, "validation_failed")
	h.expectProblem(move(a["id"].(string), uuid.NewString(), nil), http.StatusUnprocessableEntity, "validation_failed")
	if r := h.expect(move(a["id"].(string), done, nil), http.StatusOK); r.Body["closed_at"] == nil {
		t.Fatalf("not closed: %s", r.Raw)
	}

	// List filters and search.
	count := func(q string) int {
		return len(h.expect(h.do("GET", issues+q, eve, nil), http.StatusOK).Body["items"].([]any))
	}
	for q, want := range map[string]int{"": 3, "?open_only=true": 2, "?q=prt-1": 1, "?q=b": 1, "?type=bug": 1, "?priority=medium": 2,
		"?label=api": 1, "?assignee_id=" + f.eveID: 1, "?column_id=" + todo: 2} {
		if got := count(q); got != want {
			t.Errorf("list %q: %d issues, want %d", q, got, want)
		}
	}
	p1 := h.expect(h.do("GET", issues+"?limit=2", eve, nil), http.StatusOK)
	p2 := h.expect(h.do("GET", issues+"?limit=2&cursor="+p1.Body["next_cursor"].(string), eve, nil), http.StatusOK)
	if len(p2.Body["items"].([]any)) != 1 || p2.Body["next_cursor"] != nil {
		t.Fatalf("page 2: %s", p2.Raw)
	}

	// Update: someone who left the project can stay the assignee.
	h.expect(h.do("PUT", "/api/v1/projects/"+f.project+"/members", f.hana, map[string]any{"employee_ids": []string{f.maxID}}), http.StatusOK)
	h.expectProblem(h.do("GET", "/api/v1/issues/"+a["id"].(string), eve, nil), http.StatusNotFound, "not_found")
	up := h.expect(h.do("PUT", "/api/v1/issues/"+a["id"].(string), max, map[string]any{"title": "A2", "type": "story", "priority": "low", "assignee_id": f.eveID}), http.StatusOK)
	if up.Body["title"] != "A2" || up.Body["due_date"] != nil || len(up.Body["labels"].([]any)) != 0 {
		t.Fatalf("updated: %s", up.Raw)
	}
	h.expectProblem(h.do("PUT", "/api/v1/issues/"+bb["id"].(string), max, map[string]any{"title": "B", "type": "task", "priority": "low", "assignee_id": f.eveID}), http.StatusUnprocessableEntity, "validation_failed")
	h.expect(h.do("PUT", "/api/v1/projects/"+f.project+"/members", f.hana, map[string]any{"employee_ids": []string{f.eveID, f.maxID}}), http.StatusOK)

	// Columns: leads only, and never lose issues.
	cols := "/api/v1/projects/" + f.project + "/columns"
	col := func(name, category string, id ...string) map[string]any {
		m := map[string]any{"name": name, "category": category}
		if len(id) > 0 {
			m["id"] = id[0]
		}
		return m
	}
	set := func(tok string, cs ...map[string]any) resp {
		return h.do("PUT", cols, tok, map[string]any{"columns": cs})
	}
	h.expectProblem(set(eve, col("Open", "todo", todo), col("Done", "done", done)), http.StatusForbidden, "forbidden")
	h.expectProblem(set(max, col("Open", "todo"), col("Done", "done", done)), http.StatusConflict, "column_not_empty")
	h.expectProblem(set(max, col("Open", "todo", todo), col("open", "done", done)), http.StatusUnprocessableEntity, "validation_failed")
	h.expectProblem(set(max, col("Open", "todo", todo), col("Doing", "in_progress")), http.StatusUnprocessableEntity, "validation_failed")
	// Done becomes an open column: A2 reopens. A new done column follows it.
	h.expect(set(max, col("Ready", "todo", todo), col("Check", "in_progress", done), col("Shipped", "done")), http.StatusOK)
	v := h.board(eve, f.project)
	h.wantColumn(v, "Check", "A2")
	if r := h.expect(h.do("GET", "/api/v1/issues/"+a["id"].(string), eve, nil), http.StatusOK); r.Body["closed_at"] != nil {
		t.Fatalf("still closed: %s", r.Raw)
	}

	// Finished issues leave the board after 14 days but stay in the list.
	h.expect(move(bb["id"].(string), v.columns["Shipped"], nil), http.StatusOK)
	h.wantColumn(h.board(eve, f.project), "Shipped", "B")
	h.clock.Set(time.Date(2026, 3, 20, 9, 0, 0, 0, time.UTC))
	eve, max, f.hana = h.loginAs(slug, "eve@example.com"), h.loginAs(slug, "max@example.com"), h.loginAs(slug, "hana@example.com")
	h.wantColumn(h.board(eve, f.project), "Shipped", "")
	if count("") != 3 {
		t.Fatal("finished issue missing from the list")
	}

	// Delete: the creator or a lead. Numbers are not reused.
	h.expectProblem(h.do("DELETE", "/api/v1/issues/"+c["id"].(string), eve, nil), http.StatusForbidden, "forbidden")
	h.expect(h.do("DELETE", "/api/v1/issues/"+c["id"].(string), max, nil), http.StatusNoContent)
	if d := h.issue(eve, f.project, "D"); d["key"] != "PRT-4" {
		t.Fatalf("number reused: %v", d["key"])
	}

	// An archived project's board is read-only.
	h.expect(h.do("DELETE", "/api/v1/projects/"+f.project, max, nil), http.StatusNoContent)
	h.expect(h.do("GET", "/api/v1/projects/"+f.project+"/board", eve, nil), http.StatusOK)
	h.expectProblem(h.do("POST", issues, eve, map[string]any{"title": "late", "type": "task", "priority": "low"}), http.StatusConflict, "project_archived")

	seen := strings.Join(h.auditActions(f.a.tenantID), " ")
	for _, want := range []string{"issue_created", "issue_updated", "issue_moved", "issue_reordered", "issue_deleted", "columns_set"} {
		if !strings.Contains(seen, "planner."+want) {
			t.Errorf("no audit event planner.%s", want)
		}
	}
}

func TestPlannerCrossTenant(t *testing.T) {
	h := newHarness(t)
	a := h.timesheetFixture("plxa")
	eveA := h.loginAs(a.a.slug, "eve@example.com")
	issueA := h.issue(eveA, a.project, "Secret")["id"].(string)
	todoA := h.board(eveA, a.project).columns["To do"]

	b := h.timesheetFixture("plxb")
	eveB := h.loginAs(b.a.slug, "eve@example.com")
	issueB := h.issue(eveB, b.project, "Mine")["id"].(string)
	valid := map[string]any{"title": "Taken", "type": "task", "priority": "low"}
	columns := map[string]any{"columns": []map[string]any{{"name": "X", "category": "todo", "id": todoA}, {"name": "Y", "category": "done"}}}
	for _, tok := range []string{eveB, b.hana} {
		for _, c := range []struct {
			method, path string
			body         any
		}{
			{"GET", "/projects/" + a.project + "/board", nil},
			{"PUT", "/projects/" + a.project + "/columns", columns},
			{"GET", "/projects/" + a.project + "/issues", nil},
			{"POST", "/projects/" + a.project + "/issues", valid},
			{"GET", "/issues/" + issueA, nil},
			{"PUT", "/issues/" + issueA, valid},
			{"POST", "/issues/" + issueA + "/move", map[string]any{"column_id": todoA}},
			{"DELETE", "/issues/" + issueA, nil},
		} {
			h.expectProblem(h.do(c.method, "/api/v1"+c.path, tok, c.body), http.StatusNotFound, "not_found")
		}
	}
	// B's issues can't use A's columns or people.
	h.expectProblem(h.do("POST", "/api/v1/issues/"+issueB+"/move", eveB, map[string]any{"column_id": todoA}), http.StatusUnprocessableEntity, "validation_failed")
	h.expectProblem(h.do("PUT", "/api/v1/projects/"+b.project+"/columns", b.hana, columns), http.StatusUnprocessableEntity, "validation_failed")
	h.expectProblem(h.do("PUT", "/api/v1/issues/"+issueB, eveB, map[string]any{"title": "x", "type": "task", "priority": "low", "assignee_id": a.eveID}), http.StatusUnprocessableEntity, "validation_failed")
	if l := h.expect(h.do("GET", "/api/v1/planner/projects", b.hana, nil), http.StatusOK); strings.Contains(string(l.Raw), a.project) {
		t.Fatal("B sees A's project")
	}
	if p := h.do("GET", "/api/v1/projects/"+a.project+"/people?q=e", b.hana, nil); p.Status == http.StatusOK && strings.Contains(string(p.Raw), a.eveID) {
		t.Fatal("B sees A's people")
	}

	for _, table := range []string{"issues", "issue_columns", "issue_counters"} {
		n := -1
		err := h.env.DB.InTx(context.Background(), uuid.MustParse(b.a.tenantID), func(ctx context.Context, tx pgx.Tx) error {
			return tx.QueryRow(ctx, "SELECT count(*) FROM "+table+" WHERE tenant_id = $1", a.a.tenantID).Scan(&n)
		})
		if err != nil || n != 0 {
			t.Fatalf("%s: B's context read %d of A's rows (%v)", table, n, err)
		}
	}
}
