package app_test

import (
	"context"
	"encoding/csv"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/SherClockHolmes/webpush-go"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/rivertype"

	"github.com/sourcei/ringi/backend/internal/app"
	"github.com/sourcei/ringi/backend/internal/notify"
	"github.com/sourcei/ringi/backend/internal/platform/clock"
	"github.com/sourcei/ringi/backend/internal/platform/db"
)

type fakePush struct {
	mu   sync.Mutex
	sent map[string][]string // endpoint -> payloads
	gone map[string]bool
}

func (f *fakePush) Send(_ context.Context, sub notify.Subscription, payload []byte) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.gone[sub.Endpoint] {
		return notify.ErrSubscriptionGone
	}
	f.sent[sub.Endpoint] = append(f.sent[sub.Endpoint], string(payload))
	return nil
}

var bankChange = map[string]any{"kind": "bank_account", "bank_account": map[string]any{"account_holder_name": "Eve Test", "bank_name": "Emirates NBD",
	"account_number": "1234567890123", "routing_type": "iban", "routing_code": "AE070331234567890123456"}}

func pushHarness(t *testing.T) *harness {
	t.Helper()
	priv, pub, err := webpush.GenerateVAPIDKeys()
	if err != nil {
		t.Fatal(err)
	}
	return newHarnessWith(t, func(d *app.Deps) {
		d.Config.Push.PublicKey, d.Config.Push.PrivateKey, d.Config.Push.Subject = pub, priv, "mailto:ops@example.com"
	})
}

func (h *harness) pushJobs(tenantID string) []int64 {
	h.t.Helper()
	rows, err := h.env.DB.Pool.Query(context.Background(),
		`SELECT id FROM river_job WHERE kind = 'notify.send_push' AND args->>'tenant_id' = $1 ORDER BY id`, tenantID)
	if err != nil {
		h.t.Fatal(err)
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	if err != nil {
		h.t.Fatal(err)
	}
	return ids
}

func (h *harness) runPushJobs(tenantID string, w *notify.PushWorker) {
	h.t.Helper()
	rows, err := h.env.DB.Pool.Query(context.Background(),
		`SELECT args->>'notification_id' FROM river_job WHERE kind = 'notify.send_push' AND args->>'tenant_id' = $1 ORDER BY id`, tenantID)
	if err != nil {
		h.t.Fatal(err)
	}
	nids, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		h.t.Fatal(err)
	}
	tid := uuid.MustParse(tenantID)
	ctx := db.WithTenantID(context.Background(), tid)
	for _, n := range nids {
		job := &river.Job[notify.SendPushArgs]{JobRow: &rivertype.JobRow{}, Args: notify.SendPushArgs{NotificationID: uuid.MustParse(n)}}
		job.Args.TenantID = tid
		if err := w.Work(ctx, job); err != nil {
			h.t.Fatal(err)
		}
	}
}

