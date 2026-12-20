package app_test

import (
	"context"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// approvalFixture is a tenant with Eve reporting to Max, plus HR admin Hana.
type approvalFixture struct {
	a                  account
	admin              string
	eve, max, hana     string // tokens
	eveID, maxID, hrID string // employee ids
	org                orgFixture
}

func (h *harness) approvalFixture(prefix string) approvalFixture {
	a := h.register(prefix)
	admin, _ := h.login(a)
	f := h.setupOrg(admin)
	mx := h.createEmployee(admin, f, "M1", "Max", "")
	ev := h.createEmployee(admin, f, "E1", "Eve", mx["id"].(string))
	hr := h.createEmployee(admin, f, "H1", "Hana", "")
	h.giveLogin(admin, mx["id"].(string))
	h.giveLogin(admin, ev["id"].(string))
	h.giveLogin(admin, hr["id"].(string), "employee", "hr_admin")
	return approvalFixture{a: a, admin: admin,
		eve: h.loginAs(a.slug, "eve@example.com"), max: h.loginAs(a.slug, "max@example.com"), hana: h.loginAs(a.slug, "hana@example.com"),
		eveID: ev["id"].(string), maxID: mx["id"].(string), hrID: hr["id"].(string), org: f}
}

func (h *harness) notificationKinds(token string) []string {
	h.t.Helper()
	r := h.expect(h.do("GET", "/api/v1/notifications", token, nil), http.StatusOK)
	var out []string
	for _, it := range r.Body["items"].([]any) {
		out = append(out, it.(map[string]any)["kind"].(string))
	}
	return out
}

func (h *harness) emailJobs(tenantID string) int {
	h.t.Helper()
	var n int
	if err := h.env.DB.Pool.QueryRow(context.Background(),
		`SELECT count(*) FROM river_job WHERE kind = 'notify.send_email' AND args->>'tenant_id' = $1`, tenantID).Scan(&n); err != nil {
		h.t.Fatal(err)
	}
	return n
}

func TestTwoStepWorkflowWithNotifications(t *testing.T) {
	h := newHarness(t)
	f := h.approvalFixture("wf2")

	// Only HR and tenant admins see and edit workflows.
	h.expect(h.do("GET", "/api/v1/workflow-definitions", f.eve, nil), http.StatusForbidden)
	defs := h.expect(h.do("GET", "/api/v1/workflow-definitions", f.hana, nil), http.StatusOK)
	first := defs.Body["items"].([]any)[0].(map[string]any)
	if first["request_type"] != "profile_change" || first["customised"] != false {
		t.Fatalf("defaults: %s", defs.Raw)
	}
	h.expect(h.do("PUT", "/api/v1/workflow-definitions/profile_change", f.eve, map[string]any{"name": "x", "steps": []any{map[string]any{"resolver": "direct_manager"}}}), http.StatusForbidden)
	h.expect(h.do("PUT", "/api/v1/workflow-definitions/nope", f.hana, map[string]any{"name": "x", "steps": []any{map[string]any{"resolver": "direct_manager"}}}), http.StatusNotFound)
	set := h.expect(h.do("PUT", "/api/v1/workflow-definitions/profile_change", f.hana, map[string]any{
		"name": "Manager then HR", "escalate_after_hours": 24,
		"steps": []any{map[string]any{"resolver": "direct_manager"}, map[string]any{"resolver": "role", "role": "hr_admin"}},
	}), http.StatusOK)
	if set.Body["customised"] != true || len(set.Body["steps"].([]any)) != 2 {
		t.Fatalf("set: %s", set.Raw)
	}

	// Step 1: the manager.
	req := h.expect(h.do("POST", "/api/v1/me/profile-change-requests", f.eve, map[string]any{"kind": "legal_name", "legal_name": "Eve Q. Test"}), http.StatusCreated)
	approval := req.Body["approval_id"].(string)
	if n := len(h.expect(h.do("GET", "/api/v1/inbox", f.hana, nil), http.StatusOK).Body["items"].([]any)); n != 0 {
		t.Fatalf("HR sees step 2 early: %d", n)
	}
	if !slices.Contains(h.notificationKinds(f.max), "approval.task_assigned") {
		t.Fatal("manager not notified")
	}
	inbox := h.expect(h.do("GET", "/api/v1/inbox", f.max, nil), http.StatusOK)
	it := inbox.Body["items"].([]any)[0].(map[string]any)
	if it["employee_name"] != "Eve Test" || it["step"].(float64) != 1 || it["total_steps"].(float64) != 2 || it["due_at"] == nil {
		t.Fatalf("inbox: %s", inbox.Raw)
	}
	h.expect(h.do("POST", "/api/v1/approval-tasks/"+it["id"].(string)+"/approve", f.max, nil), http.StatusOK)

	// Still pending; step 2 is HR's.
	me := h.expect(h.do("GET", "/api/v1/me", f.eve, nil), http.StatusOK)
	if me.Body["employee"].(map[string]any)["first_name"] != "Eve" {
		t.Fatal("applied before final step")
	}
	view := h.expect(h.do("GET", "/api/v1/approvals/"+approval, f.eve, nil), http.StatusOK)
	if view.Body["status"] != "pending" || view.Body["current_step"].(float64) != 2 {
		t.Fatalf("after step 1: %s", view.Raw)
	}
	task := h.taskFor(f.hana, approval)
	h.expect(h.do("POST", "/api/v1/approval-tasks/"+task+"/approve", f.hana, map[string]any{"note": "verified"}), http.StatusOK)

	view = h.expect(h.do("GET", "/api/v1/approvals/"+approval, f.eve, nil), http.StatusOK)
	if view.Body["status"] != "approved" || len(view.Body["tasks"].([]any)) != 2 {
		t.Fatalf("final: %s", view.Raw)
	}
	mine := h.expect(h.do("GET", "/api/v1/me/profile-change-requests", f.eve, nil), http.StatusOK)
	if mine.Body["items"].([]any)[0].(map[string]any)["status"] != "approved" {
		t.Fatalf("request: %s", mine.Raw)
	}
	if !slices.Contains(h.notificationKinds(f.eve), "approval.approved") {
		t.Fatal("requester not told")
	}
	// Outsiders to the approval cannot see it.
	h.expect(h.do("GET", "/api/v1/approvals/"+approval, h.loginAsNew(f, "O1", "Oli"), nil), http.StatusNotFound)

	// Email jobs were queued for each notification (email defaults on).
	if n := h.emailJobs(f.a.tenantID); n != 3 { // Max, then Hana, then Eve
		t.Fatalf("email jobs: %d", n)
	}
	// Turning email off stops new email jobs but keeps in-app notifications.
	prefs := h.expect(h.do("PUT", "/api/v1/me/notification-preferences", f.max, map[string]any{"items": []any{map[string]any{"kind": "approval.task_assigned", "email": false}}}), http.StatusOK)
	if prefs.Body["items"].([]any)[0].(map[string]any)["email"] != false {
		t.Fatalf("prefs: %s", prefs.Raw)
	}
	h.expect(h.do("PUT", "/api/v1/me/notification-preferences", f.max, map[string]any{"items": []any{map[string]any{"kind": "bogus", "email": false}}}), http.StatusUnprocessableEntity)
	before := h.emailJobs(f.a.tenantID)
	h.expect(h.do("POST", "/api/v1/me/profile-change-requests", f.eve, map[string]any{"kind": "legal_name", "legal_name": "Eve Again"}), http.StatusCreated)
	if after := h.emailJobs(f.a.tenantID); after != before {
		t.Fatalf("email sent despite preference: %d -> %d", before, after)
	}

	// Read state.
	list := h.expect(h.do("GET", "/api/v1/notifications?limit=1", f.max, nil), http.StatusOK)
	if list.Body["unread_count"].(float64) != 2 || list.Body["next_cursor"] == nil {
		t.Fatalf("notifications: %s", list.Raw)
	}
	nid := list.Body["items"].([]any)[0].(map[string]any)["id"].(string)
	h.expect(h.do("POST", "/api/v1/notifications/"+nid+"/read", f.eve, nil), http.StatusNotFound)
	h.expect(h.do("POST", "/api/v1/notifications/"+nid+"/read", f.max, nil), http.StatusNoContent)
	h.expect(h.do("POST", "/api/v1/notifications/read-all", f.max, nil), http.StatusNoContent)
	if n := h.expect(h.do("GET", "/api/v1/notifications?unread_only=true", f.max, nil), http.StatusOK).Body["unread_count"].(float64); n != 0 {
		t.Fatalf("unread after read-all: %v", n)
	}

	acts := h.auditActions(f.a.tenantID)
	for _, want := range []string{"workflow.definition_set", "approval.started", "approval.task_approved", "approval.approved", "profile_change.approved"} {
		if !slices.Contains(acts, want) {
			t.Errorf("missing audit %s", want)
		}
	}
}

// loginAsNew adds an unrelated employee with a login and returns their token.
func (h *harness) loginAsNew(f approvalFixture, code, first string) string {
	h.t.Helper()
	e := h.createEmployee(f.admin, f.org, code, first, "")
	h.giveLogin(f.admin, e["id"].(string))
	return h.loginAs(f.a.slug, strings.ToLower(first)+"@example.com")
}

func TestRejectDelegateCancelAndEscalate(t *testing.T) {
	h := newHarness(t)
	f := h.approvalFixture("wfr")
	h.expect(h.do("PUT", "/api/v1/workflow-definitions/profile_change", f.hana, map[string]any{
		"name": "Manager", "escalate_after_hours": 48, "steps": []any{map[string]any{"resolver": "direct_manager"}},
	}), http.StatusOK)

	// Reject needs a reason, and the requester learns it.
	r1 := h.expect(h.do("POST", "/api/v1/me/profile-change-requests", f.eve, map[string]any{"kind": "legal_name", "legal_name": "R1"}), http.StatusCreated)
	t1 := h.taskFor(f.max, r1.Body["approval_id"].(string))
	h.expect(h.do("POST", "/api/v1/approval-tasks/"+t1+"/reject", f.max, map[string]any{"comment": ""}), http.StatusUnprocessableEntity)
	h.expect(h.do("POST", "/api/v1/approval-tasks/"+t1+"/reject", f.max, map[string]any{"comment": "Spelling"}), http.StatusOK)
	mine := h.expect(h.do("GET", "/api/v1/me/profile-change-requests", f.eve, nil), http.StatusOK)
	got := mine.Body["items"].([]any)[0].(map[string]any)
	if got["status"] != "rejected" || got["decision_note"] != "Spelling" {
		t.Fatalf("rejected: %s", mine.Raw)
	}

	// Delegate to HR; the requester can't be the delegate.
	r2 := h.expect(h.do("POST", "/api/v1/me/profile-change-requests", f.eve, map[string]any{"kind": "legal_name", "legal_name": "R2"}), http.StatusCreated)
	t2 := h.taskFor(f.max, r2.Body["approval_id"].(string))
	h.expect(h.do("POST", "/api/v1/approval-tasks/"+t2+"/delegate", f.max, map[string]any{"employee_id": f.eveID}), http.StatusUnprocessableEntity)
	h.expect(h.do("POST", "/api/v1/approval-tasks/"+t2+"/delegate", f.max, map[string]any{"employee_id": f.hrID}), http.StatusOK)
	h.expect(h.do("POST", "/api/v1/approval-tasks/"+t2+"/approve", f.max, nil), http.StatusConflict)
	t2b := h.taskFor(f.hana, r2.Body["approval_id"].(string))
	if !slices.Contains(h.notificationKinds(f.hana), "approval.delegated") {
		t.Fatal("delegate not notified")
	}
	h.expect(h.do("POST", "/api/v1/approval-tasks/"+t2b+"/approve", f.hana, nil), http.StatusOK)

	// Cancelling closes the manager's task.
	r3 := h.expect(h.do("POST", "/api/v1/me/profile-change-requests", f.eve, map[string]any{"kind": "legal_name", "legal_name": "R3"}), http.StatusCreated)
	t3 := h.taskFor(f.max, r3.Body["approval_id"].(string))
	h.expect(h.do("POST", "/api/v1/me/profile-change-requests/"+r3.Body["id"].(string)+"/cancel", f.eve, nil), http.StatusOK)
	h.expect(h.do("POST", "/api/v1/approval-tasks/"+t3+"/approve", f.max, nil), http.StatusConflict)
	if v := h.expect(h.do("GET", "/api/v1/approvals/"+r3.Body["approval_id"].(string), f.eve, nil), http.StatusOK); v.Body["status"] != "cancelled" {
		t.Fatalf("cancelled: %s", v.Raw)
	}

	// Escalation: Max sits on a request; after 48h it goes to HR (Max has no manager).
	r4 := h.expect(h.do("POST", "/api/v1/me/profile-change-requests", f.eve, map[string]any{"kind": "legal_name", "legal_name": "R4"}), http.StatusCreated)
	escalate := func() int {
		var n int
		err := h.env.DB.InTx(context.Background(), uuid.MustParse(f.a.tenantID), func(ctx context.Context, tx pgx.Tx) error {
			var err error
			n, err = h.svcs.Workflow.Escalate(ctx, tx)
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
		return n
	}
	h.clock.Advance(47 * time.Hour)
	if n := escalate(); n != 0 {
		t.Fatalf("escalated early: %d", n)
	}
	h.clock.Advance(2 * time.Hour)
	if n := escalate(); n != 1 {
		t.Fatalf("escalated %d", n)
	}
	f.hana = h.loginAs(f.a.slug, "hana@example.com") // access tokens expired while time moved on
	t4 := h.taskFor(f.hana, r4.Body["approval_id"].(string))
	if !slices.Contains(h.notificationKinds(f.hana), "approval.escalated") {
		t.Fatal("escalation not notified")
	}
	h.expect(h.do("POST", "/api/v1/approval-tasks/"+t4+"/approve", f.hana, nil), http.StatusOK)

	acts := h.auditActions(f.a.tenantID)
	for _, want := range []string{"approval.task_rejected", "approval.rejected", "approval.delegated", "approval.cancelled", "approval.escalated"} {
		if !slices.Contains(acts, want) {
			t.Errorf("missing audit %s", want)
		}
	}
}

func TestWorkflowCrossTenant(t *testing.T) {
	h := newHarness(t)
	fa := h.approvalFixture("wfxa")
	fb := h.approvalFixture("wfxb")
	h.expect(h.do("PUT", "/api/v1/workflow-definitions/profile_change", fa.hana, map[string]any{
		"name": "A flow", "escalate_after_hours": 1, "steps": []any{map[string]any{"resolver": "direct_manager"}},
	}), http.StatusOK)
	req := h.expect(h.do("POST", "/api/v1/me/profile-change-requests", fa.eve, map[string]any{"kind": "legal_name", "legal_name": "A"}), http.StatusCreated)
	approval := req.Body["approval_id"].(string)
	task := h.taskFor(fa.max, approval)
	notes := h.expect(h.do("GET", "/api/v1/notifications", fa.max, nil), http.StatusOK)
	nid := notes.Body["items"].([]any)[0].(map[string]any)["id"].(string)

	// Tenant B's HR admin and tenant admin see nothing of tenant A.
	for _, tok := range []string{fb.hana, fb.admin} {
		h.expect(h.do("GET", "/api/v1/approvals/"+approval, tok, nil), http.StatusNotFound)
		h.expect(h.do("POST", "/api/v1/approval-tasks/"+task+"/approve", tok, nil), http.StatusNotFound)
		h.expect(h.do("POST", "/api/v1/approval-tasks/"+task+"/reject", tok, map[string]any{"comment": "x"}), http.StatusNotFound)
		h.expect(h.do("POST", "/api/v1/approval-tasks/"+task+"/delegate", tok, map[string]any{"employee_id": fb.hrID}), http.StatusNotFound)
		h.expect(h.do("POST", "/api/v1/notifications/"+nid+"/read", tok, nil), http.StatusNotFound)
		if n := len(h.expect(h.do("GET", "/api/v1/inbox", tok, nil), http.StatusOK).Body["items"].([]any)); n != 0 {
			t.Fatalf("tenant B inbox has %d", n)
		}
	}
	defs := h.expect(h.do("GET", "/api/v1/workflow-definitions", fb.hana, nil), http.StatusOK)
	if defs.Body["items"].([]any)[0].(map[string]any)["customised"] != false {
		t.Fatalf("tenant B sees tenant A's workflow: %s", defs.Raw)
	}
	// Tenant A's manager cannot delegate to tenant B's employee.
	h.expect(h.do("POST", "/api/v1/approval-tasks/"+task+"/delegate", fa.max, map[string]any{"employee_id": fb.hrID}), http.StatusNotFound)

	// Escalation in tenant B touches nothing of tenant A.
	h.clock.Advance(2 * time.Hour)
	err := h.env.DB.InTx(context.Background(), uuid.MustParse(fb.a.tenantID), func(ctx context.Context, tx pgx.Tx) error {
		n, err := h.svcs.Workflow.Escalate(ctx, tx)
		if n != 0 {
			t.Errorf("tenant B escalated %d of tenant A's tasks", n)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	// Tenant A's task is intact and still decidable by its owner.
	fa.max = h.loginAs(fa.a.slug, "max@example.com")
	h.expect(h.do("POST", "/api/v1/approval-tasks/"+task+"/approve", fa.max, nil), http.StatusOK)

	// Direct SQL in tenant B's context cannot see tenant A's rows.
	err = h.env.DB.InTx(context.Background(), uuid.MustParse(fb.a.tenantID), func(ctx context.Context, tx pgx.Tx) error {
		for _, table := range []string{"approval_instances", "approval_tasks", "notifications", "workflow_definitions", "workflow_steps"} {
			var n int
			if err := tx.QueryRow(ctx, `SELECT count(*) FROM `+table+` WHERE tenant_id = $1`, fa.a.tenantID).Scan(&n); err != nil {
				return err
			}
			if n != 0 {
				t.Errorf("%s: tenant B sees %d of tenant A's rows", table, n)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	err = h.env.DB.InTx(context.Background(), uuid.MustParse(fb.a.tenantID), func(ctx context.Context, tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `INSERT INTO notifications (id, tenant_id, user_id, kind, data, created_at) VALUES ($1, $2, $3, 'x', '{}', now())`,
			uuid.New(), fa.a.tenantID, uuid.New())
		return err
	})
	if err == nil {
		t.Error("tenant B inserted a notification into tenant A")
	}
}
