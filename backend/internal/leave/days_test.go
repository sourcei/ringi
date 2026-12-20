package leave

import (
	"testing"
	"time"

	"github.com/sourcei/ringi/backend/internal/platform/civil"
)

func TestCountSkipsWeekendsAndHolidays(t *testing.T) {
	cal := Calendar{WeeklyOff: DefaultWeeklyOff, Holidays: map[civil.Date]string{civil.MustParse("2026-03-04"): "Holi"}}
	// Mon 2 March to Mon 9 March 2026: 6 working days, minus Holi = 5.
	total, days := cal.Count(Span{Start: civil.MustParse("2026-03-02"), End: civil.MustParse("2026-03-09")})
	if total != 500 || len(days) != 8 {
		t.Fatalf("total %d, %d days", total, len(days))
	}
	if days[2].Kind != Holiday || days[2].HolidayName != "Holi" || days[5].Kind != WeeklyOff {
		t.Fatalf("kinds: %+v", days)
	}
	// Half days at both ends.
	total, _ = cal.Count(Span{Start: civil.MustParse("2026-03-02"), End: civil.MustParse("2026-03-03"), StartHalf: true, EndHalf: true})
	if total != 100 {
		t.Fatalf("half days: %d", total)
	}
	// A half day on a weekend costs nothing.
	total, _ = cal.Count(Span{Start: civil.MustParse("2026-03-07"), End: civil.MustParse("2026-03-07"), StartHalf: true})
	if total != 0 {
		t.Fatalf("weekend half: %d", total)
	}
	// UAE-style Friday off.
	uae := Calendar{WeeklyOff: []int{5, 6}}
	if total, _ := uae.Count(Span{Start: civil.MustParse("2026-03-06"), End: civil.MustParse("2026-03-08")}); total != 100 {
		t.Fatalf("uae: %d", total)
	}
}

func TestAccrualMaths(t *testing.T) {
	var sum int64
	for m := time.January; m <= time.December; m++ {
		sum += MonthlyShare(2100, m) // 21 days a year
	}
	if sum != 2100 || MonthlyShare(2100, time.January) != 175 {
		t.Fatalf("monthly shares sum to %d", sum)
	}
	if got := Prorate(1800, 184, 365); got != 900 { // half a year of 18 days
		t.Fatalf("prorate %d", got)
	}
	if got := Prorate(1200, 10, 31); got != 400 { // 3.87 rounds to 4
		t.Fatalf("prorate month %d", got)
	}
	if RoundHalf(124) != 100 || RoundHalf(125) != 150 || FromDays(1.5) != 150 || ToDays(175) != 1.75 {
		t.Fatal("rounding")
	}
	if DaysInYear(2028) != 366 || DaysInYear(2026) != 365 {
		t.Fatal("days in year")
	}
}
