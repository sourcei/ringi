package app_test

import (
	"context"
	"fmt"
	"net/http"
	"sort"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

const (
	blrLat, blrLng = 12.9716, 77.5946
)

// attendanceFixture: Eve works days in Bengaluru (geofenced, Holi on 4 March,
// Saturday/Sunday off); Nia works nights in New York (Monday off). Both
// report to Max; Hana is HR.
type attendanceFixture struct {
	approvalFixture
	niaID           string
	general, night  string
	unpaid          string
	blrBranch, nyBr string
}

func (h *harness) attendanceFixture(prefix string) attendanceFixture {
	h.t.Helper()
	h.clock.Set(time.Date(2026, 2, 27, 9, 0, 0, 0, time.UTC))
	a := h.register(prefix)
	admin, _ := h.login(a)
	f := h.setupOrg(admin)
	in := h.expect(h.do("POST", "/api/v1/holiday-calendars", admin, map[string]any{"name": "India", "country_code": "IN"}), http.StatusCreated).Body["id"].(string)
	h.expect(h.do("POST", "/api/v1/holiday-calendars/"+in+"/holidays", admin, map[string]any{"date": "2026-03-04", "name": "Holi"}), http.StatusCreated)
	us := h.expect(h.do("POST", "/api/v1/holiday-calendars", admin, map[string]any{"name": "US nights", "country_code": "US", "weekly_off_days": []int{1}}), http.StatusCreated).Body["id"].(string)
	blr := h.expect(h.do("POST", "/api/v1/branches", admin, map[string]any{"company_id": f.company, "name": "Bengaluru", "time_zone": "Asia/Kolkata",
		"holiday_calendar_id": in, "latitude": blrLat, "longitude": blrLng, "geofence_radius_m": 300}), http.StatusCreated).Body["id"].(string)
	ny := h.expect(h.do("POST", "/api/v1/branches", admin, map[string]any{"company_id": f.company, "name": "New York", "time_zone": "America/New_York",
		"holiday_calendar_id": us}), http.StatusCreated).Body["id"].(string)
	mx := h.createEmployee(admin, f, "M1", "Max", "", "branch_id", blr)
	ev := h.createEmployee(admin, f, "E1", "Eve", mx["id"].(string), "branch_id", blr)
	ni := h.createEmployee(admin, f, "N1", "Nia", mx["id"].(string), "branch_id", ny)
	hr := h.createEmployee(admin, f, "H1", "Hana", "", "branch_id", blr)
	for _, id := range []string{mx["id"].(string), ev["id"].(string), ni["id"].(string)} {
		h.giveLogin(admin, id)
	}
	h.giveLogin(admin, hr["id"].(string), "employee", "hr_admin")
	hana := h.loginAs(a.slug, "hana@example.com")
	af := attendanceFixture{blrBranch: blr, nyBr: ny, niaID: ni["id"].(string)}
	af.general = h.expect(h.do("POST", "/api/v1/shift-types", hana, map[string]any{"name": "General", "start_time": "09:00", "end_time": "18:00",
		"grace_minutes": 15, "half_day_minutes": 300, "absent_minutes": 60, "is_default": true}), http.StatusCreated).Body["id"].(string)
	night := h.expect(h.do("POST", "/api/v1/shift-types", hana, map[string]any{"name": "Night", "start_time": "22:00", "end_time": "06:00",
		"grace_minutes": 10, "half_day_minutes": 240, "absent_minutes": 30}), http.StatusCreated)
	if night.Body["overnight"] != true {
		h.t.Fatalf("night shift not overnight: %s", night.Raw)
	}
	af.night = night.Body["id"].(string)
	h.expect(h.do("POST", "/api/v1/shift-assignments", hana, map[string]any{"employee_ids": []string{af.niaID}, "shift_type_id": af.night,
		"effective_from": "2026-03-01"}), http.StatusCreated)
	af.unpaid = h.expect(h.do("POST", "/api/v1/leave-types", hana, map[string]any{"code": "UL", "name": "Unpaid leave", "paid": false,
		"tracks_balance": false}), http.StatusCreated).Body["id"].(string)
	af.approvalFixture = approvalFixture{a: a, admin: admin, hana: hana, eveID: ev["id"].(string), maxID: mx["id"].(string), hrID: hr["id"].(string), org: f}
	return af
}

// punchAt sets the clock and checks someone in or out.
func (h *harness) punchAt(slug, email string, at time.Time, kind string, loc ...float64) resp {
	h.t.Helper()
	h.clock.Set(at)
	tok := h.loginAs(slug, email)
	body := map[string]any{"kind": kind}
	if len(loc) == 2 {
		body["latitude"], body["longitude"], body["accuracy_m"] = loc[0], loc[1], 12
	}
	return h.do("POST", "/api/v1/me/checkins", tok, body)
}

func (h *harness) runAttendance(tenantID string, at time.Time) {
	h.t.Helper()
	h.clock.Set(at)
	err := h.env.DB.InTx(context.Background(), uuid.MustParse(tenantID), func(ctx context.Context, tx pgx.Tx) error {
		_, err := h.svcs.Attendance.RunDaily(ctx, tx)
		return err
	})
	if err != nil {
		h.t.Fatal(err)
	}
}

func statuses(r resp) map[string]string {
	out := map[string]string{}
	for _, it := range r.Body["items"].([]any) {
		m := it.(map[string]any)
		out[m["date"].(string)] = m["status"].(string)
	}
	return out
}

// TestAttendanceMonth runs March 2026 for a day worker in India and a night
// worker in New York (across the US switch to daylight time on 8 March) and
// checks every computed attendance day.
func TestAttendanceMonth(t *testing.T) {
	h := newHarness(t)
	f := h.attendanceFixture("attmonth")
	slug := f.a.slug
	ist, _ := time.LoadLocation("Asia/Kolkata")
	nyc, _ := time.LoadLocation("America/New_York")
	day := func(d int) time.Time { return time.Date(2026, 3, d, 0, 0, 0, 0, time.UTC) }

	// Eve takes unpaid leave on 12 March, approved by Max.
	h.clock.Set(time.Date(2026, 3, 1, 4, 0, 0, 0, time.UTC))
	eve := h.loginAs(slug, "eve@example.com")
	lr := h.expect(h.do("POST", "/api/v1/leave-requests", eve, map[string]any{"leave_type_id": f.unpaid, "start_date": "2026-03-12", "end_date": "2026-03-12"}), http.StatusCreated)
	maxTok := h.loginAs(slug, "max@example.com")
	h.expect(h.do("POST", "/api/v1/approval-tasks/"+h.taskFor(maxTok, lr.Body["approval_id"].(string))+"/approve", maxTok, nil), http.StatusOK)

	type event struct {
		at    time.Time
		email string
		kind  string
	}
	var events []event
	evePunch := func(d, inH, inM, outH, outM int) {
		events = append(events, event{time.Date(2026, 3, d, inH, inM, 0, 0, ist), "eve@example.com", "in"})
		if outH >= 0 {
			events = append(events, event{time.Date(2026, 3, d, outH, outM, 0, 0, ist), "eve@example.com", "out"})
		}
	}
	for d := 2; d <= 31; d++ {
		wd := day(d).Weekday()
		switch {
		case d == 3:
			evePunch(d, 9, 45, 18, 30) // late
		case d == 4: // Holi
		case d == 5:
			evePunch(d, 9, 0, 12, 0) // half day
		case d == 6: // absent
		case d == 10:
			evePunch(d, 9, 0, -1, 0) // forgot to check out; regularized below
		case d == 12: // on leave
		case d == 14:
			evePunch(d, 10, 0, 13, 0) // worked a Saturday
		case wd == time.Saturday || wd == time.Sunday:
		default:
			evePunch(d, 8, 55, 18, 5)
		}
	}
	// Nia's nights: start the evening of d, finish the next morning.
	for d := 1; d <= 30; d++ {
		wd := day(d).Weekday()
		switch {
		case wd == time.Monday: // weekly off
		case d == 19:
			events = append(events, event{time.Date(2026, 3, d, 22, 25, 0, 0, nyc), "nia@example.com", "in"}, // late
				event{time.Date(2026, 3, d+1, 6, 0, 0, 0, nyc), "nia@example.com", "out"})
		case d == 20: // absent
		default:
			events = append(events, event{time.Date(2026, 3, d, 21, 58, 0, 0, nyc), "nia@example.com", "in"},
				event{time.Date(2026, 3, d+1, 6, 0, 0, 0, nyc), "nia@example.com", "out"})
		}
	}
	sort.Slice(events, func(i, j int) bool { return events[i].at.Before(events[j].at) })

	regularized := false
	for _, e := range events {
		if !regularized && e.at.After(time.Date(2026, 3, 11, 10, 0, 0, 0, ist)) {
			regularized = true
			// Eve asks to add her missing check-out on the 10th; Max approves.
			h.clock.Set(time.Date(2026, 3, 11, 10, 0, 0, 0, ist))
			eve = h.loginAs(slug, "eve@example.com")
			reg := h.expect(h.do("POST", "/api/v1/regularization-requests", eve, map[string]any{"date": "2026-03-10", "check_out_time": "18:00",
				"reason": "Forgot to check out"}), http.StatusCreated)
			maxTok = h.loginAs(slug, "max@example.com")
			task := h.taskFor(maxTok, reg.Body["approval_id"].(string))
			h.expect(h.do("POST", "/api/v1/approval-tasks/"+task+"/approve", maxTok, nil), http.StatusOK)
		}
		var r resp
		if e.email == "eve@example.com" {
			r = h.punchAt(slug, e.email, e.at, e.kind, blrLat+0.001, blrLng) // ~110 m from the office
		} else {
			r = h.punchAt(slug, e.email, e.at, e.kind)
		}
		h.expect(r, http.StatusCreated)
	}

	// At 02:00 Nia is still on the night shift that started on the 18th.
	h.clock.Set(time.Date(2026, 3, 19, 2, 0, 0, 0, nyc))
	nia := h.loginAs(slug, "nia@example.com")
	today := h.expect(h.do("GET", "/api/v1/me/checkins", nia, nil), http.StatusOK)
	if today.Body["work_date"] != "2026-03-18" || len(today.Body["checkins"].([]any)) != 2 {
		t.Fatalf("night shift today: %s", today.Raw)
	}

	// Run the job weekly (it looks back 7 days) and once after the month.
	for _, d := range []int{5, 11, 17, 23, 29} {
		h.runAttendance(f.a.tenantID, time.Date(2026, 3, d, 23, 0, 0, 0, time.UTC))
	}
	h.runAttendance(f.a.tenantID, time.Date(2026, 4, 2, 0, 0, 0, 0, time.UTC))

	eve = h.loginAs(slug, "eve@example.com")
	got := h.expect(h.do("GET", "/api/v1/me/attendance?from=2026-03-01&to=2026-03-31", eve, nil), http.StatusOK)
	want := map[string]string{}
	for d := 1; d <= 31; d++ {
		wd := day(d).Weekday()
		s := "present"
		switch {
		case d == 3:
			s = "late"
		case d == 4:
			s = "holiday"
		case d == 5:
			s = "half_day"
		case d == 6:
			s = "absent"
		case d == 12:
			s = "on_leave"
		case d == 14:
			s = "present"
		case wd == time.Saturday || wd == time.Sunday:
			s = "weekly_off"
		}
		want[fmt.Sprintf("2026-03-%02d", d)] = s
	}
	if g := statuses(got); fmt.Sprint(g) != fmt.Sprint(want) {
		t.Fatalf("Eve:\n got %v\nwant %v", g, want)
	}
	sum := got.Body["summary"].(map[string]any)
	if sum["late"] != 1.0 || sum["absent"] != 1.0 || sum["on_leave"] != 1.0 || sum["holiday"] != 1.0 || sum["half_day"] != 1.0 {
		t.Fatalf("Eve summary %v", sum)
	}
	for _, it := range got.Body["items"].([]any) {
		m := it.(map[string]any)
		if m["date"] == "2026-03-10" && (m["regularized"] != true || m["worked_minutes"] != 540.0) {
			t.Fatalf("regularized day %v", m)
		}
		if m["date"] == "2026-03-03" && m["late_minutes"] != 45.0 {
			t.Fatalf("late day %v", m)
		}
	}

	nia = h.loginAs(slug, "nia@example.com")
	got = h.expect(h.do("GET", "/api/v1/me/attendance?from=2026-03-01&to=2026-03-31", nia, nil), http.StatusOK)
	if got.Body["time_zone"] != "America/New_York" {
		t.Fatalf("time zone %v", got.Body["time_zone"])
	}
	want = map[string]string{}
	for d := 1; d <= 30; d++ {
		s := "present"
		switch {
		case day(d).Weekday() == time.Monday:
			s = "weekly_off"
		case d == 19:
			s = "late"
		case d == 20:
			s = "absent"
		}
		want[fmt.Sprintf("2026-03-%02d", d)] = s
	}
	// The night of the 31st hasn't been worked (the month ends) but its
	// window has closed by 2 April, so it is computed as absent.
	want["2026-03-31"] = "absent"
	if g := statuses(got); fmt.Sprint(g) != fmt.Sprint(want) {
		t.Fatalf("Nia:\n got %v\nwant %v", g, want)
	}
	for _, it := range got.Body["items"].([]any) {
		m := it.(map[string]any)
		// 21:58 EST to 06:00 EDT is seven hours and two minutes.
		if m["date"] == "2026-03-07" && m["worked_minutes"] != 422.0 {
			t.Fatalf("DST night %v", m)
		}
		if m["date"] == "2026-03-10" && m["worked_minutes"] != 482.0 {
			t.Fatalf("ordinary night %v", m)
		}
	}

	// Max sees both reports; HR sees everyone; Eve can't use the team view.
	maxTok = h.loginAs(slug, "max@example.com")
	team := h.expect(h.do("GET", "/api/v1/attendance?from=2026-03-01&to=2026-03-31", maxTok, nil), http.StatusOK)
	if n := len(team.Body["items"].([]any)); n != 2 {
		t.Fatalf("Max sees %d people", n)
	}
	hana := h.loginAs(slug, "hana@example.com")
	all := h.expect(h.do("GET", "/api/v1/attendance?from=2026-03-01&to=2026-03-31&limit=2", hana, nil), http.StatusOK)
	if len(all.Body["items"].([]any)) != 2 || all.Body["next_cursor"] == nil {
		t.Fatalf("HR page 1: %s", all.Raw)
	}
	rest := h.expect(h.do("GET", "/api/v1/attendance?from=2026-03-01&to=2026-03-31&limit=2&cursor="+all.Body["next_cursor"].(string), hana, nil), http.StatusOK)
	if len(rest.Body["items"].([]any)) != 2 {
		t.Fatalf("HR page 2: %s", rest.Raw)
	}
	mine := h.expect(h.do("GET", "/api/v1/attendance?from=2026-03-01&to=2026-03-31", eve, nil), http.StatusOK)
	if len(mine.Body["items"].([]any)) != 0 {
		t.Fatalf("Eve sees a team: %s", mine.Raw)
	}
}

func TestCheckinRules(t *testing.T) {
	h := newHarness(t)
	f := h.attendanceFixture("attrules")
	slug := f.a.slug
	ist, _ := time.LoadLocation("Asia/Kolkata")
	at := time.Date(2026, 3, 2, 9, 0, 0, 0, ist)

	// The Bengaluru branch has a geofence: a location is required and must be inside it.
	h.expectProblem(h.punchAt(slug, "eve@example.com", at, "in"), http.StatusUnprocessableEntity, "validation_failed")
	h.expectProblem(h.punchAt(slug, "eve@example.com", at, "in", 12.99, 77.5946), http.StatusUnprocessableEntity, "outside_geofence")
	h.expectProblem(h.punchAt(slug, "eve@example.com", at, "out", blrLat, blrLng), http.StatusConflict, "not_checked_in")
	r := h.expect(h.punchAt(slug, "eve@example.com", at, "in", blrLat, blrLng), http.StatusCreated)
	if r.Body["checked_in"] != true || r.Body["geofence"] != "required" {
		t.Fatalf("after check-in: %s", r.Raw)
	}
	h.expectProblem(h.punchAt(slug, "eve@example.com", at.Add(30*time.Second), "out", blrLat, blrLng), http.StatusConflict, "duplicate_checkin")
	h.expectProblem(h.punchAt(slug, "eve@example.com", at.Add(5*time.Minute), "in", blrLat, blrLng), http.StatusConflict, "already_checked_in")
	r = h.expect(h.punchAt(slug, "eve@example.com", at.Add(8*time.Hour), "out", blrLat, blrLng), http.StatusCreated)
	if r.Body["worked_minutes"] != 480.0 || len(r.Body["checkins"].([]any)) != 2 {
		t.Fatalf("after check-out: %s", r.Raw)
	}
	// New York has no geofence: no location needed.
	h.expect(h.punchAt(slug, "nia@example.com", time.Date(2026, 3, 2, 22, 0, 0, 0, time.UTC), "in"), http.StatusCreated)

	// Regularization rules.
	h.clock.Set(time.Date(2026, 3, 20, 10, 0, 0, 0, ist))
	eve := h.loginAs(slug, "eve@example.com")
	h.expectProblem(h.do("POST", "/api/v1/regularization-requests", eve, map[string]any{"date": "2026-03-25", "check_in_time": "09:00", "reason": "Future"}),
		http.StatusUnprocessableEntity, "validation_failed")
	h.expectProblem(h.do("POST", "/api/v1/regularization-requests", eve, map[string]any{"date": "2026-03-18", "reason": "No times"}),
		http.StatusUnprocessableEntity, "validation_failed")
	reg := h.expect(h.do("POST", "/api/v1/regularization-requests", eve, map[string]any{"date": "2026-03-18", "check_in_time": "09:00",
		"check_out_time": "18:00", "reason": "Badge reader down"}), http.StatusCreated)
	h.expectProblem(h.do("POST", "/api/v1/regularization-requests", eve, map[string]any{"date": "2026-03-18", "check_in_time": "09:10",
		"reason": "Again"}), http.StatusConflict, "request_pending")
	h.expect(h.do("POST", "/api/v1/regularization-requests/"+reg.Body["id"].(string)+"/cancel", eve, nil), http.StatusOK)

	// A night shift's check-out time earlier than its check-in is the next morning.
	nia := h.loginAs(slug, "nia@example.com")
	nreg := h.expect(h.do("POST", "/api/v1/regularization-requests", nia, map[string]any{"date": "2026-03-18", "check_in_time": "22:00",
		"check_out_time": "06:00", "reason": "Phone died"}), http.StatusCreated)
	in, _ := time.Parse(time.RFC3339, nreg.Body["check_in_at"].(string))
	out, _ := time.Parse(time.RFC3339, nreg.Body["check_out_at"].(string))
	if out.Sub(in) != 8*time.Hour {
		t.Fatalf("night regularization %v -> %v", in, out)
	}

	// Only HR manages shifts.
	hana := h.loginAs(slug, "hana@example.com")
	h.expectProblem(h.do("POST", "/api/v1/shift-types", eve, map[string]any{"name": "Mine", "start_time": "10:00", "end_time": "11:00", "half_day_minutes": 30}),
		http.StatusForbidden, "forbidden")
	h.expectProblem(h.do("DELETE", "/api/v1/shift-types/"+f.general, hana, nil), http.StatusConflict, "default_shift")
	h.expectProblem(h.do("POST", "/api/v1/shift-types", hana, map[string]any{"name": "Bad", "start_time": "10:00", "end_time": "11:00", "half_day_minutes": 120}),
		http.StatusUnprocessableEntity, "validation_failed")

	// A new roster entry ends the open one the day before.
	h.expect(h.do("POST", "/api/v1/shift-assignments", hana, map[string]any{"employee_ids": []string{f.niaID}, "shift_type_id": f.general,
		"effective_from": "2026-04-01"}), http.StatusCreated)
	list := h.expect(h.do("GET", "/api/v1/shift-assignments?employee_id="+f.niaID+"&on_or_after=2026-01-01", hana, nil), http.StatusOK)
	items := list.Body["items"].([]any)
	if len(items) != 2 || items[1].(map[string]any)["effective_to"] != "2026-03-31" {
		t.Fatalf("roster: %s", list.Raw)
	}
}

func TestAttendanceCrossTenant(t *testing.T) {
	h := newHarness(t)
	a := h.attendanceFixture("atta")
	ist, _ := time.LoadLocation("Asia/Kolkata")
	h.expect(h.punchAt(a.a.slug, "eve@example.com", time.Date(2026, 3, 2, 9, 0, 0, 0, ist), "in", blrLat, blrLng), http.StatusCreated)
	h.clock.Set(time.Date(2026, 3, 5, 10, 0, 0, 0, ist))
	eve := h.loginAs(a.a.slug, "eve@example.com")
	reg := h.expect(h.do("POST", "/api/v1/regularization-requests", eve, map[string]any{"date": "2026-03-02", "check_out_time": "18:00",
		"reason": "Forgot"}), http.StatusCreated).Body["id"].(string)
	h.runAttendance(a.a.tenantID, time.Date(2026, 3, 5, 10, 0, 0, 0, ist))

	b := h.attendanceFixture("attb")
	h.clock.Set(time.Date(2026, 3, 5, 10, 0, 0, 0, ist))
	bHana := h.loginAs(b.a.slug, "hana@example.com")
	bEve := h.loginAs(b.a.slug, "eve@example.com")

	types := h.expect(h.do("GET", "/api/v1/shift-types?include_archived=true", bHana, nil), http.StatusOK)
	for _, it := range types.Body["items"].([]any) {
		if id := it.(map[string]any)["id"]; id == a.general || id == a.night {
			t.Fatal("tenant B sees tenant A's shift type")
		}
	}
	h.expectProblem(h.do("PUT", "/api/v1/shift-types/"+a.general, bHana, map[string]any{"name": "Hijack", "start_time": "01:00", "end_time": "02:00",
		"half_day_minutes": 30}), http.StatusNotFound, "not_found")
	h.expectProblem(h.do("DELETE", "/api/v1/shift-types/"+a.night, bHana, nil), http.StatusNotFound, "not_found")
	h.expectProblem(h.do("POST", "/api/v1/shift-assignments", bHana, map[string]any{"employee_ids": []string{a.eveID}, "shift_type_id": b.general,
		"effective_from": "2026-04-01"}), http.StatusUnprocessableEntity, "validation_failed")
	h.expectProblem(h.do("POST", "/api/v1/shift-assignments", bHana, map[string]any{"employee_ids": []string{b.eveID}, "shift_type_id": a.general,
		"effective_from": "2026-04-01"}), http.StatusUnprocessableEntity, "validation_failed")
	list := h.expect(h.do("GET", "/api/v1/shift-assignments?on_or_after=2026-01-01&employee_id="+a.niaID, bHana, nil), http.StatusOK)
	if len(list.Body["items"].([]any)) != 0 {
		t.Fatal("tenant B lists tenant A's assignments")
	}
	att := h.expect(h.do("GET", "/api/v1/attendance?from=2026-03-01&to=2026-03-31&employee_id="+a.eveID, bHana, nil), http.StatusOK)
	if len(att.Body["items"].([]any)) != 0 {
		t.Fatal("tenant B sees tenant A's attendance")
	}
	h.expectProblem(h.do("GET", "/api/v1/regularization-requests/"+reg, bHana, nil), http.StatusNotFound, "not_found")
	h.expectProblem(h.do("POST", "/api/v1/regularization-requests/"+reg+"/cancel", bHana, nil), http.StatusNotFound, "not_found")
	regs := h.expect(h.do("GET", "/api/v1/regularization-requests?scope=team", bHana, nil), http.StatusOK)
	if len(regs.Body["items"].([]any)) != 0 {
		t.Fatal("tenant B lists tenant A's corrections")
	}
	today := h.expect(h.do("GET", "/api/v1/me/checkins", bEve, nil), http.StatusOK)
	if len(today.Body["checkins"].([]any)) != 0 {
		t.Fatal("tenant B's Eve sees tenant A's check-ins")
	}
	mine := h.expect(h.do("GET", "/api/v1/me/attendance?from=2026-03-01&to=2026-03-31", bEve, nil), http.StatusOK)
	if len(mine.Body["items"].([]any)) != 0 {
		t.Fatal("tenant B's Eve sees tenant A's days")
	}

	// And at the database level: B's transaction can't see A's rows.
	err := h.env.DB.InTx(context.Background(), uuid.MustParse(b.a.tenantID), func(ctx context.Context, tx pgx.Tx) error {
		for _, table := range []string{"shift_types", "shift_assignments", "checkins", "attendance_days", "regularization_requests"} {
			var n int
			if err := tx.QueryRow(ctx, "SELECT count(*) FROM "+table+" WHERE tenant_id = $1", a.a.tenantID).Scan(&n); err != nil {
				return err
			}
			if n != 0 {
				return fmt.Errorf("%s: tenant B sees %d of tenant A's rows", table, n)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
