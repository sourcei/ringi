package app_test

import (
	"bytes"
	"context"
	"io"
	"mime/multipart"
	"net/http"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/sourcei/ringi/backend/internal/platform/civil"
)

// leaveFixture is a tenant with leave types, a policy and Eve (reports to
// Max) plus HR admin Hana.
type leaveFixture struct {
	approvalFixture
	annual, sick, unpaid, maternity, policy string
	calendar, branch                        string
}

func (h *harness) leaveFixture(prefix string, eveJoined string) leaveFixture {
	h.t.Helper()
	a := h.register(prefix)
	admin, _ := h.login(a)
	f := h.setupOrg(admin)
	// A calendar with one holiday, on Eve's branch.
	cal := h.expect(h.do("POST", "/api/v1/holiday-calendars", admin, map[string]any{"name": "India", "country_code": "IN"}), http.StatusCreated).Body["id"].(string)
	h.expect(h.do("POST", "/api/v1/holiday-calendars/"+cal+"/holidays", admin, map[string]any{"date": "2026-08-15", "name": "Independence Day"}), http.StatusCreated)
	h.expect(h.do("POST", "/api/v1/holiday-calendars/"+cal+"/holidays", admin, map[string]any{"date": "2026-08-14", "name": "Optional", "optional": true}), http.StatusCreated)
	br := h.expect(h.do("POST", "/api/v1/branches", admin, map[string]any{"company_id": f.company, "name": "Bengaluru", "time_zone": "Asia/Kolkata",
		"holiday_calendar_id": cal}), http.StatusCreated).Body["id"].(string)
	f.branch = br
	mx := h.createEmployee(admin, f, "M1", "Max", "")
	ev := h.createEmployee(admin, f, "E1", "Eve", mx["id"].(string), "date_of_joining", eveJoined, "gender", "female")
	pe := h.createEmployee(admin, f, "P1", "Pat", mx["id"].(string))
	hr := h.createEmployee(admin, f, "H1", "Hana", "")
	h.giveLogin(admin, mx["id"].(string))
	h.giveLogin(admin, ev["id"].(string))
	h.giveLogin(admin, pe["id"].(string))
	h.giveLogin(admin, hr["id"].(string), "employee", "hr_admin")
	hana := h.loginAs(a.slug, "hana@example.com")

	typ := func(body map[string]any) string {
		return h.expect(h.do("POST", "/api/v1/leave-types", hana, body), http.StatusCreated).Body["id"].(string)
	}
	lf := leaveFixture{calendar: cal, branch: br}
	lf.annual = typ(map[string]any{"code": "AL", "name": "Annual leave", "paid": true})
	lf.sick = typ(map[string]any{"code": "SL", "name": "Sick leave", "paid": true, "attachment_after_days": 2})
	lf.unpaid = typ(map[string]any{"code": "UL", "name": "Unpaid leave", "paid": false, "tracks_balance": false, "allow_half_day": false})
	lf.maternity = typ(map[string]any{"code": "ML", "name": "Maternity leave", "paid": true, "eligible_gender": "female", "min_tenure_days": 80})
	lf.policy = h.expect(h.do("POST", "/api/v1/leave-policies", hana, map[string]any{
		"name": "Standard",
		"rules": []any{
			map[string]any{"leave_type_id": lf.annual, "effective_from": "2026-01-01", "accrual": "monthly", "annual_days": 18, "prorate_joiners": true,
				"carry_forward_max_days": 5, "carry_forward_expiry_months": 3, "allow_negative": false, "max_consecutive_days": 15},
			map[string]any{"leave_type_id": lf.sick, "effective_from": "2026-01-01", "accrual": "yearly", "annual_days": 12, "prorate_joiners": true,
				"carry_forward_max_days": 0, "allow_negative": false},
			map[string]any{"leave_type_id": lf.maternity, "effective_from": "2026-01-01", "accrual": "none", "annual_days": 0, "prorate_joiners": false, "allow_negative": true},
		},
		"assignments": []any{map[string]any{"scope": "company", "scope_id": f.company, "effective_from": "2026-01-01"}},
	}), http.StatusCreated).Body["id"].(string)
	lf.approvalFixture = approvalFixture{a: a, admin: admin, hana: hana, eve: h.loginAs(a.slug, "eve@example.com"), max: h.loginAs(a.slug, "max@example.com"),
		eveID: ev["id"].(string), maxID: mx["id"].(string), hrID: hr["id"].(string), org: f}
	return lf
}

