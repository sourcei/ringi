package org

import (
	"testing"

	"github.com/google/uuid"

	"github.com/sourcei/ringi/backend/internal/org/store"
	"github.com/sourcei/ringi/backend/internal/platform/civil"
)

func d(s string) civil.Date { return civil.MustParse(s) }

func TestOccurrences(t *testing.T) {
	yearly := store.Holiday{Date: d("2025-01-26"), Recurring: true}
	got := occurrences(yearly, d("2024-01-01"), d("2027-12-31"))
	if len(got) != 3 || got[0] != d("2025-01-26") || got[2] != d("2027-01-26") {
		t.Fatalf("yearly from 2025: %v", got)
	}
	if got := occurrences(yearly, d("2026-02-01"), d("2026-12-31")); len(got) != 0 {
		t.Fatalf("outside the range: %v", got)
	}
	leap := store.Holiday{Date: d("2024-02-29"), Recurring: true}
	if got := occurrences(leap, d("2024-01-01"), d("2028-12-31")); len(got) != 2 || got[1] != d("2028-02-29") {
		t.Fatalf("29 February only in leap years: %v", got)
	}
	once := store.Holiday{Date: d("2026-08-15")}
	if got := occurrences(once, d("2027-01-01"), d("2027-12-31")); len(got) != 0 {
		t.Fatalf("one-off in another year: %v", got)
	}
}

func TestHolidaysInRegionsAndPrecedence(t *testing.T) {
	mh := "  maharashtra "
	rows := []store.Holiday{
		{ID: uuid.New(), Date: d("2020-05-01"), Name: "Labour Day", Recurring: true},
		{ID: uuid.New(), Date: d("2026-05-01"), Name: "Maharashtra Day", Regions: []string{"Maharashtra"}},
		{ID: uuid.New(), Date: d("2026-03-19"), Name: "Gudi Padwa", Regions: []string{"Goa", "Maharashtra"}, Optional: true},
	}
	got := holidaysIn(rows, &mh, d("2026-01-01"), d("2026-12-31"))
	if len(got) != 2 || got[0].Name != "Gudi Padwa" || !got[0].Optional || got[1].Name != "Maharashtra Day" {
		t.Fatalf("Maharashtra branch: %+v", got)
	}
	ka := "Karnataka"
	got = holidaysIn(rows, &ka, d("2026-01-01"), d("2026-12-31"))
	if len(got) != 1 || got[0].Name != "Labour Day" {
		t.Fatalf("Karnataka branch: %+v", got)
	}
	if got := holidaysIn(rows, nil, d("2026-01-01"), d("2026-12-31")); len(got) != 1 {
		t.Fatalf("branch without region gets only holidays for everyone: %+v", got)
	}
}

func TestNormalizeRegions(t *testing.T) {
	got := normalizeRegions([]string{" Goa", "", "goa", "Delhi "})
	if len(got) != 2 || got[0] != "Delhi" || got[1] != "Goa" {
		t.Fatalf("%v", got)
	}
}
