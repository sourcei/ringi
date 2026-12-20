package leave

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/sourcei/ringi/backend/internal/audit"
	"github.com/sourcei/ringi/backend/internal/leave/store"
	"github.com/sourcei/ringi/backend/internal/platform/authz"
	"github.com/sourcei/ringi/backend/internal/platform/civil"
	"github.com/sourcei/ringi/backend/internal/platform/ids"
	"github.com/sourcei/ringi/backend/internal/platform/problem"
)

// Balance is one leave type's balance for an employee.
type Balance struct {
	TypeID          uuid.UUID
	TypeName        string
	TracksBalance   bool
	Balance         int64 // ledger sum up to as-of
	Pending         int64
	Available       int64 // every ledger entry (including approved future leave) minus pending
	AccruedThisYear int64
	TakenThisYear   int64
}

// MyBalances returns the caller's balances.
func (s *Service) MyBalances(ctx context.Context, asOf *civil.Date) (on civil.Date, out []Balance, err error) {
	err = s.tx(ctx, func(ctx context.Context, tx pgx.Tx, q *store.Queries, p authz.Principal) error {
		me, err := s.me(ctx, tx, p)
		if err != nil {
			return err
		}
		on, out, err = s.balances(ctx, tx, q, me, asOf)
		return err
	})
	return on, out, err
}

// EmployeeBalances returns an employee's balances for their manager or HR.
func (s *Service) EmployeeBalances(ctx context.Context, employeeID uuid.UUID, asOf *civil.Date) (on civil.Date, out []Balance, err error) {
	err = s.tx(ctx, func(ctx context.Context, tx pgx.Tx, q *store.Queries, p authz.Principal) error {
		sc, err := s.people.Scope(ctx, tx, p)
		if err != nil {
			return err
		}
		if !s.policy.CanSeeBalances(sc, employeeID) {
			return ErrNotFound
		}
		e, err := s.people.Person(ctx, tx, employeeID)
		if err != nil {
			return ErrNotFound
		}
		on, out, err = s.balances(ctx, tx, q, e, asOf)
		return err
	})
	return on, out, err
}

func (s *Service) balances(ctx context.Context, tx pgx.Tx, q *store.Queries, e Person, asOf *civil.Date) (civil.Date, []Balance, error) {
	today, err := s.today(ctx, tx)
	if err != nil {
		return today, nil, err
	}
	on := today
	if asOf != nil {
		on = *asOf
	}
	types, err := q.ListLeaveTypes(ctx, false)
	if err != nil {
		return on, nil, err
	}
	bals, err := q.BalancesOn(ctx, store.BalancesOnParams{EmployeeID: e.ID, OnDate: on})
	if err != nil {
		return on, nil, err
	}
	total, err := q.BalancesOn(ctx, store.BalancesOnParams{EmployeeID: e.ID, OnDate: civil.New(9999, time.December, 31)})
	if err != nil {
		return on, nil, err
	}
	pend, err := q.PendingAmounts(ctx, e.ID)
	if err != nil {
		return on, nil, err
	}
	sums, err := q.SumsBetween(ctx, store.SumsBetweenParams{EmployeeID: e.ID, FromDate: civil.New(on.Year, time.January, 1), ToDate: civil.New(on.Year, time.December, 31)})
	if err != nil {
		return on, nil, err
	}
	rules, err := s.rulesFor(ctx, q, e, on)
	if err != nil {
		return on, nil, err
	}
	covered := map[uuid.UUID]bool{}
	for _, r := range rules {
		covered[r.LeaveTypeID] = true
	}
	var out []Balance
	for _, t := range types {
		b := Balance{TypeID: t.ID, TypeName: t.Name, TracksBalance: t.TracksBalance}
		for _, x := range bals {
			if x.LeaveTypeID == t.ID {
				b.Balance = x.Balance
			}
		}
		all := int64(0)
		for _, x := range total {
			if x.LeaveTypeID == t.ID {
				all = x.Balance
			}
		}
		for _, x := range pend {
			if x.LeaveTypeID == t.ID {
				b.Pending = x.Total
			}
		}
		for _, x := range sums {
			if x.LeaveTypeID != t.ID {
				continue
			}
			switch x.Kind {
			case "accrual":
				b.AccruedThisYear += x.Total
			case "taken", "taken_reversal":
				b.TakenThisYear -= x.Total
			}
		}
		b.Available = all - b.Pending
		// Show a type when the employee's policy covers it or they have history.
		if covered[t.ID] || all != 0 || b.Pending != 0 || b.TakenThisYear != 0 || !t.TracksBalance && eligible(t, e, on) {
			out = append(out, b)
		}
	}
	return on, out, nil
}

func eligible(t store.LeaveType, e Person, on civil.Date) bool {
	if t.EligibleGender != nil && (e.Gender == nil || *e.Gender != *t.EligibleGender) {
		return false
	}
	return e.JoinedOn.DaysUntil(on) >= int(t.MinTenureDays)
}

// LedgerEntry is a ledger row with its type name.
type LedgerEntry struct {
	Row      store.LeaveLedger
	TypeName string
}

// LedgerCursor is a position in the newest-first ledger.
type LedgerCursor struct {
	Date civil.Date
	ID   uuid.UUID
}

