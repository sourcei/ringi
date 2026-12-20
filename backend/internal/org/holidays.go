package org

import (
	"context"
	"slices"
	"sort"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/sourcei/ringi/backend/internal/org/store"
	"github.com/sourcei/ringi/backend/internal/platform/authz"
	"github.com/sourcei/ringi/backend/internal/platform/civil"
	"github.com/sourcei/ringi/backend/internal/platform/problem"
)

// Self finds the caller's branch. The employee module implements it; org
// can't read employee records itself.
type Self interface {
	BranchOf(ctx context.Context, tx pgx.Tx, p authz.Principal) (*uuid.UUID, error)
}

// SetSelf wires the employee lookup for GetMyHolidays (set after the
// employee service exists, which itself depends on org).
func (s *Service) SetSelf(self Self) { s.self = self }

// normalizeRegions trims, drops empties and duplicates (ignoring case), and
// sorts the list.
func normalizeRegions(in []string) []string {
	out := make([]string, 0, len(in))
	for _, r := range in {
		r = strings.TrimSpace(r)
		if r == "" || slices.ContainsFunc(out, func(o string) bool { return strings.EqualFold(o, r) }) {
			continue
		}
		out = append(out, r)
	}
	sort.Strings(out)
	return out
}

// appliesTo reports whether a holiday limited to regions applies in region.
// Holidays without regions apply everywhere; region-limited ones need a
// branch in one of them.
func appliesTo(regions []string, region *string) bool {
	if len(regions) == 0 {
		return true
	}
	if region == nil {
		return false
	}
	return slices.ContainsFunc(regions, func(r string) bool { return strings.EqualFold(r, strings.TrimSpace(*region)) })
}

func isLeap(y int) bool { return y%4 == 0 && (y%100 != 0 || y%400 == 0) }

// occurrences places a holiday on its dates within [from, to]. A yearly
// holiday repeats on the same day from its first date onwards; one on
// 29 February falls only in leap years.
func occurrences(h store.Holiday, from, to civil.Date) []civil.Date {
	if !h.Recurring {
		if h.Date.Before(from) || h.Date.After(to) {
			return nil
		}
		return []civil.Date{h.Date}
	}
	var out []civil.Date
	for y := max(from.Year, h.Date.Year); y <= to.Year; y++ {
		if h.Date.Month == 2 && h.Date.Day == 29 && !isLeap(y) {
			continue
		}
		d := civil.New(y, h.Date.Month, h.Date.Day)
		if !d.Before(from) && !d.After(to) && !d.Before(h.Date) {
			out = append(out, d)
		}
	}
	return out
}

// holidaysIn returns the holidays of a calendar on their dates within
// [from, to] for a branch region, by date. Where a one-off holiday and a
// yearly one fall on the same day, the one-off wins.
func holidaysIn(rows []store.Holiday, region *string, from, to civil.Date) []Holiday {
	byDate := map[civil.Date]Holiday{}
	for _, r := range rows {
		if !appliesTo(r.Regions, region) {
			continue
		}
		for _, d := range occurrences(r, from, to) {
			if prev, ok := byDate[d]; ok && !prev.recurring {
				continue
			}
			byDate[d] = Holiday{ID: r.ID, CalendarID: r.CalendarID, Date: d, Name: r.Name, Optional: r.Optional, recurring: r.Recurring}
		}
	}
	out := make([]Holiday, 0, len(byDate))
	for _, h := range byDate {
		out = append(out, h)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Date.Before(out[j].Date) })
	return out
}

// BranchHolidays returns the holidays that apply at a branch within
// [from, to]: its calendar's holidays for its region, on their dates. Leave
// and attendance use it. Empty when the branch has no calendar.
func (s *Service) BranchHolidays(ctx context.Context, tx pgx.Tx, branchID uuid.UUID, from, to civil.Date) ([]Holiday, error) {
	q := store.New(tx)
	b, err := q.GetBranch(ctx, branchID)
	if err != nil {
		return nil, mapErr(err)
	}
	if b.HolidayCalendarID == nil {
		return nil, nil
	}
	rows, err := q.HolidaysBetween(ctx, store.HolidaysBetweenParams{CalendarID: *b.HolidayCalendarID, FromDate: from, ToDate: to})
	if err != nil {
		return nil, err
	}
	return holidaysIn(rows, b.Region, from, to), nil
}

// MyHolidays are the holidays that apply to the caller.
type MyHolidays struct {
	CalendarName string
	Items        []Holiday
}

// maxHolidayRange bounds GetMyHolidays to about two years.
const maxHolidayRange = 750

// MyHolidaysBetween returns the holidays that apply to the caller within
// [from, to]. Callers without an employee record, branch or calendar get none.
func (s *Service) MyHolidaysBetween(ctx context.Context, from, to civil.Date) (out MyHolidays, err error) {
	if to.Before(from) || from.DaysUntil(to) > maxHolidayRange {
		return out, problem.Validation(problem.FieldError{Field: "to", Code: "invalid_range"})
	}
	p, err := authz.MustFromContext(ctx)
	if err != nil {
		return out, err
	}
	if err := s.policy.CanRead(p); err != nil {
		return out, err
	}
	err = s.db.InTx(ctx, p.TenantID, func(ctx context.Context, tx pgx.Tx) error {
		if s.self == nil {
			return nil
		}
		branchID, err := s.self.BranchOf(ctx, tx, p)
		if err != nil || branchID == nil {
			return err
		}
		q := store.New(tx)
		b, err := q.GetBranch(ctx, *branchID)
		if err != nil || b.HolidayCalendarID == nil {
			return mapErr(err)
		}
		cal, err := q.GetHolidayCalendar(ctx, *b.HolidayCalendarID)
		if err != nil {
			return mapErr(err)
		}
		out.CalendarName = cal.Name
		out.Items, err = s.BranchHolidays(ctx, tx, *branchID, from, to)
		return err
	})
	return out, err
}
