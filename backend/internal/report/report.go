// Package report builds read-only reports across modules (leave balances,
// attendance totals) as JSON pages or CSV downloads. It reads other modules
// only through the interfaces below.
package report

import (
	"context"
	"sort"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/sourcei/ringi/backend/internal/platform/authz"
	"github.com/sourcei/ringi/backend/internal/platform/civil"
	"github.com/sourcei/ringi/backend/internal/platform/db"
	"github.com/sourcei/ringi/backend/internal/platform/page"
	"github.com/sourcei/ringi/backend/internal/platform/problem"
)

// Person is what a report shows about an employee.
type Person struct {
	ID             uuid.UUID
	Code           string
	Name           string
	DepartmentID   *uuid.UUID
	DepartmentName string
}

// Scope is who the caller may report on.
type Scope struct {
	All     bool
	Reports map[uuid.UUID]bool
}

// People lists employees for reports.
type People interface {
	Scope(ctx context.Context, tx pgx.Tx, p authz.Principal) (Scope, error)
	Active(ctx context.Context, tx pgx.Tx) ([]Person, error)
}

// Balance is one leave type's balance for one person, in hundredths of a day.
type Balance struct {
	TypeCode, TypeName                                      string
	Balance, AccruedThisYear, TakenThisYear, Pending, Avail int64
}

// Leave provides balances.
type Leave interface {
	Today(ctx context.Context, tx pgx.Tx) (civil.Date, error)
	BalancesFor(ctx context.Context, tx pgx.Tx, ids []uuid.UUID, asOf civil.Date) (map[uuid.UUID][]Balance, error)
}

// Totals is a person's attendance over a range.
type Totals struct {
	Present, Late, HalfDay, Absent, OnLeave, Holiday, WeeklyOff, WorkedMinutes int
}

// Attendance provides attendance totals.
type Attendance interface {
	SummariesFor(ctx context.Context, tx pgx.Tx, ids []uuid.UUID, from, to civil.Date) (map[uuid.UUID]Totals, error)
}

// Policy decides who may run reports. Handlers never check roles.
type Policy struct{}

// CanRun allows HR and managers (who see only their reports).
func (Policy) CanRun(p authz.Principal, sc Scope) error {
	if sc.All || len(sc.Reports) > 0 || p.HasAny(authz.RoleHRAdmin, authz.RoleTenantAdmin) {
		return nil
	}
	return problem.ErrForbidden
}

// MaxRangeDays caps an attendance report.
const MaxRangeDays = 366

// ErrRangeTooLong rejects long or reversed ranges.
var ErrRangeTooLong = problem.Validation(problem.FieldError{Field: "to", Code: "range_too_long"})

// Service builds reports.
type Service struct {
	db         *db.DB
	people     People
	leave      Leave
	attendance Attendance
	timesheets Timesheets
	policy     Policy
}

// NewService returns a report service.
func NewService(d *db.DB, p People, l Leave, a Attendance) *Service {
	return &Service{db: d, people: p, leave: l, attendance: a}
}

// Filter selects people. A zero Page.Limit means everyone (CSV).
type Filter struct {
	DepartmentID *uuid.UUID
	Page         page.Request
	All          bool
}

// BalanceRow is one person and leave type.
type BalanceRow struct {
	Person Person
	Balance
}

// TotalsRow is one person's attendance totals.
type TotalsRow struct {
	Person Person
	Totals
}

func (s *Service) scoped(ctx context.Context, f Filter, fn func(ctx context.Context, tx pgx.Tx, people []Person) error) (next *string, err error) {
	p, err := authz.MustFromContext(ctx)
	if err != nil {
		return nil, err
	}
	err = s.db.InTx(ctx, p.TenantID, func(ctx context.Context, tx pgx.Tx) error {
		sc, err := s.people.Scope(ctx, tx, p)
		if err != nil {
			return err
		}
		if err := s.policy.CanRun(p, sc); err != nil {
			return err
		}
		all, err := s.people.Active(ctx, tx)
		if err != nil {
			return err
		}
		var people []Person
		for _, x := range all {
			if (sc.All || sc.Reports[x.ID]) && (f.DepartmentID == nil || (x.DepartmentID != nil && *x.DepartmentID == *f.DepartmentID)) {
				people = append(people, x)
			}
		}
		key := func(x Person) string { return strings.ToLower(x.Name) }
		sort.Slice(people, func(i, j int) bool {
			if key(people[i]) != key(people[j]) {
				return key(people[i]) < key(people[j])
			}
			return people[i].ID.String() < people[j].ID.String()
		})
		if !f.All {
			if after := f.Page.After; after != nil {
				i := sort.Search(len(people), func(i int) bool {
					k := key(people[i])
					return k > after.Key || (k == after.Key && people[i].ID.String() > after.ID.String())
				})
				people = people[i:]
			}
			if len(people) > f.Page.Limit+1 {
				people = people[:f.Page.Limit+1]
			}
			people, next = page.Trim(f.Page, people, func(x Person) (string, uuid.UUID) { return key(x), x.ID })
		}
		return fn(ctx, tx, people)
	})
	return next, err
}

func ids(people []Person) []uuid.UUID {
	out := make([]uuid.UUID, 0, len(people))
	for _, x := range people {
		out = append(out, x.ID)
	}
	return out
}

// LeaveBalances reports balances by person and leave type on a date
// (today in the tenant's time zone when asOf is nil).
func (s *Service) LeaveBalances(ctx context.Context, f Filter, asOf *civil.Date) (on civil.Date, out []BalanceRow, next *string, err error) {
	next, err = s.scoped(ctx, f, func(ctx context.Context, tx pgx.Tx, people []Person) error {
		if asOf != nil {
			on = *asOf
		} else if on, err = s.leave.Today(ctx, tx); err != nil {
			return err
		}
		bals, err := s.leave.BalancesFor(ctx, tx, ids(people), on)
		if err != nil {
			return err
		}
		for _, x := range people {
			for _, b := range bals[x.ID] {
				out = append(out, BalanceRow{Person: x, Balance: b})
			}
		}
		return nil
	})
	return on, out, next, err
}

// AttendanceTotals reports attendance totals by person over [from, to].
func (s *Service) AttendanceTotals(ctx context.Context, f Filter, from, to civil.Date) (out []TotalsRow, next *string, err error) {
	if to.Before(from) || from.DaysUntil(to) >= MaxRangeDays {
		return nil, nil, ErrRangeTooLong
	}
	next, err = s.scoped(ctx, f, func(ctx context.Context, tx pgx.Tx, people []Person) error {
		sums, err := s.attendance.SummariesFor(ctx, tx, ids(people), from, to)
		if err != nil {
			return err
		}
		for _, x := range people {
			out = append(out, TotalsRow{Person: x, Totals: sums[x.ID]})
		}
		return nil
	})
	return out, next, err
}