// Ledger lists an employee's ledger (nil employee = the caller).
func (s *Service) Ledger(ctx context.Context, employeeID *uuid.UUID, typeID *uuid.UUID, after *LedgerCursor, limit int) (out []LedgerEntry, more bool, err error) {
	err = s.tx(ctx, func(ctx context.Context, tx pgx.Tx, q *store.Queries, p authz.Principal) error {
		sc, err := s.people.Scope(ctx, tx, p)
		if err != nil {
			return err
		}
		id := employeeID
		if id == nil {
			if sc.Self == nil {
				return ErrNoProfile
			}
			id = sc.Self
		}
		if !s.policy.CanSeeLedger(sc, *id) {
			return ErrNotFound
		}
		if _, err := s.people.Person(ctx, tx, *id); err != nil {
			return ErrNotFound
		}
		params := store.ListLedgerParams{EmployeeID: *id, LeaveTypeID: typeID, RowLimit: int32(limit + 1)}
		if after != nil {
			params.AfterDate, params.AfterID = &after.Date, &after.ID
		}
		rows, err := q.ListLedger(ctx, params)
		if err != nil {
			return err
		}
		if len(rows) > limit {
			rows, more = rows[:limit], true
		}
		names, err := s.typeNames(ctx, q)
		if err != nil {
			return err
		}
		for _, r := range rows {
			out = append(out, LedgerEntry{Row: r, TypeName: names[r.LeaveTypeID]})
		}
		return nil
	})
	return out, more, err
}

func (s *Service) typeNames(ctx context.Context, q *store.Queries) (map[uuid.UUID]string, error) {
	types, err := q.ListLeaveTypes(ctx, true)
	out := map[uuid.UUID]string{}
	for _, t := range types {
		out[t.ID] = t.Name
	}
	return out, err
}

// AdjustmentInput is a manual ledger correction.
type AdjustmentInput struct {
	TypeID uuid.UUID
	Date   *civil.Date
	Amount int64
	Note   string
}

// Adjust adds a manual ledger entry (HR).
func (s *Service) Adjust(ctx context.Context, employeeID uuid.UUID, in AdjustmentInput) (out LedgerEntry, err error) {
	if in.Amount == 0 {
		return out, problem.Validation(problem.FieldError{Field: "days", Code: "zero"})
	}
	err = s.tx(ctx, func(ctx context.Context, tx pgx.Tx, q *store.Queries, p authz.Principal) error {
		if err := s.policy.CanManageSetup(p); err != nil {
			return err
		}
		person, err := s.people.Person(ctx, tx, employeeID)
		if err != nil {
			return ErrNotFound
		}
		if err := s.policy.CanAdjust(p, person); err != nil {
			return err
		}
		t, err := q.GetLeaveType(ctx, in.TypeID)
		if err != nil {
			return problem.Validation(problem.FieldError{Field: "leave_type_id", Code: "invalid"})
		}
		on := in.Date
		if on == nil {
			today, err := s.today(ctx, tx)
			if err != nil {
				return err
			}
			on = &today
		}
		id := ids.New()
		if _, err := q.InsertLedger(ctx, store.InsertLedgerParams{ID: id, TenantID: p.TenantID, EmployeeID: employeeID, LeaveTypeID: t.ID,
			EntryDate: *on, Kind: "adjustment", Amount: in.Amount, Note: &in.Note, CreatedBy: &p.UserID, Now: s.clock.Now()}); err != nil {
			return mapErr(err)
		}
		if err := s.audit.Record(ctx, tx, audit.Event{Action: "leave.adjusted", EntityType: "employee", EntityID: employeeID,
			Data: map[string]any{"leave_type_id": t.ID, "amount": in.Amount, "entry_id": id}}); err != nil {
			return err
		}
		row, err := q.GetLedgerEntry(ctx, id)
		out = LedgerEntry{Row: row, TypeName: t.Name}
		return err
	})
	return out, err
}

// TypedBalance is a balance with its leave type's code, for reports.
type TypedBalance struct {
	Balance
	TypeCode string
}

// BalancesFor returns the balances of several employees on a date, within
// the caller's transaction. The caller has already checked who may see them.
func (s *Service) BalancesFor(ctx context.Context, tx pgx.Tx, employeeIDs []uuid.UUID, asOf civil.Date) (map[uuid.UUID][]TypedBalance, error) {
	q := store.New(tx)
	people, err := s.people.People(ctx, tx, employeeIDs)
	if err != nil {
		return nil, err
	}
	types, err := q.ListLeaveTypes(ctx, true)
	if err != nil {
		return nil, err
	}
	codes := make(map[uuid.UUID]string, len(types))
	for _, t := range types {
		codes[t.ID] = t.Code
	}
	out := make(map[uuid.UUID][]TypedBalance, len(employeeIDs))
	for _, id := range employeeIDs {
		e, ok := people[id]
		if !ok {
			continue
		}
		_, bals, err := s.balances(ctx, tx, q, e, &asOf)
		if err != nil {
			return nil, err
		}
		for _, b := range bals {
			out[id] = append(out[id], TypedBalance{Balance: b, TypeCode: codes[b.TypeID]})
		}
	}
	return out, nil
}

// Today returns today's date in the tenant's time zone, within tx.
func (s *Service) Today(ctx context.Context, tx pgx.Tx) (civil.Date, error) { return s.today(ctx, tx) }
