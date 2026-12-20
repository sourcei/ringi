package attendance

import (
	"time"

	"github.com/google/uuid"

	"github.com/sourcei/ringi/backend/internal/platform/civil"
)

// Shift is a shift type as the attendance rules see it. Times are minutes
// after local midnight.
type Shift struct {
	ID      uuid.UUID
	Name    string
	Start   int
	End     int
	Grace   int
	HalfDay int // fewer worked minutes than this is a half day
	Absent  int // fewer worked minutes than this is absent
}

// Overnight reports whether the shift ends on the next day.
func (s Shift) Overnight() bool { return s.End <= s.Start }

// Minutes is the shift's length.
func (s Shift) Minutes() int {
	if s.Overnight() {
		return s.End + 24*60 - s.Start
	}
	return s.End - s.Start
}

// Bounds returns when the shift for date d starts and ends. Wall-clock
// times are resolved in loc, so DST changes move the instants correctly.
func (s Shift) Bounds(d civil.Date, loc *time.Location) (start, end time.Time) {
	start = at(d, s.Start, loc)
	if s.Overnight() {
		end = at(d.AddDays(1), s.End, loc)
	} else {
		end = at(d, s.End, loc)
	}
	return start, end
}

func at(d civil.Date, minute int, loc *time.Location) time.Time {
	return time.Date(d.Year, d.Month, d.Day, minute/60, minute%60, 0, 0, loc)
}

// Window returns the span of instants whose check-ins count towards date d:
// from halfway between the previous shift's end and this one's start, to
// halfway between this shift's end and the next one's start. Consecutive
// windows touch, so every check-in belongs to exactly one date, and a night
// shift's early-morning check-out counts towards the day it started.
// prev and next default to cur when nil (no roster change).
func Window(d civil.Date, loc *time.Location, prev, cur, next *Shift) (from, to time.Time) {
	if prev == nil {
		prev = cur
	}
	if next == nil {
		next = cur
	}
	_, prevEnd := prev.Bounds(d.AddDays(-1), loc)
	start, end := cur.Bounds(d, loc)
	nextStart, _ := next.Bounds(d.AddDays(1), loc)
	return midpoint(prevEnd, start), midpoint(end, nextStart)
}

func midpoint(a, b time.Time) time.Time { return a.Add(b.Sub(a) / 2) }

// Punch is a check-in or check-out.
type Punch struct {
	At  time.Time
	In  bool
	Reg bool // added by an approved regularization
}

// LeaveOn describes approved leave on a date.
type LeaveOn int

// Leave cases.
const (
	NoLeave LeaveOn = iota
	FullLeave
	MorningOff   // the first half of the day is leave
	AfternoonOff // the second half of the day is leave
)

// DayInput is everything needed to decide one person's day.
type DayInput struct {
	Date        civil.Date
	Loc         *time.Location
	Prev, Next  *Shift // neighbouring days' shifts; nil means same as Shift
	Shift       Shift
	Punches     []Punch // sorted by time; may include other days'
	HolidayName string  // non-empty on a (non-optional) holiday
	WeeklyOff   bool
	Leave       LeaveOn
}

// Statuses.
const (
	StatusPresent   = "present"
	StatusLate      = "late"
	StatusHalfDay   = "half_day"
	StatusAbsent    = "absent"
	StatusOnLeave   = "on_leave"
	StatusHoliday   = "holiday"
	StatusWeeklyOff = "weekly_off"
)

// DayResult is a computed attendance day.
type DayResult struct {
	Status        string
	FirstIn       *time.Time
	LastOut       *time.Time
	WorkedMinutes int
	LateMinutes   int
	HalfDayLeave  bool
	Regularized   bool
}

// Worked pairs each check-in with the next check-out and sums the time.
// Extra check-ins before a check-out are ignored, and a check-in with no
// check-out counts nothing (the person should regularize it).
func Worked(ps []Punch) (minutes int, firstIn, lastOut *time.Time) {
	var open *time.Time
	var total time.Duration
	for i := range ps {
		p := ps[i]
		if p.In {
			if firstIn == nil {
				firstIn = &ps[i].At
			}
			if open == nil {
				open = &ps[i].At
			}
			continue
		}
		lastOut = &ps[i].At
		if open != nil {
			total += p.At.Sub(*open)
			open = nil
		}
	}
	return int(total / time.Minute), firstIn, lastOut
}

// ComputeDay decides the attendance status for one person and date.
//
// Rules, in order:
//   - Full-day leave is on_leave.
//   - A holiday or weekly off with no work is holiday or weekly_off; working
//     on one counts as present (never late).
//   - With half-day leave, any work of at least the absent threshold is
//     present (half_day_leave is set); no work is half_day.
//   - Otherwise no check-ins, or fewer minutes than the absent threshold, is
//     absent; fewer than the half-day threshold is half_day; arriving after
//     start + grace is late; else present.
func ComputeDay(in DayInput) DayResult {
	from, to := Window(in.Date, in.Loc, in.Prev, &in.Shift, in.Next)
	var ps []Punch
	reg := false
	for _, p := range in.Punches {
		if !p.At.Before(from) && p.At.Before(to) {
			ps = append(ps, p)
			reg = reg || p.Reg
		}
	}
	worked, firstIn, lastOut := Worked(ps)
	r := DayResult{FirstIn: firstIn, LastOut: lastOut, WorkedMinutes: worked, Regularized: reg}
	start, _ := in.Shift.Bounds(in.Date, in.Loc)
	offDay := in.HolidayName != "" || in.WeeklyOff
	if firstIn != nil && in.Leave != MorningOff && !offDay {
		if late := int(firstIn.Sub(start) / time.Minute); late > in.Shift.Grace {
			r.LateMinutes = late
		}
	}
	switch {
	case in.Leave == FullLeave:
		r.Status = StatusOnLeave
	case (in.HolidayName != "" || in.WeeklyOff) && firstIn == nil:
		if in.HolidayName != "" {
			r.Status = StatusHoliday
		} else {
			r.Status = StatusWeeklyOff
		}
	case in.HolidayName != "" || in.WeeklyOff:
		r.Status = StatusPresent
	case in.Leave != NoLeave:
		r.HalfDayLeave = true
		if firstIn != nil && worked >= in.Shift.Absent {
			r.Status = StatusPresent
		} else {
			r.Status = StatusHalfDay
		}
	case firstIn == nil || worked < in.Shift.Absent:
		r.Status = StatusAbsent
	case worked < in.Shift.HalfDay:
		r.Status = StatusHalfDay
	case r.LateMinutes > 0:
		r.Status = StatusLate
	default:
		r.Status = StatusPresent
	}
	return r
}

// WorkDateAt returns the shift date that a check-in at t counts towards:
// the day before t's local date if t falls in that day's window (a night
// shift still running), otherwise t's local date.
func WorkDateAt(t time.Time, loc *time.Location, shiftOn func(civil.Date) *Shift) civil.Date {
	d := civil.In(t, loc)
	for _, cand := range []civil.Date{d.AddDays(-1), d, d.AddDays(1)} {
		cur := shiftOn(cand)
		if cur == nil {
			continue
		}
		from, to := Window(cand, loc, shiftOn(cand.AddDays(-1)), cur, shiftOn(cand.AddDays(1)))
		if !t.Before(from) && t.Before(to) {
			return cand
		}
	}
	return d
}
