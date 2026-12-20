package app_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// orgFixture creates a company, branch, department and designation.
type orgFixture struct {
	company, branch, dept, desig string
}

func (h *harness) setupOrg(token string) orgFixture {
	h.t.Helper()
	var f orgFixture
	f.company = h.expect(h.do("POST", "/api/v1/companies", token, map[string]any{"name": "Acme", "country_code": "AE", "currency_code": "AED"}), http.StatusCreated).Body["id"].(string)
	f.branch = h.expect(h.do("POST", "/api/v1/branches", token, map[string]any{"company_id": f.company, "name": "HQ", "time_zone": "Asia/Dubai",
		"latitude": 25.2, "longitude": 55.27, "geofence_radius_m": 200}), http.StatusCreated).Body["id"].(string)
	f.dept = h.expect(h.do("POST", "/api/v1/departments", token, map[string]any{"company_id": f.company, "name": "Engineering"}), http.StatusCreated).Body["id"].(string)
	f.desig = h.expect(h.do("POST", "/api/v1/designations", token, map[string]any{"name": "Engineer"}), http.StatusCreated).Body["id"].(string)
	return f
}

func (h *harness) createEmployee(token string, f orgFixture, code, first string, manager string, extra ...any) map[string]any {
	h.t.Helper()
	body := map[string]any{"employee_code": code, "first_name": first, "last_name": "Test", "date_of_joining": "2025-01-06",
		"company_id": f.company, "branch_id": f.branch, "department_id": f.dept, "designation_id": f.desig,
		"work_email": strings.ToLower(first) + "@example.com", "date_of_birth": "1990-05-01"}
	if manager != "" {
		body["manager_id"] = manager
	}
	for i := 0; i+1 < len(extra); i += 2 {
		body[extra[i].(string)] = extra[i+1]
	}
	return h.expect(h.do("POST", "/api/v1/employees", token, body), http.StatusCreated).Body
}

// giveLogin invites an employee and accepts the invitation with the shared
// test password, as the person would from the email.
func (h *harness) giveLogin(token, employeeID string, roles ...string) {
	h.t.Helper()
	body := map[string]any{}
	if len(roles) > 0 {
		body["roles"] = roles
	}
	emp := h.expect(h.do("POST", "/api/v1/employees/"+employeeID+"/invite", token, body), http.StatusOK).Body
	email := emp["work_email"].(string)
	h.expect(h.do("POST", "/api/v1/auth/links/set-password", "", map[string]any{"token": h.linkToken(email), "password": "employee-password-1"}), http.StatusNoContent)
}

func (h *harness) loginAs(slug, email string) string {
	h.t.Helper()
	access, _ := h.login(account{slug: slug, email: email, password: "employee-password-1"})
	return access
}

func names(r resp) []string {
	var out []string
	for _, it := range r.Body["items"].([]any) {
		out = append(out, it.(map[string]any)["first_name"].(string))
	}
	slices.Sort(out)
	return out
}

