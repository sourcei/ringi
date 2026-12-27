package timesheet

import "testing"

func TestWarning(t *testing.T) {
	day := func(status string, worked int) *AttendanceDay {
		return &AttendanceDay{Status: status, WorkedMinutes: worked}
	}
	cases := []struct {
		name   string
		logged int
		day    *AttendanceDay
		want   string
	}{
		{"no attendance row", 480, nil, ""},
		{"matches", 480, day("present", 480), ""},
		{"within margin", 510, day("present", 480), ""},
		{"over margin", 511, day("present", 480), WarnOverAttended},
		{"late but nothing logged", 0, day("late", 400), WarnNothingLogged},
		{"half day", 240, day("half_day", 240), ""},
		{"on leave", 60, day("on_leave", 0), WarnOnLeave},
		{"holiday", 60, day("holiday", 0), WarnOnHoliday},
		{"weekly off", 60, day("weekly_off", 0), WarnOnWeeklyOff},
		{"absent", 60, day("absent", 0), WarnWhenAbsent},
		{"weekend, nothing logged", 0, day("weekly_off", 0), ""},
	}
	for _, c := range cases {
		got := ""
		if w := warning(c.logged, c.day); w != nil {
			got = *w
		}
		if got != c.want {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}
}