// accrue runs the accrual job for a tenant as of a date.
func (h *harness) accrue(tenantID string, on civil.Date) {
	h.t.Helper()
	err := h.env.DB.InTx(context.Background(), uuid.MustParse(tenantID), func(ctx context.Context, tx pgx.Tx) error {
		_, err := h.svcs.Leave.RunAccruals(ctx, tx, on)
		return err
	})
	if err != nil {
		h.t.Fatal(err)
	}
}

// at moves the clock to a date (09:00 UTC) and returns fresh tokens.
func (h *harness) at(f *leaveFixture, date string) {
	h.t.Helper()
	d := civil.MustParse(date)
	h.clock.Set(time.Date(d.Year, d.Month, d.Day, 9, 0, 0, 0, time.UTC))
	f.eve = h.loginAs(f.a.slug, "eve@example.com")
	f.max = h.loginAs(f.a.slug, "max@example.com")
	f.hana = h.loginAs(f.a.slug, "hana@example.com")
}

func balanceOf(r resp, typeID string) map[string]any {
	for _, it := range r.Body["items"].([]any) {
		m := it.(map[string]any)
		if m["leave_type_id"] == typeID {
			return m
		}
	}
	return nil
}

func (h *harness) applyAndApprove(f leaveFixture, body map[string]any) map[string]any {
	h.t.Helper()
	req := h.expect(h.do("POST", "/api/v1/leave-requests", f.eve, body), http.StatusCreated)
	task := h.taskFor(f.max, req.Body["approval_id"].(string))
	h.expect(h.do("POST", "/api/v1/approval-tasks/"+task+"/approve", f.max, nil), http.StatusOK)
	return req.Body
}

