package attendance

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/sourcei/ringi/backend/internal/attendance/store"
	"github.com/sourcei/ringi/backend/internal/audit"
	"github.com/sourcei/ringi/backend/internal/platform/civil"
	"github.com/sourcei/ringi/backend/internal/platform/db"
)

// Lookback is how many past days each run recomputes, so late regularizations,
// leave approved after the fact and job outages are picked up.
const Lookback = 7

// RunResult counts what a run did.
type RunResult struct {
	People int
	Days   int
}

// RunDaily recomputes attendance for every active employee over the last
// Lookback days, for each day whose check-in window has closed. It is
// idempotent: rows are upserted from the check-ins, which never change.
func (s *Service) RunDaily(ctx context.Context, tx pgx.Tx) (RunResult, error) {
	return s.RunSince(ctx, tx, -Lookback)
}

// RunSince recomputes from daysBack days before today (a negative number),
// for backfills such as seeding demo history.
func (s *Service) RunSince(ctx context.Context, tx pgx.Tx, daysBack int) (RunResult, error) {
	people, err := s.people.Active(ctx, tx)
	if err != nil {
		return RunResult{}, err
	}
	l, err := s.newLoader(ctx, tx)
	if err != nil {
		return RunResult{}, err
	}
	now := s.clock.Now()
	today := civil.In(now, l.tenantLoc)
	from := today.AddDays(daysBack)
	res := RunResult{}
	for _, p := range people {
		n, err := s.recompute(ctx, l, p, from, today, now)
		if err != nil {
			return res, err
		}
		if n > 0 {
			res.People++
			res.Days += n
		}
	}
	if res.Days > 0 {
		tenantID, _ := db.TenantID(ctx)
		err = s.audit.Record(ctx, tx, audit.Event{Action: "attendance.computed", EntityType: "tenant", EntityID: tenantID,
			Data: map[string]any{"people": res.People, "days": res.Days, "from": from.String(), "to": today.String()}})
	}
	return res, err
}

// recompute writes attendance days for one person over [from, to], skipping
// days whose window hasn't closed yet, days outside employment and days
// without a shift. It returns how many days were written.
func (s *Service) recompute(ctx context.Context, l *loader, p Person, from, to civil.Date, now time.Time) (int, error) {
	from = civil.Max(from, p.JoinedOn)
	if p.LeftOn != nil {
		to = civil.Min(to, *p.LeftOn)
	}
	if from.After(to) {
		return 0, nil
	}
	b, err := l.branch(ctx, p, from, to)
	if err != nil {
		return 0, err
	}
	shiftOn, err := l.roster(ctx, p.ID, from.AddDays(-1), to.AddDays(1))
	if err != nil {
		return 0, err
	}
	// Load punches for the whole range plus a day either side; ComputeDay
	// picks each day's window.
	punches, err := l.q.CheckinsBetween(ctx, store.CheckinsBetweenParams{EmployeeIds: []uuid.UUID{p.ID},
		FromAt: from.AddDays(-1).StartIn(b.loc), ToAt: to.AddDays(2).StartIn(b.loc)})
	if err != nil {
		return 0, err
	}
	spans, err := s.leave.Approved(ctx, l.tx, []uuid.UUID{p.ID}, from, to)
	if err != nil {
		return 0, err
	}
	ps := toPunches(punches)
	n := 0
	for d := from; !d.After(to); d = d.AddDays(1) {
		sh := shiftOn(d)
		if sh == nil {
			continue
		}
		prev, next := shiftOn(d.AddDays(-1)), shiftOn(d.AddDays(1))
		if _, end := Window(d, b.loc, prev, sh, next); end.After(now) {
			continue // still running
		}
		leave := NoLeave
		for _, sp := range spans {
			if on := sp.On(d); on != NoLeave {
				leave = on
				break
			}
		}
		r := ComputeDay(DayInput{Date: d, Loc: b.loc, Prev: prev, Next: next, Shift: *sh, Punches: ps,
			HolidayName: b.holidays[d], WeeklyOff: b.weeklyOff[d.ISOWeekday()], Leave: leave})
		var hol *string
		if name := b.holidays[d]; name != "" {
			hol = &name
		}
		shiftID := sh.ID
		if err := l.q.UpsertAttendanceDay(ctx, store.UpsertAttendanceDayParams{TenantID: tenantOf(ctx), EmployeeID: p.ID, WorkDate: d, Status: r.Status,
			ShiftTypeID: &shiftID, FirstIn: r.FirstIn, LastOut: r.LastOut, WorkedMinutes: int32(r.WorkedMinutes), LateMinutes: int32(r.LateMinutes),
			HalfDayLeave: r.HalfDayLeave, HolidayName: hol, Regularized: r.Regularized, Now: now}); err != nil {
			return n, err
		}
		n++
	}
	return n, nil
}

func tenantOf(ctx context.Context) uuid.UUID {
	id, _ := db.TenantID(ctx)
	return id
}
