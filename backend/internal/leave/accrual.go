package leave

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/sourcei/ringi/backend/internal/leave/store"
	"github.com/sourcei/ringi/backend/internal/platform/authz"
	"github.com/sourcei/ringi/backend/internal/platform/civil"
	"github.com/sourcei/ringi/backend/internal/platform/db"
	"github.com/sourcei/ringi/backend/internal/platform/ids"
)

// AccrualResult counts ledger entries a run posted.
type AccrualResult struct {
	Accruals, Lapses, Expiries int
}

// RunAccruals posts every entitlement due on or before today for all active
// employees of the transaction's tenant. It is idempotent: each entry carries
// a period key, and periods already posted are skipped, so the job can run
// daily, be retried, or catch up after downtime within the current year.
//
// Rules:
//   - monthly: on the 1st of each month, a twelfth of the annual amount
//     (the joining month is pro-rated by days employed when the rule says so)
//   - yearly: the whole year on 1 January, or on joining (pro-rated)
//   - year end: unused days above carry_forward_max lapse on 31 December
//   - carried-over days not used within carry_forward_expiry_months expire
func (s *Service) RunAccruals(ctx context.Context, tx pgx.Tx, today civil.Date) (AccrualResult, error) {
	var res AccrualResult
	tenantID, ok := db.TenantID(ctx)
	if !ok {
		return res, db.ErrNoTenant
	}
	q := store.New(tx)
	people, err := s.people.Active(ctx, tx)
	if err != nil {
		return res, err
	}
	for _, p := range people {
		if today.Before(p.JoinedOn) {
			continue
		}
		r, err := s.accrueEmployee(ctx, q, tenantID, p, today)
		if err != nil {
			return res, fmt.Errorf("employee %s: %w", p.ID, err)
		}
		res.Accruals += r.Accruals
		res.Lapses += r.Lapses
		res.Expiries += r.Expiries
	}
	return res, nil
}

type posted map[string]bool

func key(typeID uuid.UUID, period string) string { return typeID.String() + "|" + period }

func (s *Service) accrueEmployee(ctx context.Context, q *store.Queries, tenantID uuid.UUID, p Person, today civil.Date) (AccrualResult, error) {
	var res AccrualResult
	year := today.Year
	rows, err := q.PostedPeriods(ctx, store.PostedPeriodsParams{EmployeeID: p.ID, Prefix: "%"})
	if err != nil {
		return res, err
	}
	done := posted{}
	for _, r := range rows {
		if r.Period != nil {
			done[key(r.LeaveTypeID, *r.Period)] = true
		}
	}
	insert := func(typeID uuid.UUID, on civil.Date, kind string, amount int64, period string) (bool, error) {
		if amount == 0 || done[key(typeID, period)] {
			return false, nil
		}
		n, err := q.InsertLedger(ctx, store.InsertLedgerParams{ID: ids.New(), TenantID: tenantID, EmployeeID: p.ID, LeaveTypeID: typeID,
			EntryDate: on, Kind: kind, Amount: amount, Period: &period, Now: s.clock.Now()})
		done[key(typeID, period)] = true
		return n > 0, err
	}
	lastDay := today
	if p.LeftOn != nil && p.LeftOn.Before(lastDay) {
		lastDay = *p.LeftOn
	}

	// Year-end processing for last year, before this year's credits.
	if p.JoinedOn.Year < year {
		lapses, expiries, err := s.yearEnd(ctx, q, p, year-1, today, insert)
		if err != nil {
			return res, err
		}
		res.Lapses += lapses
		res.Expiries += expiries
	}

	// Monthly credits for each month of this year that has started.
	jan1 := civil.New(year, time.January, 1)
	for m := time.January; m <= today.Month; m++ {
		start := civil.New(year, m, 1)
		end := civil.New(year, m, civil.DaysIn(year, m))
		if end.Before(p.JoinedOn) || lastDay.Before(start) {
			continue
		}
		on := civil.Max(start, p.JoinedOn)
		rules, err := s.rulesFor(ctx, q, p, on)
		if err != nil {
			return res, err
		}
		for _, r := range rules {
			if r.Accrual != "monthly" {
				continue
			}
			amount := MonthlyShare(r.AnnualAmount, m)
			if r.ProrateJoiners && p.JoinedOn.After(start) {
				amount = Prorate(amount, p.JoinedOn.DaysUntil(end)+1, civil.DaysIn(year, m))
			}
			ok, err := insert(r.LeaveTypeID, on, "accrual", amount, fmt.Sprintf("accrual:%04d-%02d", year, m))
			if err != nil {
				return res, err
			}
			if ok {
				res.Accruals++
			}
		}
	}

	// Yearly credit on 1 January, or on the joining date.
	on := civil.Max(jan1, p.JoinedOn)
	if !today.Before(on) {
		rules, err := s.rulesFor(ctx, q, p, on)
		if err != nil {
			return res, err
		}
		for _, r := range rules {
			if r.Accrual != "yearly" {
				continue
			}
			amount := r.AnnualAmount
			if r.ProrateJoiners && p.JoinedOn.After(jan1) {
				amount = Prorate(amount, p.JoinedOn.DaysUntil(civil.New(year, time.December, 31))+1, DaysInYear(year))
			}
			ok, err := insert(r.LeaveTypeID, on, "accrual", amount, fmt.Sprintf("accrual:%04d", year))
			if err != nil {
				return res, err
			}
			if ok {
				res.Accruals++
			}
		}
	}
	return res, nil
}