// TestLeaveYearSimulation runs the accrual job every day for 14 months with
// a fake clock and checks balances against the expected ledger.
func TestLeaveYearSimulation(t *testing.T) {
	h := newHarness(t)
	f := h.leaveFixture("leavesim", "2026-03-16")

	run := func(from, to string) {
		for d := civil.MustParse(from); !d.After(civil.MustParse(to)); d = d.AddDays(1) {
			h.accrue(f.a.tenantID, d)
		}
	}
	balance := func(on, typeID string) float64 {
		r := h.expect(h.do("GET", "/api/v1/me/leave-balances?as_of="+on, f.eve, nil), http.StatusOK)
		b := balanceOf(r, typeID)
		if b == nil {
			t.Fatalf("no %s balance on %s: %s", typeID, on, r.Raw)
		}
		return b["balance"].(float64)
	}

	// Joining 16 March: March annual leave is pro-rated (16/31 of 1.5 → 1
	// day rounded to the half); sick leave is 291/365 of 12 → 9.5 days.
	h.at(&f, "2026-03-16")
	run("2026-03-01", "2026-03-16")
	if got := balance("2026-03-31", f.annual); got != 1 {
		t.Fatalf("March annual %v", got)
	}
	if got := balance("2026-03-31", f.sick); got != 9.5 {
		t.Fatalf("sick %v", got)
	}
	// Running again changes nothing (idempotent).
	run("2026-03-16", "2026-03-16")
	if got := balance("2026-03-31", f.annual); got != 1 {
		t.Fatalf("after rerun %v", got)
	}

	// On 1 June, three more months have accrued plus June's credit in
	// advance (1.5 each): 5.5 days. Take 1–5 June: 5 days.
	run("2026-03-17", "2026-06-01")
	h.at(&f, "2026-06-01")
	if got := balance("2026-06-01", f.annual); got != 5.5 {
		t.Fatalf("June annual %v", got)
	}
	h.applyAndApprove(f, map[string]any{"leave_type_id": f.annual, "start_date": "2026-06-01", "end_date": "2026-06-05"})

	// Through the year end. Dec 31 balance: 1 + 9×1.5 − 5 = 9.5; 5 carry, 4.5 lapse.
	run("2026-06-02", "2027-01-02")
	h.at(&f, "2027-01-02")
	if got := balance("2026-12-30", f.annual); got != 9.5 {
		t.Fatalf("Dec 30 annual %v", got)
	}
	if got := balance("2026-12-31", f.annual); got != 5 {
		t.Fatalf("after lapse %v", got)
	}
	// Sick leave has no carry-over: 9.5 lapse, then 12 fresh on 1 January.
	if got := balance("2026-12-31", f.sick); got != 0 {
		t.Fatalf("sick after lapse %v", got)
	}
	if got := balance("2027-01-01", f.sick); got != 12 {
		t.Fatalf("sick 2027 %v", got)
	}

	// Use 2 carried days in February; the other 3 expire on 1 April.
	run("2027-01-03", "2027-01-25")
	h.at(&f, "2027-01-25")
	h.applyAndApprove(f, map[string]any{"leave_type_id": f.annual, "start_date": "2027-02-01", "end_date": "2027-02-02"})
	run("2027-01-26", "2027-04-30")
	h.at(&f, "2027-04-30")
	if got := balance("2027-03-31", f.annual); got != 5+4.5-2 { // carried 5, three months of 1.5, minus 2
		t.Fatalf("before expiry %v", got)
	}
	if got := balance("2027-04-30", f.annual); got != 5+6-2-3 {
		t.Fatalf("after expiry %v", got)
	}

	// The ledger tells the story, entry by entry.
	led := h.expect(h.do("GET", "/api/v1/me/leave-ledger?leave_type_id="+f.annual+"&limit=200", f.eve, nil), http.StatusOK)
	var kinds []string
	var sum float64
	for _, it := range led.Body["items"].([]any) {
		m := it.(map[string]any)
		kinds = append(kinds, m["kind"].(string))
		sum += m["days"].(float64)
	}
	if sum != 6 || !slices.Contains(kinds, "carry_forward_lapse") || !slices.Contains(kinds, "carry_forward_expiry") || slices.Index(kinds, "taken") < 0 {
		t.Fatalf("ledger sum %v kinds %v", sum, kinds)
	}
	if n := len(kinds); n != 4+10+2+1+1 { // 2027: 4 accruals; 2026: 10 accruals, 2 taken, 1 lapse, 1 expiry
		t.Fatalf("%d entries: %v", n, kinds)
	}
	bal := h.expect(h.do("GET", "/api/v1/me/leave-balances", f.eve, nil), http.StatusOK)
	al := balanceOf(bal, f.annual)
	if al["accrued_this_year"].(float64) != 6 || al["taken_this_year"].(float64) != 2 || al["available"].(float64) != 6 {
		t.Fatalf("this year: %v", al)
	}
}

func (h *harness) upload(token string, name string, content []byte) resp {
	h.t.Helper()
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	_ = w.WriteField("purpose", "leave_attachment")
	fw, _ := w.CreateFormFile("file", name)
	_, _ = fw.Write(content)
	_ = w.Close()
	req, _ := http.NewRequest("POST", h.srv.URL+"/api/v1/files", &buf)
	req.Header.Set("Content-Type", w.FormDataContentType())
	req.Header.Set("Authorization", "Bearer "+token)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		h.t.Fatal(err)
	}
	defer func() { _ = res.Body.Close() }()
	raw, _ := io.ReadAll(res.Body)
	out := resp{Status: res.StatusCode, Header: res.Header, Raw: raw}
	_ = jsonUnmarshal(raw, &out.Body)
	return out
}

var pdf = []byte("%PDF-1.4\n1 0 obj << >> endobj\ntrailer << >>\n%%EOF\n")

