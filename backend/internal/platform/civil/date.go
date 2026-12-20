// Package civil provides a calendar date without time or zone (rule 6: policy
// and HR dates are dates, not instants). It scans from and encodes to
// PostgreSQL date columns via pgx.
package civil

import (
	"fmt"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	openapi_types "github.com/oapi-codegen/runtime/types"
)

// Date is a calendar date.
type Date struct {
	Year  int
	Month time.Month
	Day   int
}

// Of returns the date of t in t's location.
func Of(t time.Time) Date {
	y, m, d := t.Date()
	return Date{y, m, d}
}

// In returns the date of instant t in time zone loc.
func In(t time.Time, loc *time.Location) Date { return Of(t.In(loc)) }

// New returns a date, normalising out-of-range values (Jan 32 → Feb 1).
func New(y int, m time.Month, d int) Date { return Of(time.Date(y, m, d, 0, 0, 0, 0, time.UTC)) }

// Parse parses YYYY-MM-DD.
func Parse(s string) (Date, error) {
	t, err := time.Parse(time.DateOnly, s)
	if err != nil {
		return Date{}, fmt.Errorf("civil: invalid date %q", s)
	}
	return Of(t), nil
}

// MustParse is Parse that panics; for tests and constants.
func MustParse(s string) Date {
	d, err := Parse(s)
	if err != nil {
		panic(err)
	}
	return d
}

// IsZero reports whether d is the zero date.
func (d Date) IsZero() bool { return d == Date{} }

// Time returns midnight UTC on d.
func (d Date) Time() time.Time { return time.Date(d.Year, d.Month, d.Day, 0, 0, 0, 0, time.UTC) }

// StartIn returns the instant d begins in loc.
func (d Date) StartIn(loc *time.Location) time.Time {
	return time.Date(d.Year, d.Month, d.Day, 0, 0, 0, 0, loc)
}

// String formats as YYYY-MM-DD.
func (d Date) String() string { return fmt.Sprintf("%04d-%02d-%02d", d.Year, d.Month, d.Day) }

// AddDays returns d plus n days.
func (d Date) AddDays(n int) Date { return New(d.Year, d.Month, d.Day+n) }

// AddMonths returns d plus n months, clamping to the month's last day.
func (d Date) AddMonths(n int) Date {
	first := New(d.Year, d.Month+time.Month(n), 1)
	last := first.AddDays(DaysIn(first.Year, first.Month) - 1)
	if d.Day > last.Day {
		return last
	}
	return Date{first.Year, first.Month, d.Day}
}

// DaysIn returns the number of days in a month.
func DaysIn(y int, m time.Month) int { return time.Date(y, m+1, 0, 0, 0, 0, 0, time.UTC).Day() }

// Weekday returns the day of the week.
func (d Date) Weekday() time.Weekday { return d.Time().Weekday() }

// ISOWeekday returns 1 (Monday) … 7 (Sunday).
func (d Date) ISOWeekday() int {
	w := int(d.Weekday())
	if w == 0 {
		return 7
	}
	return w
}

// Before reports whether d is before o.
func (d Date) Before(o Date) bool { return d.Time().Before(o.Time()) }

// After reports whether d is after o.
func (d Date) After(o Date) bool { return d.Time().After(o.Time()) }

// DaysUntil returns the number of days from d to o (negative if o is earlier).
func (d Date) DaysUntil(o Date) int { return int(o.Time().Sub(d.Time()).Hours() / 24) }

// Max returns the later date.
func Max(a, b Date) Date {
	if a.After(b) {
		return a
	}
	return b
}

// Min returns the earlier date.
func Min(a, b Date) Date {
	if a.Before(b) {
		return a
	}
	return b
}

// ScanDate implements pgtype.DateScanner.
func (d *Date) ScanDate(v pgtype.Date) error {
	if !v.Valid {
		*d = Date{}
		return nil
	}
	*d = Of(v.Time)
	return nil
}

// DateValue implements pgtype.DateValuer.
func (d Date) DateValue() (pgtype.Date, error) {
	return pgtype.Date{Time: d.Time(), Valid: true}, nil
}

// API converts to the OpenAPI date type.
func (d Date) API() openapi_types.Date { return openapi_types.Date{Time: d.Time()} }

// APIPtr converts a nullable date.
func APIPtr(d *Date) *openapi_types.Date {
	if d == nil {
		return nil
	}
	v := d.API()
	return &v
}

// FromAPI converts from the OpenAPI date type.
func FromAPI(d openapi_types.Date) Date { return Of(d.Time) }

// FromAPIPtr converts a nullable API date.
func FromAPIPtr(d *openapi_types.Date) *Date {
	if d == nil {
		return nil
	}
	v := FromAPI(*d)
	return &v
}