func TestOrgCRUDPaginationAndArchive(t *testing.T) {
	h := newHarness(t)
	a := h.register("orgcrud")
	tok, _ := h.login(a)
	f := h.setupOrg(tok)
	h.expect(h.do("POST", "/api/v1/companies", tok, map[string]any{"name": "Beta", "country_code": "IN", "currency_code": "INR"}), http.StatusCreated)
	h.expect(h.do("POST", "/api/v1/companies", tok, map[string]any{"name": "acme", "country_code": "IN", "currency_code": "INR"}), http.StatusConflict)

	first := h.expect(h.do("GET", "/api/v1/companies?limit=1", tok, nil), http.StatusOK)
	if len(first.Body["items"].([]any)) != 1 || first.Body["next_cursor"] == nil {
		t.Fatalf("first page: %s", first.Raw)
	}
	second := h.expect(h.do("GET", "/api/v1/companies?limit=1&cursor="+first.Body["next_cursor"].(string), tok, nil), http.StatusOK)
	if got := second.Body["items"].([]any)[0].(map[string]any)["name"]; got != "Beta" || second.Body["next_cursor"] != nil {
		t.Fatalf("second page: %s", second.Raw)
	}
	h.expect(h.do("GET", "/api/v1/companies?cursor=garbage", tok, nil), http.StatusBadRequest)

	h.expect(h.do("PUT", "/api/v1/departments/"+f.dept, tok, map[string]any{"company_id": f.company, "name": "Platform"}), http.StatusOK)
	h.expect(h.do("POST", "/api/v1/branches", tok, map[string]any{"company_id": f.company, "name": "Bad", "time_zone": "Mars/Base"}), http.StatusUnprocessableEntity)

	h.expect(h.do("DELETE", "/api/v1/designations/"+f.desig, tok, nil), http.StatusNoContent)
	h.expect(h.do("DELETE", "/api/v1/designations/"+f.desig, tok, nil), http.StatusNotFound)
	if n := len(h.expect(h.do("GET", "/api/v1/designations", tok, nil), http.StatusOK).Body["items"].([]any)); n != 0 {
		t.Fatalf("archived designation listed")
	}
	if n := len(h.expect(h.do("GET", "/api/v1/designations?include_archived=true", tok, nil), http.StatusOK).Body["items"].([]any)); n != 1 {
		t.Fatalf("archived designation missing with include_archived")
	}

	cal := h.expect(h.do("POST", "/api/v1/holiday-calendars", tok, map[string]any{"name": "UAE", "country_code": "AE"}), http.StatusCreated).Body["id"].(string)
	h.expect(h.do("POST", "/api/v1/holiday-calendars/"+cal+"/holidays", tok, map[string]any{"date": "2026-12-02", "name": "National Day"}), http.StatusCreated)
	h.expect(h.do("POST", "/api/v1/holiday-calendars/"+cal+"/holidays", tok, map[string]any{"date": "2026-12-02", "name": "Dup"}), http.StatusConflict)
	hol := h.expect(h.do("GET", "/api/v1/holiday-calendars/"+cal+"/holidays?year=2026", tok, nil), http.StatusOK)
	if len(hol.Body["items"].([]any)) != 1 {
		t.Fatalf("holidays: %s", hol.Raw)
	}

	acts := h.auditActions(a.tenantID)
	for _, want := range []string{"org.company.created", "org.department.updated", "org.designation.archived", "org.holiday.created"} {
		if !slices.Contains(acts, want) {
			t.Errorf("missing audit %s", want)
		}
	}
}

func TestOrgCrossTenant(t *testing.T) {
	h := newHarness(t)
	a, b := h.register("orgxa"), h.register("orgxb")
	ta, _ := h.login(a)
	tb, _ := h.login(b)
	f := h.setupOrg(ta)
	cal := h.expect(h.do("POST", "/api/v1/holiday-calendars", ta, map[string]any{"name": "A cal"}), http.StatusCreated).Body["id"].(string)
	hol := h.expect(h.do("POST", "/api/v1/holiday-calendars/"+cal+"/holidays", ta, map[string]any{"date": "2026-01-01", "name": "NY"}), http.StatusCreated).Body["id"].(string)

	for _, path := range []string{"/api/v1/companies", "/api/v1/branches", "/api/v1/departments", "/api/v1/designations", "/api/v1/holiday-calendars"} {
		if n := len(h.expect(h.do("GET", path, tb, nil), http.StatusOK).Body["items"].([]any)); n != 0 {
			t.Errorf("tenant B sees %d rows of %s", n, path)
		}
	}
	h.expect(h.do("GET", "/api/v1/companies/"+f.company, tb, nil), http.StatusNotFound)
	h.expect(h.do("GET", "/api/v1/branches/"+f.branch, tb, nil), http.StatusNotFound)
	h.expect(h.do("PUT", "/api/v1/companies/"+f.company, tb, map[string]any{"name": "Pwn", "country_code": "AE", "currency_code": "AED"}), http.StatusNotFound)
	h.expect(h.do("PUT", "/api/v1/designations/"+f.desig, tb, map[string]any{"name": "Pwn"}), http.StatusNotFound)
	h.expect(h.do("DELETE", "/api/v1/departments/"+f.dept, tb, nil), http.StatusNotFound)
	h.expect(h.do("GET", "/api/v1/holiday-calendars/"+cal+"/holidays", tb, nil), http.StatusNotFound)
	h.expect(h.do("POST", "/api/v1/holiday-calendars/"+cal+"/holidays", tb, map[string]any{"date": "2026-02-01", "name": "X"}), http.StatusNotFound)
	h.expect(h.do("DELETE", "/api/v1/holiday-calendars/"+cal+"/holidays/"+hol, tb, nil), http.StatusNotFound)
	// Referencing tenant A's company from tenant B fails the composite foreign key.
	h.expect(h.do("POST", "/api/v1/branches", tb, map[string]any{"company_id": f.company, "name": "Sneaky", "time_zone": "UTC"}), http.StatusUnprocessableEntity)
	// Tenant A's data is unchanged.
	if got := h.expect(h.do("GET", "/api/v1/companies/"+f.company, ta, nil), http.StatusOK).Body["name"]; got != "Acme" {
		t.Fatalf("company changed: %v", got)
	}
}

