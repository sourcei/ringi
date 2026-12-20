package attendance

import (
	"testing"
	"time"

	"github.com/sourcei/ringi/backend/internal/platform/civil"
)

var (
	dayShift   = Shift{Name: "Day", Start: 9 * 60, End: 18 * 60, Grace: 15, HalfDay: 300, Absent: 60}
	nightShift = Shift{Name: "Night", Start: 22 * 60, End: 6 * 60, Grace: 10, HalfDay: 240, Absent: 30}
)

func loc(t *testing.T, name string) *time.Location {
	t.Helper()
	l, err := time.LoadLocation(name)
	if err != nil {
		t.Fatal(err)
	}
	return l
}

func punch(l *time.Location, s string, in bool) Punch {
	t, err := time.ParseInLocation("2006-01-02 15:04", s, l)
	if err != nil {
		panic(err)
	}
	return Punch{At: t, In: in}
}

func TestShiftBasics(t *testing.T) {
	if dayShift.Overnight() || dayShift.Minutes() != 540 {
		t.Fatal("day shift")
	}
	if !nightShift.Overnight() || nightShift.Minutes() != 480 {
		t.Fatal("night shift")
	}
	ist := loc(t, "Asia/Kolkata")
	from, to := Window(civil.MustParse("2026-03-10"), ist, nil, &nightShift, nil)
	// 06:00 -> 22:00 gap of 16h is split: window 14:00 on the 10th to 14:00 on the 11th.
	if got := from.In(ist).Format("01-02 15:04"); got != "03-10 14:00" {
		t.Fatalf("from %s", got)
	}
	if got := to.In(ist).Format("01-02 15:04"); got != "03-11 14:00" {
		t.Fatalf("to %s", got)
	}
}

func TestComputeDay(t *testing.T) {
	ist := loc(t, "Asia/Kolkata")
	d := civil.MustParse("2026-03-10")
	cases := []struct {
		name    string
		in      DayInput
		status  string
		worked  int
		late    int
		halfLvl bool
	}{
		{"present", DayInput{Punches: []Punch{punch(ist, "2026-03-10 09:05", true), punch(ist, "2026-03-10 18:00", false)}}, StatusPresent, 535, 0, false},
		{"late", DayInput{Punches: []Punch{punch(ist, "2026-03-10 09:40", true), punch(ist, "2026-03-10 18:30", false)}}, StatusLate, 530, 40, false},
		{"half day beats late", DayInput{Punches: []Punch{punch(ist, "2026-03-10 13:00", true), punch(ist, "2026-03-10 17:00", false)}}, StatusHalfDay, 240, 240, false},
		{"too short is absent", DayInput{Punches: []Punch{punch(ist, "2026-03-10 09:00", true), punch(ist, "2026-03-10 09:30", false)}}, StatusAbsent, 30, 0, false},
		{"no check-out counts nothing", DayInput{Punches: []Punch{punch(ist, "2026-03-10 09:00", true)}}, StatusAbsent, 0, 0, false},
		{"breaks are not work", DayInput{Punches: []Punch{
			punch(ist, "2026-03-10 09:00", true), punch(ist, "2026-03-10 13:00", false),
			punch(ist, "2026-03-10 14:00", true), punch(ist, "2026-03-10 14:05", true), punch(ist, "2026-03-10 18:00", false),
		}}, StatusPresent, 480, 0, false},
		{"no punches", DayInput{}, StatusAbsent, 0, 0, false},
		{"other days' punches ignored", DayInput{Punches: []Punch{punch(ist, "2026-03-09 09:00", true), punch(ist, "2026-03-09 18:00", false)}}, StatusAbsent, 0, 0, false},
		{"holiday", DayInput{HolidayName: "Holi"}, StatusHoliday, 0, 0, false},
		{"weekly off", DayInput{WeeklyOff: true}, StatusWeeklyOff, 0, 0, false},
		{"worked on a weekly off", DayInput{WeeklyOff: true, Punches: []Punch{punch(ist, "2026-03-10 10:00", true), punch(ist, "2026-03-10 12:00", false)}}, StatusPresent, 120, 0, false},
		{"leave", DayInput{Leave: FullLeave, Punches: []Punch{punch(ist, "2026-03-10 09:00", true)}}, StatusOnLeave, 0, 0, false},
		{"morning off then worked", DayInput{Leave: MorningOff, Punches: []Punch{punch(ist, "2026-03-10 13:30", true), punch(ist, "2026-03-10 18:00", false)}}, StatusPresent, 270, 0, true},
		{"afternoon off, no work", DayInput{Leave: AfternoonOff}, StatusHalfDay, 0, 0, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			c.in.Date, c.in.Loc, c.in.Shift = d, ist, dayShift
			r := ComputeDay(c.in)
			if r.Status != c.status || r.WorkedMinutes != c.worked || r.LateMinutes != c.late || r.HalfDayLeave != c.halfLvl {
				t.Fatalf("got %+v", r)
			}
		})
	}
}

func TestNightShiftAcrossMidnight(t *testing.T) {
	ist := loc(t, "Asia/Kolkata")
	ps := []Punch{
		punch(ist, "2026-03-10 21:55", true), punch(ist, "2026-03-11 06:02", false), // shift of the 10th
		punch(ist, "2026-03-11 22:20", true), punch(ist, "2026-03-12 05:00", false), // shift of the 11th, late
	}
	r := ComputeDay(DayInput{Date: civil.MustParse("2026-03-10"), Loc: ist, Shift: nightShift, Punches: ps})
	if r.Status != StatusPresent || r.WorkedMinutes != 487 {
		t.Fatalf("10th: %+v", r)
	}
	r = ComputeDay(DayInput{Date: civil.MustParse("2026-03-11"), Loc: ist, Shift: nightShift, Punches: ps})
	if r.Status != StatusLate || r.WorkedMinutes != 400 || r.LateMinutes != 20 {
		t.Fatalf("11th: %+v", r)
	}
	shiftOn := func(civil.Date) *Shift { return &nightShift }
	if got := WorkDateAt(ps[1].At, ist, shiftOn); got != civil.MustParse("2026-03-10") {
		t.Fatalf("check-out at 06:02 belongs to %s", got)
	}
	if got := WorkDateAt(ps[2].At, ist, shiftOn); got != civil.MustParse("2026-03-11") {
		t.Fatalf("check-in at 22:20 belongs to %s", got)
	}
}

func TestNightShiftOverDSTChange(t *testing.T) {
	ny := loc(t, "America/New_York")
	// Clocks go forward at 02:00 on 2026-03-08: the night of the 7th is an hour shorter.
	ps := []Punch{punch(ny, "2026-03-07 22:00", true), punch(ny, "2026-03-08 06:00", false)}
	r := ComputeDay(DayInput{Date: civil.MustParse("2026-03-07"), Loc: ny, Shift: nightShift, Punches: ps})
	if r.WorkedMinutes != 420 || r.Status != StatusPresent {
		t.Fatalf("%+v", r)
	}
}

func TestRosterChangeWindows(t *testing.T) {
	ist := loc(t, "Asia/Kolkata")
	// Day shift on the 10th, night shift from the 11th: the boundary is
	// halfway between 18:00 on the 10th and 22:00 on the 11th.
	_, to := Window(civil.MustParse("2026-03-10"), ist, nil, &dayShift, &nightShift)
	from, _ := Window(civil.MustParse("2026-03-11"), ist, &dayShift, &nightShift, nil)
	if !to.Equal(from) || to.In(ist).Format("01-02 15:04") != "03-11 08:00" {
		t.Fatalf("boundary %s / %s", to.In(ist), from.In(ist))
	}
}