// yearEnd lapses days above the carry-forward cap at the end of `year`, and
// expires carried days left unused by the expiry date in the next year.
func (s *Service) yearEnd(ctx context.Context, q *store.Queries, p Person, year int, today civil.Date,
	insert func(uuid.UUID, civil.Date, string, int64, string) (bool, error)) (lapses, expiries int, err error) {
	dec31 := civil.New(year, time.December, 31)
	rules, err := s.rulesFor(ctx, q, p, dec31)
	if err != nil {
		return 0, 0, err
	}
	for _, r := range rules {
		bal, err := q.BalanceOn(ctx, store.BalanceOnParams{EmployeeID: p.ID, LeaveTypeID: r.LeaveTypeID, OnDate: dec31})
		if err != nil {
			return lapses, expiries, err
		}
		carried := bal
		if r.CarryForwardMax != nil && bal > *r.CarryForwardMax {
			ok, err := insert(r.LeaveTypeID, dec31, "carry_forward_lapse", *r.CarryForwardMax-bal, fmt.Sprintf("lapse:%04d", year))
			if err != nil {
				return lapses, expiries, err
			}
			if ok {
				lapses++
			}
			carried = *r.CarryForwardMax
		}
		if r.CarryForwardExpiryMonths == nil || carried <= 0 {
			continue
		}
		expiry := civil.New(year+1, time.January, 1).AddMonths(int(*r.CarryForwardExpiryMonths))
		if today.Before(expiry) {
			continue
		}
		// Carried days are used first: whatever was taken before the expiry
		// date came out of them.
		taken, err := q.TakenBetween(ctx, store.TakenBetweenParams{EmployeeID: p.ID, LeaveTypeID: r.LeaveTypeID,
			FromDate: civil.New(year+1, time.January, 1), ToDate: expiry.AddDays(-1)})
		if err != nil {
			return lapses, expiries, err
		}
		left := carried + taken // taken is negative
		if left > 0 {
			ok, err := insert(r.LeaveTypeID, expiry, "carry_forward_expiry", -left, fmt.Sprintf("expiry:%04d", year))
			if err != nil {
				return lapses, expiries, err
			}
			if ok {
				expiries++
			}
		}
	}
	return lapses, expiries, nil
}

// AccrueToday runs accruals for the caller's tenant now (HR or setup tools;
// the worker does this hourly).
func (s *Service) AccrueToday(ctx context.Context) (res AccrualResult, err error) {
	err = s.tx(ctx, func(ctx context.Context, tx pgx.Tx, _ *store.Queries, p authz.Principal) error {
		if err := s.policy.CanManageSetup(p); err != nil {
			return err
		}
		today, err := s.today(ctx, tx)
		if err != nil {
			return err
		}
		res, err = s.RunAccruals(ctx, tx, today)
		return err
	})
	return res, err
}