func TestEmployeeHierarchyScopeAndProfile(t *testing.T) {
	h := newHarness(t)
	a := h.register("emp")
	admin, _ := h.login(a)
	f := h.setupOrg(admin)

	mgr := h.createEmployee(admin, f, "M1", "Maya", "")
	lead := h.createEmployee(admin, f, "L1", "Leo", mgr["id"].(string))
	ic := h.createEmployee(admin, f, "I1", "Ivy", lead["id"].(string))
	other := h.createEmployee(admin, f, "O1", "Omar", "")
	h.expect(h.do("POST", "/api/v1/employees", admin, map[string]any{"employee_code": "m1", "first_name": "Dup", "date_of_joining": "2025-01-01", "company_id": f.company}), http.StatusConflict)

	for _, e := range []map[string]any{mgr, lead, ic, other} {
		h.giveLogin(admin, e["id"].(string))
	}
	// Maya has reports, so her login got the manager role automatically.
	got := h.expect(h.do("GET", "/api/v1/employees/"+mgr["id"].(string), admin, nil), http.StatusOK)
	roles := got.Body["account"].(map[string]any)["roles"].([]any)
	if !slices.Contains(roles, any("manager")) {
		t.Fatalf("manager role not granted: %v", roles)
	}

	maya := h.loginAs(a.slug, "maya@example.com")
	leo := h.loginAs(a.slug, "leo@example.com")
	omar := h.loginAs(a.slug, "omar@example.com")

	if got := names(h.expect(h.do("GET", "/api/v1/employees", maya, nil), http.StatusOK)); !slices.Equal(got, []string{"Ivy", "Leo", "Maya"}) {
		t.Fatalf("maya sees %v", got)
	}
	if got := names(h.expect(h.do("GET", "/api/v1/employees", leo, nil), http.StatusOK)); !slices.Equal(got, []string{"Ivy", "Leo"}) {
		t.Fatalf("leo sees %v", got)
	}
	if got := names(h.expect(h.do("GET", "/api/v1/employees", omar, nil), http.StatusOK)); !slices.Equal(got, []string{"Omar"}) {
		t.Fatalf("omar sees %v", got)
	}
	if got := names(h.expect(h.do("GET", "/api/v1/employees?q=iv", admin, nil), http.StatusOK)); !slices.Equal(got, []string{"Ivy"}) {
		t.Fatalf("search: %v", got)
	}
	h.expect(h.do("GET", "/api/v1/employees/"+other["id"].(string), maya, nil), http.StatusNotFound)
	limited := h.expect(h.do("GET", "/api/v1/employees/"+ic["id"].(string), maya, nil), http.StatusOK)
	if _, ok := limited.Body["date_of_birth"]; ok {
		t.Fatal("manager can see a report's date of birth")
	}
	h.expect(h.do("GET", "/api/v1/employees/"+ic["id"].(string)+"/contacts", maya, nil), http.StatusForbidden)
	h.expect(h.do("POST", "/api/v1/employees", maya, map[string]any{"employee_code": "X", "first_name": "X", "date_of_joining": "2025-01-01", "company_id": f.company}), http.StatusForbidden)

	// Reporting cycles are rejected.
	body := map[string]any{"employee_code": "M1", "first_name": "Maya", "last_name": "Test", "date_of_joining": "2025-01-06", "company_id": f.company, "manager_id": ic["id"]}
	cyc := h.expect(h.do("PUT", "/api/v1/employees/"+mgr["id"].(string), admin, body), http.StatusUnprocessableEntity)
	if !strings.Contains(string(cyc.Raw), "reporting_cycle") {
		t.Fatalf("cycle error: %s", cyc.Raw)
	}

	// Self-service.
	me := h.expect(h.do("GET", "/api/v1/me", leo, nil), http.StatusOK)
	if me.Body["employee"].(map[string]any)["employee_code"] != "L1" {
		t.Fatalf("me: %s", me.Raw)
	}
	h.expect(h.do("PATCH", "/api/v1/me", leo, map[string]any{"phone": "+971500000000"}), http.StatusOK)
	contacts := map[string]any{
		"addresses":          []any{map[string]any{"kind": "current_address", "line1": "1 Road", "city": "Dubai", "country_code": "AE"}},
		"emergency_contacts": []any{map[string]any{"name": "Lea", "relationship": "spouse", "phone": "+971511111111"}},
	}
	h.expect(h.do("PUT", "/api/v1/me/contacts", leo, contacts), http.StatusOK)
	c := h.expect(h.do("GET", "/api/v1/employees/"+lead["id"].(string)+"/contacts", admin, nil), http.StatusOK)
	if len(c.Body["emergency_contacts"].([]any)) != 1 {
		t.Fatalf("contacts: %s", c.Raw)
	}
	h.expect(h.do("GET", "/api/v1/me", admin, nil), http.StatusNotFound)
}