func TestLeaveRules(t *testing.T) {
	h := newHarness(t)
	f := h.leaveFixture("leaverules", "2025-01-06")
	h.at(&f, "2026-03-02")
	h.accrue(f.a.tenantID, civil.MustParse("2026-03-02"))

	// Only HR sets leave up; everyone can read the types.
	h.expect(h.do("POST", "/api/v1/leave-types", f.eve, map[string]any{"code": "X", "name": "X", "paid": true}), http.StatusForbidden)
	h.expect(h.do("GET", "/api/v1/leave-policies", f.max, nil), http.StatusForbidden)
	if n := len(h.expect(h.do("GET", "/api/v1/leave-types", f.eve, nil), http.StatusOK).Body["items"].([]any)); n != 4 {
		t.Fatalf("types: %d", n)
	}
	h.expect(h.do("POST", "/api/v1/leave-types", f.hana, map[string]any{"code": "al", "name": "Dup", "paid": true}), http.StatusUnprocessableEntity)
	pol := h.expect(h.do("GET", "/api/v1/leave-policies/"+f.policy, f.hana, nil), http.StatusOK)
	if pol.Body["assignments"].([]any)[0].(map[string]any)["scope_name"] != "Acme" {
		t.Fatalf("policy: %s", pol.Raw)
	}

	// 4.5 annual days by March (3 × 1.5). The quote skips the weekend and
	// the Independence Day holiday, but not the optional holiday.
	q := h.expect(h.do("POST", "/api/v1/leave-requests/quote", f.eve, map[string]any{"leave_type_id": f.annual,
		"start_date": "2026-08-13", "end_date": "2026-08-17", "end_half": true}), http.StatusOK)
	if q.Body["days"].(float64) != 2.5 || q.Body["available_before"].(float64) != 4.5 || q.Body["available_after"].(float64) != 2 {
		t.Fatalf("quote: %s", q.Raw)
	}
	kinds := []string{}
	for _, d := range q.Body["breakdown"].([]any) {
		kinds = append(kinds, d.(map[string]any)["kind"].(string))
	}
	if !slices.Equal(kinds, []string{"working", "working", "holiday", "weekly_off", "working"}) {
		t.Fatalf("breakdown %v", kinds)
	}

	apply := func(body map[string]any, status int) resp {
		return h.expect(h.do("POST", "/api/v1/leave-requests", f.eve, body), status)
	}
	// Too much, weekend only, half day not allowed, not eligible, needs a file.
	apply(map[string]any{"leave_type_id": f.annual, "start_date": "2026-03-09", "end_date": "2026-03-13"}, http.StatusUnprocessableEntity)
	apply(map[string]any{"leave_type_id": f.annual, "start_date": "2026-03-07", "end_date": "2026-03-08"}, http.StatusUnprocessableEntity)
	apply(map[string]any{"leave_type_id": f.unpaid, "start_date": "2026-03-09", "end_date": "2026-03-09", "start_half": true}, http.StatusUnprocessableEntity)
	pat := h.loginAs(f.a.slug, "pat@example.com")
	h.expect(h.do("POST", "/api/v1/leave-requests", pat, map[string]any{"leave_type_id": f.maternity, "start_date": "2026-04-01", "end_date": "2026-04-02"}), http.StatusUnprocessableEntity)
	needs := apply(map[string]any{"leave_type_id": f.sick, "start_date": "2026-03-09", "end_date": "2026-03-11"}, http.StatusUnprocessableEntity)
	if needs.Body["errors"].([]any)[0].(map[string]any)["field"] != "attachment_id" {
		t.Fatalf("needs file: %s", needs.Raw)
	}

	// Upload a certificate; other people's files can't be attached.
	if r := h.upload(f.eve, "evil.html", []byte("<html><script>alert(1)</script></html>")); r.Status != http.StatusUnsupportedMediaType {
		t.Fatalf("html upload: %d %s", r.Status, r.Raw)
	}
	file := h.expect(h.upload(f.eve, "../../certificate.pdf", pdf), http.StatusCreated)
	if file.Body["file_name"] != "certificate.pdf" || file.Body["content_type"] != "application/pdf" {
		t.Fatalf("file: %s", file.Raw)
	}
	maxFile := h.expect(h.upload(f.max, "x.pdf", pdf), http.StatusCreated)
	apply(map[string]any{"leave_type_id": f.sick, "start_date": "2026-03-09", "end_date": "2026-03-11", "attachment_id": maxFile.Body["id"]}, http.StatusUnprocessableEntity)
	sick := apply(map[string]any{"leave_type_id": f.sick, "start_date": "2026-03-09", "end_date": "2026-03-11", "attachment_id": file.Body["id"],
		"reason": "Flu"}, http.StatusCreated)
	if sick.Body["days"].(float64) != 3 || sick.Body["has_attachment"] != true || sick.Body["status"] != "pending" {
		t.Fatalf("sick: %s", sick.Raw)
	}
	sickID := sick.Body["id"].(string)
	// Overlaps are refused; unpaid leave needs no balance.
	apply(map[string]any{"leave_type_id": f.unpaid, "start_date": "2026-03-11", "end_date": "2026-03-12"}, http.StatusConflict)
	apply(map[string]any{"leave_type_id": f.unpaid, "start_date": "2026-03-16", "end_date": "2026-03-20"}, http.StatusCreated)

	// The manager sees the request, reason and attachment; a peer does not.
	inbox := h.expect(h.do("GET", "/api/v1/inbox", f.max, nil), http.StatusOK)
	sum := inbox.Body["items"].([]any)[0].(map[string]any)["summary"].(map[string]any)
	if sum["leave_type"] != "Sick leave" || sum["days"] != "3" || sum["reason"] != "Flu" {
		t.Fatalf("summary: %v", sum)
	}
	for _, tok := range []string{f.max, f.hana, f.eve} {
		req, _ := http.NewRequest("GET", h.srv.URL+"/api/v1/leave-requests/"+sickID+"/attachment", nil)
		req.Header.Set("Authorization", "Bearer "+tok)
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		body, _ := io.ReadAll(res.Body)
		_ = res.Body.Close()
		if res.StatusCode != 200 || !bytes.Equal(body, pdf) || res.Header.Get("Content-Disposition") != `attachment; filename=certificate.pdf` {
			t.Fatalf("download: %d %q %q", res.StatusCode, res.Header.Get("Content-Disposition"), body)
		}
	}
	h.expect(h.do("GET", "/api/v1/leave-requests/"+sickID+"/attachment", pat, nil), http.StatusNotFound)
	h.expect(h.do("GET", "/api/v1/leave-requests/"+sickID, pat, nil), http.StatusNotFound)

	// Pending days are reserved.
	bal := balanceOf(h.expect(h.do("GET", "/api/v1/me/leave-balances", f.eve, nil), http.StatusOK), f.sick)
	if bal["pending"].(float64) != 3 || bal["available"].(float64) != 9 {
		t.Fatalf("sick balance: %v", bal)
	}

	// Team calendar: the manager sees the type, a peer only that Eve is away.
	cal := h.expect(h.do("GET", "/api/v1/team/leave-calendar?from=2026-03-01&to=2026-03-31", pat, nil), http.StatusOK)
	if len(cal.Body["items"].([]any)) != 2 || cal.Body["items"].([]any)[0].(map[string]any)["leave_type_name"] != nil {
		t.Fatalf("peer calendar: %s", cal.Raw)
	}
	cal = h.expect(h.do("GET", "/api/v1/team/leave-calendar?from=2026-03-01&to=2026-03-31", f.max, nil), http.StatusOK)
	if cal.Body["items"].([]any)[0].(map[string]any)["leave_type_name"] != "Sick leave" {
		t.Fatalf("manager calendar: %s", cal.Raw)
	}
	h.expect(h.do("GET", "/api/v1/team/leave-calendar?from=2026-01-01&to=2026-12-31", f.max, nil), http.StatusUnprocessableEntity)

	// Approve: the ledger books the days.
	h.expect(h.do("POST", "/api/v1/approval-tasks/"+h.taskFor(f.max, sick.Body["approval_id"].(string))+"/approve", f.max, nil), http.StatusOK)
	got := h.expect(h.do("GET", "/api/v1/leave-requests/"+sickID, f.eve, nil), http.StatusOK)
	if got.Body["status"] != "approved" {
		t.Fatalf("approved: %s", got.Raw)
	}
	// Managers see team requests and balances but not the ledger.
	team := h.expect(h.do("GET", "/api/v1/leave-requests?scope=team", f.max, nil), http.StatusOK)
	if len(team.Body["items"].([]any)) != 2 {
		t.Fatalf("team: %s", team.Raw)
	}
	h.expect(h.do("GET", "/api/v1/employees/"+f.eveID+"/leave-balances", f.max, nil), http.StatusOK)
	h.expect(h.do("GET", "/api/v1/employees/"+f.eveID+"/leave-ledger", f.max, nil), http.StatusNotFound)
	h.expect(h.do("GET", "/api/v1/employees/"+f.eveID+"/leave-balances", pat, nil), http.StatusNotFound)

	// Eve cancels approved leave before it starts: days come back. Once it
	// has started only HR can cancel.
	h.expect(h.do("POST", "/api/v1/leave-requests/"+sickID+"/cancel", f.max, nil), http.StatusForbidden)
	h.expect(h.do("POST", "/api/v1/leave-requests/"+sickID+"/cancel", f.eve, nil), http.StatusOK)
	bal = balanceOf(h.expect(h.do("GET", "/api/v1/me/leave-balances", f.eve, nil), http.StatusOK), f.sick)
	if bal["available"].(float64) != 12 {
		t.Fatalf("after cancel: %v", bal)
	}
	if !slices.Contains(h.notificationKinds(f.max), "leave.cancelled") {
		t.Fatal("manager not told of cancellation")
	}
	al := h.applyAndApprove(f, map[string]any{"leave_type_id": f.annual, "start_date": "2026-03-05", "end_date": "2026-03-05"})
	h.at(&f, "2026-03-06")
	h.expect(h.do("POST", "/api/v1/leave-requests/"+al["id"].(string)+"/cancel", f.eve, nil), http.StatusConflict)
	h.expect(h.do("POST", "/api/v1/leave-requests/"+al["id"].(string)+"/cancel", f.hana, nil), http.StatusOK)

	// HR adjusts a balance with a note.
	h.expect(h.do("POST", "/api/v1/employees/"+f.eveID+"/leave-adjustments", f.max, map[string]any{"leave_type_id": f.annual, "days": 1, "note": "x"}), http.StatusForbidden)
	adj := h.expect(h.do("POST", "/api/v1/employees/"+f.eveID+"/leave-adjustments", f.hana, map[string]any{"leave_type_id": f.annual, "days": 1.5, "note": "Worked on a holiday"}), http.StatusCreated)
	if adj.Body["kind"] != "adjustment" || adj.Body["days"].(float64) != 1.5 {
		t.Fatalf("adjustment: %s", adj.Raw)
	}

	// The ledger is append-only, even for direct SQL as the app role.
	err := h.env.DB.InTx(context.Background(), uuid.MustParse(f.a.tenantID), func(ctx context.Context, tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `UPDATE leave_ledger SET amount = 9999`)
		return err
	})
	if err == nil {
		t.Fatal("ledger rows can be updated")
	}

	acts := h.auditActions(f.a.tenantID)
	for _, want := range []string{"leave_type.created", "leave_policy.created", "leave.requested", "leave.approved", "leave.cancelled", "leave.adjusted", "file.uploaded", "leave.attachment_downloaded"} {
		if !slices.Contains(acts, want) {
			t.Errorf("missing audit %s", want)
		}
	}
}

