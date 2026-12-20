package app_test

import (
	"net/http"
	"testing"
)

func TestHolidayRegionsRecurringAndMyHolidays(t *testing.T) {
	h := newHarness(t)
	a := h.register("hols")
	admin, _ := h.login(a)
	f := h.setupOrg(admin)
	cal := h.expect(h.do("POST", "/api/v1/holiday-calendars", admin, map[string]any{"name": "India", "country_code": "IN"}), http.StatusCreated).Body["id"].(string)
	add := func(body map[string]any) map[string]any {
		return h.expect(h.do("POST", "/api/v1/holiday-calendars/"+cal+"/holidays", admin, body), http.StatusCreated).Body
	}
	republic := add(map[string]any{"date": "2025-01-26", "name": "Republic Day", "recurring": true})
	if republic["recurring"] != true || len(republic["regions"].([]any)) != 0 {
		t.Fatalf("created: %v", republic)
	}
	add(map[string]any{"date": "2026-05-01", "name": "Maharashtra Day", "regions": []string{"Maharashtra", " maharashtra "}})
	add(map[string]any{"date": "2026-03-19", "name": "Gudi Padwa", "optional": true, "regions": []string{"Maharashtra"}})

	branch := func(name, region string) string {
		return h.expect(h.do("POST", "/api/v1/branches", admin, map[string]any{"company_id": f.company, "name": name, "time_zone": "Asia/Kolkata",
			"holiday_calendar_id": cal, "region": region}), http.StatusCreated).Body["id"].(string)
	}
	pune, blr := branch("Pune", "Maharashtra"), branch("Bengaluru", "Karnataka")
	person := func(code, first, branchID string) string {
		e := h.createEmployee(admin, f, code, first, "")
		e["branch_id"] = branchID
		h.expect(h.do("PUT", "/api/v1/employees/"+e["id"].(string), admin, e), http.StatusOK)
		h.expect(h.do("POST", "/api/v1/employees/"+e["id"].(string)+"/account", admin, map[string]any{"password": "holiday-password-1"}), http.StatusCreated)
		tok, _ := h.login(account{slug: a.slug, email: first + "@example.com", password: "holiday-password-1"})
		return tok
	}
	priya, kiran := person("H1", "priya", pune), person("H2", "kiran", blr)

	names := func(tok, from, to string) []string {
		r := h.expect(h.do("GET", "/api/v1/me/holidays?from="+from+"&to="+to, tok, nil), http.StatusOK)
		out := []string{}
		for _, it := range r.Body["items"].([]any) {
			m := it.(map[string]any)
			out = append(out, m["date"].(string)+" "+m["name"].(string))
		}
		return out
	}
	got := names(priya, "2026-01-01", "2027-12-31")
	want := []string{"2026-01-26 Republic Day", "2026-03-19 Gudi Padwa", "2026-05-01 Maharashtra Day", "2027-01-26 Republic Day"}
	if len(got) != len(want) {
		t.Fatalf("Pune: %v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("Pune: %v", got)
		}
	}
	if got := names(kiran, "2026-01-01", "2026-12-31"); len(got) != 1 || got[0] != "2026-01-26 Republic Day" {
		t.Fatalf("Bengaluru: %v", got)
	}
	opt := h.expect(h.do("GET", "/api/v1/me/holidays?from=2026-03-19&to=2026-03-19", priya, nil), http.StatusOK)
	if it := opt.Body["items"].([]any)[0].(map[string]any); it["optional"] != true || opt.Body["calendar_name"] != "India" {
		t.Fatalf("optional: %s", opt.Raw)
	}
	// HR without an employee record get an empty list; bad ranges are refused.
	if got := names(admin, "2026-01-01", "2026-12-31"); len(got) != 0 {
		t.Fatalf("admin: %v", got)
	}
	h.expectProblem(h.do("GET", "/api/v1/me/holidays?from=2026-12-31&to=2026-01-01", priya, nil), http.StatusUnprocessableEntity, "validation_failed")
	h.expectProblem(h.do("GET", "/api/v1/me/holidays?from=2020-01-01&to=2026-01-01", priya, nil), http.StatusUnprocessableEntity, "validation_failed")

	// Editing a holiday: make Republic Day stop being yearly.
	id := republic["id"].(string)
	up := h.expect(h.do("PUT", "/api/v1/holiday-calendars/"+cal+"/holidays/"+id, admin,
		map[string]any{"date": "2025-01-26", "name": "Republic Day (2025)", "recurring": false}), http.StatusOK)
	if up.Body["recurring"] != false || up.Body["name"] != "Republic Day (2025)" {
		t.Fatalf("update: %s", up.Raw)
	}
	if got := names(kiran, "2026-01-01", "2026-12-31"); len(got) != 0 {
		t.Fatalf("after update: %v", got)
	}
	// Employees can't edit holidays; the same date twice is a conflict.
	h.expectProblem(h.do("PUT", "/api/v1/holiday-calendars/"+cal+"/holidays/"+id, priya, map[string]any{"date": "2025-01-26", "name": "x"}), http.StatusForbidden, "forbidden")
	h.expectProblem(h.do("PUT", "/api/v1/holiday-calendars/"+cal+"/holidays/"+id, admin, map[string]any{"date": "2026-05-01", "name": "Clash"}), http.StatusConflict, "holiday_exists")
	if acts := h.auditActions(a.tenantID); !contains(acts, "org.holiday.updated") {
		t.Fatalf("audit: %v", acts)
	}

	// Tenant B can't see or change tenant A's holidays.
	b := h.register("holsb")
	tokB, _ := h.login(b)
	h.expectProblem(h.do("PUT", "/api/v1/holiday-calendars/"+cal+"/holidays/"+id, tokB, map[string]any{"date": "2025-01-26", "name": "Hijack"}), http.StatusNotFound, "not_found")
	h.expectProblem(h.do("GET", "/api/v1/holiday-calendars/"+cal+"/holidays", tokB, nil), http.StatusNotFound, "not_found")
	if got := names(tokB, "2025-01-01", "2026-12-31"); len(got) != 0 {
		t.Fatalf("tenant B sees: %v", got)
	}
}
