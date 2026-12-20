package civil

import (
	"testing"
	"time"
)

func TestDateArithmetic(t *testing.T) {
	d := MustParse("2026-01-31")
	if got := d.AddMonths(1).String(); got != "2026-02-28" {
		t.Fatalf("AddMonths clamp = %s", got)
	}
	if got := MustParse("2028-02-28").AddDays(1).String(); got != "2028-02-29" {
		t.Fatalf("leap day = %s", got)
	}
	if MustParse("2026-12-14").ISOWeekday() != 1 || MustParse("2026-12-20").ISOWeekday() != 7 {
		t.Fatal("ISOWeekday")
	}
	if MustParse("2026-01-01").DaysUntil(MustParse("2026-03-01")) != 59 {
		t.Fatal("DaysUntil")
	}
	// 22:30 UTC on the 16th is already the 17th in Dubai.
	inst := time.Date(2026, 12, 16, 22, 30, 0, 0, time.UTC)
	dubai, _ := time.LoadLocation("Asia/Dubai")
	if In(inst, dubai).String() != "2026-12-17" {
		t.Fatal("In")
	}
	if _, err := Parse("2026-02-30"); err == nil {
		t.Fatal("invalid date parsed")
	}
}
