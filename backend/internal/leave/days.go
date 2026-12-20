// Package leave implements leave types, policies, the leave ledger, accruals
// and leave requests. Approvals go through the shared workflow engine.
//
// Amounts are int64 hundredths of a day ("centidays"): 100 is a full day and
// 50 a half day, so half days and pro-rata accruals add up exactly.
package leave

import (
	"math"
	"slices"
	"time"

	"github.com/sourcei/ringi/backend/internal/platform/civil"
)

// FullDay and HalfDay in hundredths of a day.
const (
	FullDay int64 = 100
	HalfDay int64 = 50
)

// ToDays converts hundredths to a day count for the API.
func ToDays(c int64) float64 { return float64(c) / 100 }

// FromDays converts an API day count to hundredths, rounding to the nearest.
func FromDays(d float64) int64 { return int64(math.Round(d * 100)) }

// DayKind classifies a calendar day.
type DayKind string

// Day kinds.
const (
	Working   DayKind = "working"
	WeeklyOff DayKind = "weekly_off"
	Holiday   DayKind = "holiday"
)

// Day is one date of a leave request and what it costs.
type Day struct {
	Date        civil.Date
	Amount      int64
	Kind        DayKind
	HolidayName string
}

// Calendar is what decides whether a date is worked.
type Calendar struct {
	WeeklyOff []int                 // ISO weekdays
	Holidays  map[civil.Date]string // non-optional holidays only
}

// DefaultWeeklyOff is Saturday and Sunday.
var DefaultWeeklyOff = []int{6, 7}

// Span is a requested period with optional half days at either end.
type Span struct {
	Start, End         civil.Date
	StartHalf, EndHalf bool
}

// Count returns the per-day cost of a span. Weekly offs and holidays cost
// nothing; half days cost half on the first or last day.
func (c Calendar) Count(s Span) (total int64, days []Day) {
	for d := s.Start; !d.After(s.End); d = d.AddDays(1) {
		day := Day{Date: d, Kind: Working, Amount: FullDay}
		if name, ok := c.Holidays[d]; ok {
			day.Kind, day.Amount, day.HolidayName = Holiday, 0, name
		} else if slices.Contains(c.WeeklyOff, d.ISOWeekday()) {
			day.Kind, day.Amount = WeeklyOff, 0
		}
		if day.Amount > 0 && ((d == s.Start && s.StartHalf) || (d == s.End && s.EndHalf)) {
			day.Amount = HalfDay
		}
		total += day.Amount
		days = append(days, day)
	}
	return total, days
}

// MonthlyShare is month m's (1–12) share of an annual amount, spreading the
// remainder so twelve months add up to exactly the annual amount.
func MonthlyShare(annual int64, m time.Month) int64 {
	return annual*int64(m)/12 - annual*int64(m-1)/12
}

// RoundHalf rounds hundredths to the nearest half day.
func RoundHalf(c int64) int64 {
	return int64(math.Round(float64(c)/float64(HalfDay))) * HalfDay
}

// Prorate scales an amount by days/of, rounded to the nearest half day.
func Prorate(amount int64, days, of int) int64 {
	if of <= 0 || days >= of {
		return amount
	}
	if days <= 0 {
		return 0
	}
	return RoundHalf(amount * int64(days) / int64(of))
}

// DaysInYear returns 365 or 366.
func DaysInYear(y int) int {
	return civil.New(y, time.January, 1).DaysUntil(civil.New(y+1, time.January, 1))
}
