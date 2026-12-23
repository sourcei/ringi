package app_test

import (
	"net/http"
	"testing"
	"time"
)

// TestAttendanceDayDetail: Eve checks in and out twice on 10 March (lunch in
// between). HR, her manager and Eve herself see every check-in; a colleague
// and another organisation do not.
func TestAttendanceDayDetail(t *testing.T) {
	h := newHarness(t)
	f := h.attendanceFixture("attday")
	slug := f.a.slug
	ist, _ := time.LoadLocation("Asia/Kolkata")
	at := func(hh, mm int) time.Time { return time.Date(2026, 3, 10, hh, mm, 0, 0, ist) }

	h.expect(h.punchAt(slug, "eve@example.com", at(9, 2), "in", blrLat, blrLng), http.StatusCreated)
	h.expect(h.punchAt(slug, "eve@example.com", at(13, 0), "out", blrLat, blrLng), http.StatusCreated)
	h.expect(h.punchAt(slug, "eve@example.com", at(14, 0), "in", blrLat, blrLng), http.StatusCreated)
	h.expect(h.punchAt(slug, "eve@example.com", at(18, 10), "out", blrLat, blrLng), http.StatusCreated)
	h.runAttendance(f.a.tenantID, time.Date(2026, 3, 11, 10, 0, 0, 0, ist))

	// A correction request for the 11th, when she forgot to check in at all.
	h.clock.Set(time.Date(2026, 3, 12, 10, 0, 0, 0, ist))
	eve := h.loginAs(slug, "eve@example.com")
	h.expect(h.do("POST", "/api/v1/regularization-requests", eve, map[string]any{"date": "2026-03-11", "check_in_time": "09:00",
		"check_out_time": "18:00", "reason": "Phone was flat"}), http.StatusCreated)

	path := "/api/v1/employees/" + f.eveID + "/attendance/2026-03-10"
	for _, who := range []string{"hana@example.com", "max@example.com", "eve@example.com"} {
		tok := h.loginAs(slug, who)
		r := h.expect(h.do("GET", path, tok, nil), http.StatusOK)
		if name, _ := r.Body["employee_name"].(string); name == "" {
			t.Fatalf("%s: no employee name: %s", who, r.Raw)
		}
		if r.Body["time_zone"] != "Asia/Kolkata" {
			t.Fatalf("%s: time zone %v", who, r.Body["time_zone"])
		}
		cs := r.Body["checkins"].([]any)
		if len(cs) != 4 {
			t.Fatalf("%s: %d check-ins, want 4: %s", who, len(cs), r.Raw)
		}
		for i, kind := range []string{"in", "out", "in", "out"} {
			c := cs[i].(map[string]any)
			if c["kind"] != kind || c["within_geofence"] != true {
				t.Fatalf("%s: check-in %d = %v", who, i, c)
			}
			if _, leaked := c["latitude"]; leaked {
				t.Fatalf("%s: location leaked: %v", who, c)
			}
		}
		day := r.Body["day"].(map[string]any)
		// 09:02 to 13:00 plus 14:00 to 18:10; lunch is not work.
		if day["worked_minutes"] != 488.0 || day["status"] != "present" {
			t.Fatalf("%s: day %v", who, day)
		}
		if r.Body["shift"].(map[string]any)["name"] != "General" {
			t.Fatalf("%s: shift %v", who, r.Body["shift"])
		}
		if len(r.Body["corrections"].([]any)) != 0 {
			t.Fatalf("%s: corrections on the 10th: %s", who, r.Raw)
		}
	}

	hana := h.loginAs(slug, "hana@example.com")
	r := h.expect(h.do("GET", "/api/v1/employees/"+f.eveID+"/attendance/2026-03-11", hana, nil), http.StatusOK)
	if len(r.Body["checkins"].([]any)) != 0 || len(r.Body["corrections"].([]any)) != 1 {
		t.Fatalf("11th: %s", r.Raw)
	}

	// Nia is Eve's colleague, not her manager.
	nia := h.loginAs(slug, "nia@example.com")
	h.expectProblem(h.do("GET", path, nia, nil), http.StatusNotFound, "not_found")
}

func TestAttendanceDayDetailCrossTenant(t *testing.T) {
	h := newHarness(t)
	f := h.attendanceFixture("attdaya")
	// Register the other organisation at the fixture's date, before moving the
	// clock on, so its invitation doesn't sort ahead of other tests' ones.
	b := h.register("attdayb")
	ist, _ := time.LoadLocation("Asia/Kolkata")
	h.expect(h.punchAt(f.a.slug, "eve@example.com", time.Date(2026, 3, 10, 9, 0, 0, 0, ist), "in", blrLat, blrLng), http.StatusCreated)

	tokB, _ := h.login(b) // tenant admin of another organisation: sees everyone there, no one here
	h.expectProblem(h.do("GET", "/api/v1/employees/"+f.eveID+"/attendance/2026-03-10", tokB, nil), http.StatusNotFound, "not_found")
}