func TestPushNotifications(t *testing.T) {
	h := pushHarness(t)
	f := h.approvalFixture("push")

	cfg := h.expect(h.do("GET", "/api/v1/push/config", f.eve, nil), http.StatusOK)
	if cfg.Body["enabled"] != true || cfg.Body["public_key"] == "" {
		t.Fatalf("config: %s", cfg.Raw)
	}
	sub := func(tok, endpoint string) resp {
		return h.do("POST", "/api/v1/me/push-subscriptions", tok, map[string]any{"endpoint": endpoint,
			"keys": map[string]any{"p256dh": "BNcRdreALRFXTkOOUHK1EtK2wtaz5Ry4YfYCA_0QTpQtUbVlUls0VJXg7A8u-Ts1XbjhazAkj7I99e8QcYP7DkM", "auth": "tBHItJI5svbpez7KI4CCXg"}})
	}
	h.expectProblem(sub(f.max, "http://push.example.com/insecure"), http.StatusUnprocessableEntity, "validation_failed")
	h.expect(sub(f.max, "https://push.example.com/max-laptop"), http.StatusNoContent)
	h.expect(sub(f.max, "https://push.example.com/max-phone"), http.StatusNoContent)
	h.expect(sub(f.max, "https://push.example.com/max-phone"), http.StatusNoContent) // re-registering is fine

	// Max turns push off for delegations only.
	prefs := h.expect(h.do("PUT", "/api/v1/me/notification-preferences", f.max, map[string]any{"items": []any{
		map[string]any{"kind": "approval.delegated", "email": true, "push": false},
	}}), http.StatusOK)
	for _, it := range prefs.Body["items"].([]any) {
		m := it.(map[string]any)
		if want := m["kind"] != "approval.delegated"; m["push"] != want {
			t.Fatalf("push preference for %s: %v", m["kind"], m["push"])
		}
	}
	// Saving without push leaves it unchanged.
	h.expect(h.do("PUT", "/api/v1/me/notification-preferences", f.max, map[string]any{"items": []any{
		map[string]any{"kind": "approval.delegated", "email": false},
	}}), http.StatusOK)
	prefs = h.expect(h.do("GET", "/api/v1/me/notification-preferences", f.max, nil), http.StatusOK)
	for _, it := range prefs.Body["items"].([]any) {
		if m := it.(map[string]any); m["kind"] == "approval.delegated" && (m["push"] != false || m["email"] != false) {
			t.Fatalf("delegated preference: %v", m)
		}
	}

	// Point profile changes at the manager, then Eve asks for one: Max gets a task.
	h.expect(h.do("PUT", "/api/v1/workflow-definitions/profile_change", f.hana, map[string]any{"name": "Profile changes",
		"steps": []any{map[string]any{"resolver": "direct_manager"}}}), http.StatusOK)
	h.expect(h.do("POST", "/api/v1/me/profile-change-requests", f.eve, bankChange), http.StatusCreated)
	if n := len(h.pushJobs(f.a.tenantID)); n != 1 {
		t.Fatalf("push jobs after assignment = %d, want 1", n)
	}

	sender := &fakePush{sent: map[string][]string{}, gone: map[string]bool{"https://push.example.com/max-laptop": true}}
	w := &notify.PushWorker{DB: h.env.DB, Sender: sender, Recipients: h.svcs.Auth, Clock: clock.System{}, Log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	h.runPushJobs(f.a.tenantID, w)
	got := sender.sent["https://push.example.com/max-phone"]
	if len(got) != 1 || !strings.Contains(got[0], `"url":"/inbox"`) || !strings.Contains(got[0], "Eve") || strings.Contains(got[0], `:"`+`,`) {
		t.Fatalf("phone payloads: %v", got)
	}
	// The dead laptop subscription was removed; the phone remains.
	var endpoints []string
	err := h.env.DB.InTx(context.Background(), uuid.MustParse(f.a.tenantID), func(ctx context.Context, tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT endpoint FROM push_subscriptions ORDER BY endpoint`)
		if err != nil {
			return err
		}
		endpoints, err = pgx.CollectRows(rows, pgx.RowTo[string])
		return err
	})
	if err != nil || len(endpoints) != 1 || endpoints[0] != "https://push.example.com/max-phone" {
		t.Fatalf("subscriptions: %v %v", endpoints, err)
	}

	// Unsubscribing removes the phone; unknown endpoints are ignored.
	h.expect(h.do("DELETE", "/api/v1/me/push-subscriptions?endpoint="+url.QueryEscape("https://push.example.com/max-phone"), f.max, nil), http.StatusNoContent)
	h.expect(h.do("DELETE", "/api/v1/me/push-subscriptions?endpoint="+url.QueryEscape("https://push.example.com/nope"), f.max, nil), http.StatusNoContent)

	// Another tenant can't see or remove these subscriptions.
	g := h.approvalFixture("push-b")
	h.expect(sub(f.eve, "https://push.example.com/eve"), http.StatusNoContent)
	h.expect(h.do("DELETE", "/api/v1/me/push-subscriptions?endpoint="+url.QueryEscape("https://push.example.com/eve"), g.eve, nil), http.StatusNoContent)
	var n int
	_ = h.env.DB.InTx(context.Background(), uuid.MustParse(g.a.tenantID), func(ctx context.Context, tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT count(*) FROM push_subscriptions WHERE endpoint = 'https://push.example.com/eve'`).Scan(&n)
	})
	if n != 0 {
		t.Fatalf("tenant B sees tenant A's subscription")
	}
	_ = h.env.DB.InTx(context.Background(), uuid.MustParse(f.a.tenantID), func(ctx context.Context, tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT count(*) FROM push_subscriptions WHERE endpoint = 'https://push.example.com/eve'`).Scan(&n)
	})
	if n != 1 {
		t.Fatalf("tenant B removed tenant A's subscription")
	}
}

func TestPushDisabled(t *testing.T) {
	h := newHarness(t)
	f := h.approvalFixture("nopush")
	cfg := h.expect(h.do("GET", "/api/v1/push/config", f.eve, nil), http.StatusOK)
	if cfg.Body["enabled"] != false {
		t.Fatalf("config: %s", cfg.Raw)
	}
	h.expectProblem(h.do("POST", "/api/v1/me/push-subscriptions", f.eve, map[string]any{"endpoint": "https://push.example.com/x",
		"keys": map[string]any{"p256dh": "a", "auth": "b"}}), http.StatusConflict, "push_disabled")
	h.expect(h.do("PUT", "/api/v1/workflow-definitions/profile_change", f.hana, map[string]any{"name": "Profile changes",
		"steps": []any{map[string]any{"resolver": "direct_manager"}}}), http.StatusOK)
	h.expect(h.do("POST", "/api/v1/me/profile-change-requests", f.eve, bankChange), http.StatusCreated)
	if n := len(h.pushJobs(f.a.tenantID)); n != 0 {
		t.Fatalf("push jobs queued while push is off: %d", n)
	}
}

func TestBulkApprove(t *testing.T) {
	h := newHarness(t)
	f := h.leaveFixture("bulk", "2025-01-01")
	pat := h.loginAs(f.a.slug, "pat@example.com")
	apply := func(tok, start string) string {
		r := h.expect(h.do("POST", "/api/v1/leave-requests", tok, map[string]any{"leave_type_id": f.unpaid, "start_date": start, "end_date": start, "reason": "x"}), http.StatusCreated)
		return h.taskFor(f.max, r.Body["approval_id"].(string))
	}
	t1, t2 := apply(f.eve, "2026-03-10"), apply(pat, "2026-03-11")
	// Eve can't decide Max's tasks; one result per task, others still approved.
	r := h.expect(h.do("POST", "/api/v1/approval-tasks/bulk-approve", f.eve, map[string]any{"task_ids": []string{t1}}), http.StatusOK)
	if res := r.Body["results"].([]any)[0].(map[string]any); res["ok"] != false || res["code"] == nil {
		t.Fatalf("eve bulk: %s", r.Raw)
	}
	r = h.expect(h.do("POST", "/api/v1/approval-tasks/bulk-approve", f.max, map[string]any{"task_ids": []string{t1, t2, t1, uuid.NewString()}, "note": "Enjoy"}), http.StatusOK)
	res := r.Body["results"].([]any)
	if len(res) != 3 || res[0].(map[string]any)["ok"] != true || res[1].(map[string]any)["ok"] != true || res[2].(map[string]any)["ok"] != false {
		t.Fatalf("results: %s", r.Raw)
	}
	inbox := h.expect(h.do("GET", "/api/v1/inbox", f.max, nil), http.StatusOK)
	if n := len(inbox.Body["items"].([]any)); n != 0 {
		t.Fatalf("inbox still has %d tasks", n)
	}
	// Approving again reports each as already decided.
	r = h.expect(h.do("POST", "/api/v1/approval-tasks/bulk-approve", f.max, map[string]any{"task_ids": []string{t1}}), http.StatusOK)
	if res := r.Body["results"].([]any)[0].(map[string]any); res["ok"] != false {
		t.Fatalf("second approve: %s", r.Raw)
	}
	h.expectProblem(h.do("POST", "/api/v1/approval-tasks/bulk-approve", f.max, map[string]any{"task_ids": []string{}}), http.StatusUnprocessableEntity, "validation_failed")
	// Tenant B can't approve tenant A's tasks.
	g := h.approvalFixture("bulk-b")
	t3 := apply(f.eve, "2026-03-12")
	r = h.expect(h.do("POST", "/api/v1/approval-tasks/bulk-approve", g.max, map[string]any{"task_ids": []string{t3}}), http.StatusOK)
	if res := r.Body["results"].([]any)[0].(map[string]any); res["ok"] != false || res["code"] != "not_found" {
		t.Fatalf("cross-tenant bulk: %s", r.Raw)
	}
}

func TestTeamTodayAndReports(t *testing.T) {
	h := newHarness(t)
	f := h.attendanceFixture("today")
	var max, eve string
	// Tuesday 3 March, 10:00 in Bengaluru: Eve checked in at 09:05.
	h.punchAt(f.a.slug, "eve@example.com", time.Date(2026, 3, 3, 3, 35, 0, 0, time.UTC), "in", blrLat, blrLng)
	h.clock.Set(time.Date(2026, 3, 3, 4, 30, 0, 0, time.UTC))
	max = h.loginAs(f.a.slug, "max@example.com")
	r := h.expect(h.do("GET", "/api/v1/team/today", max, nil), http.StatusOK)
	states := map[string]string{}
	for _, it := range r.Body["items"].([]any) {
		m := it.(map[string]any)
		states[m["employee_name"].(string)] = m["state"].(string)
	}
	// Max sees his two reports. In New York it is 23:30 on Monday the 2nd,
	// Nia's weekly off.
	if len(states) != 2 || states["Eve Test"] != "in" || states["Nia Test"] != "off" {
		t.Fatalf("team today: %s", r.Raw)
	}
	if c := r.Body["counts"].(map[string]any); c["in"] != float64(1) || c["off"] != float64(1) {
		t.Fatalf("counts: %v", c)
	}
	// HR sees everyone, paged.
	hana := h.loginAs(f.a.slug, "hana@example.com")
	p1 := h.expect(h.do("GET", "/api/v1/team/today?limit=2", hana, nil), http.StatusOK)
	if len(p1.Body["items"].([]any)) != 2 || p1.Body["next_cursor"] == nil {
		t.Fatalf("page 1: %s", p1.Raw)
	}
	p2 := h.expect(h.do("GET", "/api/v1/team/today?limit=2&cursor="+url.QueryEscape(p1.Body["next_cursor"].(string)), hana, nil), http.StatusOK)
	if len(p2.Body["items"].([]any)) != 2 || p2.Body["counts"].(map[string]any)["in"] != float64(1) {
		t.Fatalf("page 2: %s", p2.Raw)
	}
	// An employee without reports sees an empty team.
	eve = h.loginAs(f.a.slug, "eve@example.com")
	e := h.expect(h.do("GET", "/api/v1/team/today", eve, nil), http.StatusOK)
	if len(e.Body["items"].([]any)) != 0 {
		t.Fatalf("eve sees: %s", e.Raw)
	}

	// Reports: settle 2–3 March, then totals.
	h.punchAt(f.a.slug, "eve@example.com", time.Date(2026, 3, 3, 12, 40, 0, 0, time.UTC), "out", blrLat, blrLng)
	h.runAttendance(f.a.tenantID, time.Date(2026, 3, 4, 12, 0, 0, 0, time.UTC))
	h.clock.Set(time.Date(2026, 3, 4, 12, 0, 0, 0, time.UTC))
	hana = h.loginAs(f.a.slug, "hana@example.com")
	max = h.loginAs(f.a.slug, "max@example.com")
	eve = h.loginAs(f.a.slug, "eve@example.com")
	h.expectProblem(h.do("GET", "/api/v1/reports/attendance-summary?from=2026-03-01&to=2026-03-03", eve, nil), http.StatusForbidden, "forbidden")
	h.expectProblem(h.do("GET", "/api/v1/reports/attendance-summary?from=2026-03-03&to=2026-03-01", hana, nil), http.StatusUnprocessableEntity, "validation_failed")
	att := h.expect(h.do("GET", "/api/v1/reports/attendance-summary?from=2026-03-01&to=2026-03-03", max, nil), http.StatusOK)
	byName := map[string]map[string]any{}
	for _, it := range att.Body["items"].([]any) {
		m := it.(map[string]any)
		byName[m["employee_name"].(string)] = m["summary"].(map[string]any)
	}
	if len(byName) != 2 || byName["Eve Test"]["present"] != float64(1) || byName["Eve Test"]["worked_minutes"] != float64(545) {
		t.Fatalf("attendance report: %s", att.Raw)
	}

	// A name that looks like a formula is neutralised in CSV.
	admin, _ := h.login(f.a)
	h.expect(h.do("PUT", "/api/v1/employees/"+f.eveID, admin, map[string]any{"employee_code": "E1", "first_name": "=HYPERLINK(\"x\")", "last_name": "Test",
		"date_of_joining": "2025-01-06", "company_id": f.org.company, "branch_id": f.blrBranch, "department_id": f.org.dept, "designation_id": f.org.desig,
		"work_email": "eve@example.com", "date_of_birth": "1990-05-01", "manager_id": f.maxID}), http.StatusOK)
	res := h.do("GET", "/api/v1/reports/attendance-summary?from=2026-03-01&to=2026-03-03&format=csv", hana, nil)
	h.expect(res, http.StatusOK)
	if ct := res.Header.Get("Content-Type"); !strings.HasPrefix(ct, "text/csv") {
		t.Fatalf("content type %q", ct)
	}
	if cd := res.Header.Get("Content-Disposition"); cd != `attachment; filename="attendance-2026-03-01-to-2026-03-03.csv"` {
		t.Fatalf("disposition %q", cd)
	}
	recs, err := csv.NewReader(strings.NewReader(strings.TrimPrefix(string(res.Raw), "\uFEFF"))).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	if len(recs) != 5 || recs[0][0] != "employee_code" {
		t.Fatalf("csv rows: %v", recs)
	}
	for _, rec := range recs[1:] {
		if rec[0] == "E1" && (rec[1] != `'=HYPERLINK("x") Test` || rec[3] != "1" || rec[10] != "545") {
			t.Fatalf("eve row: %v", rec)
		}
	}

	// Leave balances: an opening balance on a tracked type.
	al := h.expect(h.do("POST", "/api/v1/leave-types", hana, map[string]any{"code": "AL", "name": "Annual leave", "paid": true}), http.StatusCreated).Body["id"].(string)
	h.expect(h.do("POST", "/api/v1/employees/"+f.eveID+"/leave-adjustments", hana, map[string]any{"leave_type_id": al, "days": 2.5, "note": "Opening balance"}), http.StatusCreated)
	bal := h.expect(h.do("GET", "/api/v1/reports/leave-balances", max, nil), http.StatusOK)
	found := false
	for _, it := range bal.Body["items"].([]any) {
		m := it.(map[string]any)
		if m["employee_code"] == "E1" && m["leave_type_code"] == "AL" {
			found = m["balance"] == 2.5 && m["available"] == 2.5
		}
		if m["employee_code"] == "H1" {
			t.Fatalf("manager sees HR's balances: %s", bal.Raw)
		}
	}
	if !found || bal.Body["as_of"] != "2026-03-04" {
		t.Fatalf("leave report: %s", bal.Raw)
	}
	csvRes := h.expect(h.do("GET", "/api/v1/reports/leave-balances?format=csv&as_of=2026-03-04", hana, nil), http.StatusOK)
	if !strings.Contains(string(csvRes.Raw), "E1,\"'=HYPERLINK(\"\"x\"\") Test\",Engineering,AL,Annual leave,2.5,0,0,0,2.5") {
		t.Fatalf("leave csv: %s", csvRes.Raw)
	}

	// Tenant B sees none of it.
	g := h.attendanceFixture("today-b")
	gh := h.loginAs(g.a.slug, "hana@example.com")
	other := h.expect(h.do("GET", "/api/v1/reports/leave-balances?format=csv", gh, nil), http.StatusOK)
	if strings.Contains(string(other.Raw), "HYPERLINK") {
		t.Fatalf("tenant B sees tenant A's report")
	}
	tt := h.expect(h.do("GET", "/api/v1/team/today?department_id="+f.org.dept, gh, nil), http.StatusOK)
	if len(tt.Body["items"].([]any)) != 0 {
		t.Fatalf("tenant B team today with tenant A department: %s", tt.Raw)
	}
}