func TestSensitiveDataAndChangeRequests(t *testing.T) {
	h := newHarness(t)
	a := h.register("sens")
	admin, _ := h.login(a)
	f := h.setupOrg(admin)
	emp := h.createEmployee(admin, f, "E1", "Eve", "")
	hr := h.createEmployee(admin, f, "H1", "Hana", "")
	h.giveLogin(admin, emp["id"].(string))
	h.giveLogin(admin, hr["id"].(string), "employee", "hr_admin")
	eve := h.loginAs(a.slug, "eve@example.com")
	hana := h.loginAs(a.slug, "hana@example.com")

	req := h.expect(h.do("POST", "/api/v1/me/profile-change-requests", eve, map[string]any{"kind": "bank_account",
		"bank_account": map[string]any{"account_holder_name": "Eve Test", "bank_name": "Emirates NBD", "account_number": "1234567890123",
			"routing_type": "iban", "routing_code": "AE070331234567890123456"}}), http.StatusCreated)
	if req.Body["summary"].(map[string]any)["account_number_last4"] != "0123" || strings.Contains(string(req.Raw), "1234567890123") {
		t.Fatalf("summary leaks or is wrong: %s", req.Raw)
	}
	h.expect(h.do("POST", "/api/v1/me/profile-change-requests", eve, map[string]any{"kind": "bank_account",
		"bank_account": map[string]any{"account_holder_name": "Eve", "bank_name": "X", "account_number": "99999999", "routing_type": "iban", "routing_code": "AE07"}}), http.StatusConflict)
	reqID := req.Body["id"].(string)

	// Employees cannot review; HR approves and the change is applied.
	h.expect(h.do("GET", "/api/v1/profile-change-requests", eve, nil), http.StatusForbidden)
	pending := h.expect(h.do("GET", "/api/v1/profile-change-requests?status=pending", hana, nil), http.StatusOK)
	if len(pending.Body["items"].([]any)) != 1 {
		t.Fatalf("pending: %s", pending.Raw)
	}
	if req.Body["approval_id"] == nil {
		t.Fatalf("no approval: %s", req.Raw)
	}
	task := h.taskFor(hana, req.Body["approval_id"].(string))
	h.expect(h.do("POST", "/api/v1/approval-tasks/"+task+"/approve", eve, map[string]any{"note": "self"}), http.StatusNotFound)
	h.expect(h.do("POST", "/api/v1/approval-tasks/"+task+"/approve", hana, map[string]any{"note": "ok"}), http.StatusOK)
	h.expect(h.do("POST", "/api/v1/approval-tasks/"+task+"/approve", hana, nil), http.StatusConflict)
	_ = reqID

	me := h.expect(h.do("GET", "/api/v1/me", eve, nil), http.StatusOK)
	bank := me.Body["sensitive"].(map[string]any)["bank_account"].(map[string]any)
	if bank["account_number_last4"] != "0123" || strings.Contains(string(me.Raw), "1234567890123") {
		t.Fatalf("masked bank: %s", me.Raw)
	}

	// Stored values are ciphertext.
	err := h.env.DB.InTx(context.Background(), uuid.MustParse(a.tenantID), func(ctx context.Context, tx pgx.Tx) error {
		var enc []byte
		if err := tx.QueryRow(ctx, `SELECT account_number_enc FROM employee_bank_accounts`).Scan(&enc); err != nil {
			return err
		}
		if bytes.Contains(enc, []byte("1234567890")) {
			t.Error("bank account stored in clear")
		}
		var payload []byte
		if err := tx.QueryRow(ctx, `SELECT payload_enc FROM profile_change_requests`).Scan(&payload); err != nil {
			return err
		}
		if bytes.Contains(payload, []byte("1234567890")) {
			t.Error("change request payload stored in clear")
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	// Only HR admins can decrypt; tenant admins and managers cannot.
	h.expect(h.do("POST", "/api/v1/employees/"+emp["id"].(string)+"/sensitive/reveal", admin, nil), http.StatusForbidden)
	h.expect(h.do("POST", "/api/v1/employees/"+emp["id"].(string)+"/sensitive/reveal", eve, nil), http.StatusForbidden)
	rv := h.expect(h.do("POST", "/api/v1/employees/"+emp["id"].(string)+"/sensitive/reveal", hana, nil), http.StatusOK)
	if rv.Body["bank_account"].(map[string]any)["account_number"] != "1234567890123" {
		t.Fatalf("reveal: %s", rv.Raw)
	}
	h.expect(h.do("PUT", "/api/v1/employees/"+emp["id"].(string)+"/government-ids", hana, map[string]any{"id_type": "passport", "number": "z1234567"}), http.StatusOK)
	s := h.expect(h.do("GET", "/api/v1/employees/"+emp["id"].(string)+"/sensitive", eve, nil), http.StatusOK)
	if s.Body["government_ids"].([]any)[0].(map[string]any)["last4"] != "4567" {
		t.Fatalf("gov id: %s", s.Raw)
	}

	// Legal name change, rejected then resubmitted and cancelled.
	ln := h.expect(h.do("POST", "/api/v1/me/profile-change-requests", eve, map[string]any{"kind": "legal_name", "legal_name": "Eve Q. Test"}), http.StatusCreated)
	lnTask := h.taskFor(hana, ln.Body["approval_id"].(string))
	h.expect(h.do("POST", "/api/v1/approval-tasks/"+lnTask+"/reject", hana, map[string]any{}), http.StatusUnprocessableEntity)
	h.expect(h.do("POST", "/api/v1/approval-tasks/"+lnTask+"/reject", hana, map[string]any{"comment": "needs proof"}), http.StatusOK)
	ln2 := h.expect(h.do("POST", "/api/v1/me/profile-change-requests", eve, map[string]any{"kind": "legal_name", "legal_name": "Eve Q. Test"}), http.StatusCreated)
	h.expect(h.do("POST", "/api/v1/me/profile-change-requests/"+ln2.Body["id"].(string)+"/cancel", eve, nil), http.StatusOK)
	mine := h.expect(h.do("GET", "/api/v1/me/profile-change-requests", eve, nil), http.StatusOK)
	if len(mine.Body["items"].([]any)) != 3 {
		t.Fatalf("my requests: %s", mine.Raw)
	}

	acts := h.auditActions(a.tenantID)
	for _, want := range []string{"profile_change.requested", "profile_change.approved", "employee.bank_account_set", "employee.sensitive_revealed", "profile_change.rejected", "profile_change.cancelled"} {
		if !slices.Contains(acts, want) {
			t.Errorf("missing audit %s", want)
		}
	}
}

func TestEmployeeCrossTenant(t *testing.T) {
	h := newHarness(t)
	a, b := h.register("empxa"), h.register("empxb")
	ta, _ := h.login(a)
	tb, _ := h.login(b)
	fa := h.setupOrg(ta)
	fb := h.setupOrg(tb)
	ea := h.createEmployee(ta, fa, "A1", "Ann", "")
	h.giveLogin(ta, ea["id"].(string), "employee", "hr_admin")
	ann := h.loginAs(a.slug, "ann@example.com")
	req := h.expect(h.do("POST", "/api/v1/me/profile-change-requests", ann, map[string]any{"kind": "legal_name", "legal_name": "Ann A"}), http.StatusCreated)
	// Another HR admin sets Ann's bank details (HR can't set their own).
	hal := h.createEmployee(ta, fa, "A2", "Hal", "")
	h.giveLogin(ta, hal["id"].(string), "employee", "hr_admin")
	h.expect(h.do("PUT", "/api/v1/employees/"+ea["id"].(string)+"/bank-account", h.loginAs(a.slug, "hal@example.com"), map[string]any{"account_holder_name": "Ann", "bank_name": "B",
		"account_number": "11112222", "routing_type": "ifsc", "routing_code": "HDFC0001234"}), http.StatusOK)

	// Tenant B's HR admin.
	eb := h.createEmployee(tb, fb, "B1", "Ben", "")
	h.giveLogin(tb, eb["id"].(string), "employee", "hr_admin")
	ben := h.loginAs(b.slug, "ben@example.com")
	id := ea["id"].(string)

	if got := names(h.expect(h.do("GET", "/api/v1/employees", ben, nil), http.StatusOK)); !slices.Equal(got, []string{"Ben"}) {
		t.Fatalf("tenant B lists %v", got)
	}
	for _, c := range []struct{ method, path string }{
		{"GET", "/api/v1/employees/" + id},
		{"GET", "/api/v1/employees/" + id + "/contacts"},
		{"GET", "/api/v1/employees/" + id + "/sensitive"},
		{"POST", "/api/v1/employees/" + id + "/sensitive/reveal"},
		{"GET", "/api/v1/approvals/" + req.Body["approval_id"].(string)},
	} {
		h.expect(h.do(c.method, c.path, ben, nil), http.StatusNotFound)
	}
	h.expect(h.do("PUT", "/api/v1/employees/"+id, tb, map[string]any{"employee_code": "A1", "first_name": "Pwn", "date_of_joining": "2025-01-01", "company_id": fb.company}), http.StatusNotFound)
	h.expect(h.do("PUT", "/api/v1/employees/"+id+"/bank-account", ben, map[string]any{"account_holder_name": "X", "bank_name": "X",
		"account_number": "99998888", "routing_type": "ifsc", "routing_code": "HDFC0009999"}), http.StatusNotFound)
	h.expect(h.do("POST", "/api/v1/employees/"+id+"/invite", tb, map[string]any{}), http.StatusNotFound)
	if n := len(h.expect(h.do("GET", "/api/v1/profile-change-requests", ben, nil), http.StatusOK).Body["items"].([]any)); n != 0 {
		t.Fatalf("tenant B sees %d change requests", n)
	}
	// Tenant B cannot point an employee at tenant A's manager or company.
	h.expect(h.do("POST", "/api/v1/employees", tb, map[string]any{"employee_code": "B2", "first_name": "X", "date_of_joining": "2025-01-01", "company_id": fb.company, "manager_id": id}), http.StatusUnprocessableEntity)
	h.expect(h.do("POST", "/api/v1/employees", tb, map[string]any{"employee_code": "B3", "first_name": "X", "date_of_joining": "2025-01-01", "company_id": fa.company}), http.StatusUnprocessableEntity)

	// Tenant A's record is intact.
	got := h.expect(h.do("GET", "/api/v1/employees/"+id, ta, nil), http.StatusOK)
	if got.Body["first_name"] != "Ann" {
		t.Fatalf("tenant A employee changed: %s", got.Raw)
	}
}

func (h *harness) postCSV(path, token, body string) resp {
	h.t.Helper()
	req, _ := http.NewRequest("POST", h.srv.URL+path, strings.NewReader(body))
	req.Header.Set("Content-Type", "text/csv")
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

func TestEmployeeImport(t *testing.T) {
	h := newHarness(t)
	a := h.register("imp")
	tok, _ := h.login(a)
	h.setupOrg(tok)

	bad := "employee_code,first_name,last_name,work_email,date_of_joining,company,department,manager_code\n" +
		"C1,Cara,One,cara@example.com,2025-01-01,Acme,Engineering,\n" +
		"C2,Cole,Two,cole@example.com,2025-13-01,Acme,Nope,C1\n" +
		"C3,Cleo,Three,cara@example.com,2025-02-01,Unknown,,\n"
	r := h.expect(h.postCSV("/api/v1/employees/import", tok, bad), http.StatusOK)
	if r.Body["created"].(float64) != 0 || len(r.Body["errors"].([]any)) < 4 {
		t.Fatalf("bad import report: %s", r.Raw)
	}
	if n := len(h.expect(h.do("GET", "/api/v1/employees", tok, nil), http.StatusOK).Body["items"].([]any)); n != 0 {
		t.Fatalf("bad import created %d employees", n)
	}

	good := "employee_code,first_name,last_name,work_email,date_of_joining,company,branch,department,designation,manager_code,employment_type\n" +
		"C2,Cole,Two,cole@example.com,2025-03-01,Acme,HQ,Engineering,Engineer,C1,contract\n" +
		"C1,Cara,One,cara@example.com,2025-01-01,acme,hq,engineering,engineer,,full_time\n"
	dry := h.expect(h.postCSV("/api/v1/employees/import?dry_run=true", tok, good), http.StatusOK)
	if dry.Body["created"].(float64) != 2 || len(dry.Body["errors"].([]any)) != 0 {
		t.Fatalf("dry run: %s", dry.Raw)
	}
	if n := len(h.expect(h.do("GET", "/api/v1/employees", tok, nil), http.StatusOK).Body["items"].([]any)); n != 0 {
		t.Fatalf("dry run persisted %d employees", n)
	}
	h.expect(h.postCSV("/api/v1/employees/import", tok, good), http.StatusOK)
	list := h.expect(h.do("GET", "/api/v1/employees?q=cole", tok, nil), http.StatusOK)
	cole := list.Body["items"].([]any)[0].(map[string]any)
	if cole["manager_name"] != "Cara One" || cole["employment_type"] != "contract" {
		t.Fatalf("imported employee: %v", cole)
	}
	// Cycles within a file are reported, not half-applied.
	cyc := "employee_code,first_name,date_of_joining,company,manager_code\nX1,Xa,2025-01-01,Acme,X2\nX2,Xb,2025-01-01,Acme,X1\n"
	cr := h.expect(h.postCSV("/api/v1/employees/import", tok, cyc), http.StatusOK)
	if cr.Body["created"].(float64) != 0 || !strings.Contains(string(cr.Raw), "reporting_cycle") {
		t.Fatalf("cycle import: %s", cr.Raw)
	}
	h.expect(h.postCSV("/api/v1/employees/import", tok, "first_name\nNo code\n"), http.StatusOK)
}

// taskFor returns the caller's pending inbox task for an approval.
func (h *harness) taskFor(token, approvalID string) string {
	h.t.Helper()
	inbox := h.expect(h.do("GET", "/api/v1/inbox", token, nil), http.StatusOK)
	for _, it := range inbox.Body["items"].([]any) {
		m := it.(map[string]any)
		if m["approval_id"] == approvalID {
			return m["id"].(string)
		}
	}
	h.t.Fatalf("no inbox task for %s: %s", approvalID, inbox.Raw)
	return ""
}

func jsonUnmarshal(b []byte, v any) error { return json.Unmarshal(b, v) }