func TestLeaveCrossTenant(t *testing.T) {
	h := newHarness(t)
	fa := h.leaveFixture("leavexa", "2025-01-06")
	fb := h.leaveFixture("leavexb", "2025-01-06")
	h.at(&fa, "2026-03-02")
	h.at(&fb, "2026-03-02")
	h.accrue(fa.a.tenantID, civil.MustParse("2026-03-02"))
	h.accrue(fb.a.tenantID, civil.MustParse("2026-03-02"))
	file := h.expect(h.upload(fa.eve, "c.pdf", pdf), http.StatusCreated).Body["id"].(string)
	req := h.expect(h.do("POST", "/api/v1/leave-requests", fa.eve, map[string]any{"leave_type_id": fa.sick, "start_date": "2026-03-09",
		"end_date": "2026-03-11", "attachment_id": file}), http.StatusCreated).Body
	reqID := req["id"].(string)

	for _, tok := range []string{fb.hana, fb.admin, fb.max} {
		for _, c := range []struct{ method, path string }{
			{"GET", "/api/v1/leave-requests/" + reqID},
			{"GET", "/api/v1/leave-requests/" + reqID + "/attachment"},
			{"POST", "/api/v1/leave-requests/" + reqID + "/cancel"},
			{"GET", "/api/v1/employees/" + fa.eveID + "/leave-balances"},
			{"GET", "/api/v1/employees/" + fa.eveID + "/leave-ledger"},
		} {
			h.expect(h.do(c.method, c.path, tok, nil), http.StatusNotFound)
		}
	}
	h.expect(h.do("GET", "/api/v1/leave-policies/"+fa.policy, fb.hana, nil), http.StatusNotFound)
	h.expect(h.do("PUT", "/api/v1/leave-types/"+fa.annual, fb.hana, map[string]any{"code": "X", "name": "X", "paid": true}), http.StatusNotFound)
	h.expect(h.do("DELETE", "/api/v1/leave-types/"+fa.annual, fb.hana, nil), http.StatusNotFound)
	h.expect(h.do("DELETE", "/api/v1/leave-policies/"+fa.policy, fb.hana, nil), http.StatusNotFound)
	h.expect(h.do("POST", "/api/v1/employees/"+fa.eveID+"/leave-adjustments", fb.hana, map[string]any{"leave_type_id": fb.annual, "days": 5, "note": "x"}), http.StatusNotFound)
	// Tenant B can't use tenant A's types, files or scopes.
	h.expect(h.do("POST", "/api/v1/leave-requests", fb.eve, map[string]any{"leave_type_id": fa.annual, "start_date": "2026-03-09", "end_date": "2026-03-09"}), http.StatusUnprocessableEntity)
	h.expect(h.do("POST", "/api/v1/leave-requests", fb.eve, map[string]any{"leave_type_id": fb.sick, "start_date": "2026-03-09", "end_date": "2026-03-11", "attachment_id": file}), http.StatusUnprocessableEntity)
	h.expect(h.do("PUT", "/api/v1/leave-policies/"+fb.policy, fb.hana, map[string]any{"name": "B", "rules": []any{},
		"assignments": []any{map[string]any{"scope": "company", "scope_id": fa.org.company, "effective_from": "2026-01-01"}}}), http.StatusUnprocessableEntity)
	h.expect(h.do("PUT", "/api/v1/leave-policies/"+fb.policy, fb.hana, map[string]any{"name": "B", "assignments": []any{},
		"rules": []any{map[string]any{"leave_type_id": fa.annual, "effective_from": "2026-01-01", "accrual": "yearly", "annual_days": 99, "prorate_joiners": false, "allow_negative": false}}}), http.StatusUnprocessableEntity)
	// Lists and calendars show nothing of tenant A.
	if n := len(h.expect(h.do("GET", "/api/v1/leave-requests?scope=team", fb.hana, nil), http.StatusOK).Body["items"].([]any)); n != 0 {
		t.Fatalf("tenant B sees %d requests", n)
	}
	if n := len(h.expect(h.do("GET", "/api/v1/team/leave-calendar?from=2026-03-01&to=2026-03-31", fb.hana, nil), http.StatusOK).Body["items"].([]any)); n != 0 {
		t.Fatalf("tenant B calendar has %d", n)
	}
	// Tenant B's accrual run posts nothing for tenant A.
	err := h.env.DB.InTx(context.Background(), uuid.MustParse(fb.a.tenantID), func(ctx context.Context, tx pgx.Tx) error {
		for _, table := range []string{"leave_types", "leave_policies", "leave_policy_rules", "leave_policy_assignments", "leave_requests", "leave_ledger", "files"} {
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
	// Tenant A's request is untouched.
	if st := h.expect(h.do("GET", "/api/v1/leave-requests/"+reqID, fa.eve, nil), http.StatusOK).Body["status"]; st != "pending" {
		t.Fatalf("tenant A request: %v", st)
	}
}
