package attendance

import (
	"context"
	"sort"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/sourcei/ringi/backend/internal/attendance/store"
	"github.com/sourcei/ringi/backend/internal/platform/authz"
	"github.com/sourcei/ringi/backend/internal/platform/civil"
	"github.com/sourcei/ringi/backend/internal/platform/page"
	"github.com/sourcei/ringi/backend/internal/platform/problem"
)

// MaxRangeDays bounds attendance queries.
const MaxRangeDays = 92

// Day is a computed attendance day with its shift name.
type Day struct {
	Row       store.AttendanceDay
	ShiftName string
}

// Summary counts days by status.
type Summary struct {
	Counts        map[string]int
	WorkedMinutes int
}

func summarize(days []Day) Summary {
	s := Summary{Counts: map[string]int{}}
	for _, d := range days {
		s.Counts[d.Row.Status]++
		s.WorkedMinutes += int(d.Row.WorkedMinutes)
	}
	return s
}

func checkRange(from, to civil.Date) error {
	if to.Before(from) {
		return problem.Validation(problem.FieldError{Field: "to", Code: "before_start"})
	}
	if from.DaysUntil(to) >= MaxRangeDays {
		return ErrRangeTooLong
	}
	return nil
}

// MyAttendance returns the caller's computed days in a range.
func (s *Service) MyAttendance(ctx context.Context, from, to civil.Date) (days []Day, tz string, err error) {
	if err := checkRange(from, to); err != nil {
		return nil, "", err
	}
	err = s.tx(ctx, func(ctx context.Context, tx pgx.Tx, q *store.Queries, p authz.Principal) error {
		me, err := s.me(ctx, tx, p)
		if err != nil {
			return err
		}
		l, err := s.newLoader(ctx, tx)
		if err != nil {
			return err
		}
		b, err := l.branch(ctx, me, from, from)
		if err != nil {
			return err
		}
		tz = b.loc.String()
		byPerson, err := s.days(ctx, q, []uuid.UUID{me.ID}, from, to)
		days = byPerson[me.ID]
		return err
	})
	if days == nil {
		days = []Day{}
	}
	return days, tz, err
}

func (s *Service) days(ctx context.Context, q *store.Queries, empIDs []uuid.UUID, from, to civil.Date) (map[uuid.UUID][]Day, error) {
	rows, err := q.AttendanceDays(ctx, store.AttendanceDaysParams{EmployeeIds: empIDs, FromDate: from, ToDate: to})
	if err != nil {
		return nil, err
	}
	types, err := q.ListShiftTypes(ctx, true)
	if err != nil {
		return nil, err
	}
	names := map[uuid.UUID]string{}
	for _, t := range types {
		names[t.ID] = t.Name
	}
	out := map[uuid.UUID][]Day{}
	for _, r := range rows {
		d := Day{Row: r}
		if r.ShiftTypeID != nil {
			d.ShiftName = names[*r.ShiftTypeID]
		}
		out[r.EmployeeID] = append(out[r.EmployeeID], d)
	}
	return out, nil
}

// PersonDays is one person's days in a team view.
type PersonDays struct {
	Person Person
	Days   []Day
}

// TeamFilter narrows TeamAttendance.
type TeamFilter struct {
	From, To     civil.Date
	EmployeeID   *uuid.UUID
	DepartmentID *uuid.UUID
	Page         page.Request
}

// TeamAttendance returns days for the caller's reports (or everyone, for
// HR), one entry per person ordered by name.
func (s *Service) TeamAttendance(ctx context.Context, f TeamFilter) (out []PersonDays, next *string, err error) {
	if err := checkRange(f.From, f.To); err != nil {
		return nil, nil, err
	}
	err = s.tx(ctx, func(ctx context.Context, tx pgx.Tx, q *store.Queries, p authz.Principal) error {
		sc, err := s.people.Scope(ctx, tx, p)
		if err != nil {
			return err
		}
		all, err := s.people.Active(ctx, tx)
		if err != nil {
			return err
		}
		var people []Person
		for _, x := range all {
			if !sc.All && !sc.Reports[x.ID] {
				continue // managers see reports; HR sees everyone
			}
			if (f.EmployeeID != nil && x.ID != *f.EmployeeID) || (f.DepartmentID != nil && (x.DeptID == nil || *x.DeptID != *f.DepartmentID)) {
				continue
			}
			people = append(people, x)
		}
		key := func(x Person) string { return strings.ToLower(x.Name) }
		sort.Slice(people, func(i, j int) bool {
			if key(people[i]) != key(people[j]) {
				return key(people[i]) < key(people[j])
			}
			return people[i].ID.String() < people[j].ID.String()
		})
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
		ids := make([]uuid.UUID, 0, len(people))
		for _, x := range people {
			ids = append(ids, x.ID)
		}
		byPerson, err := s.days(ctx, q, ids, f.From, f.To)
		if err != nil {
			return err
		}
		for _, x := range people {
			d := byPerson[x.ID]
			if d == nil {
				d = []Day{}
			}
			out = append(out, PersonDays{Person: x, Days: d})
		}
		return nil
	})
	return out, next, err
}

// SummariesFor totals computed days per employee over [from, to], within the
// caller's transaction. The caller has already checked who may see them.
func (s *Service) SummariesFor(ctx context.Context, tx pgx.Tx, employeeIDs []uuid.UUID, from, to civil.Date) (map[uuid.UUID]Summary, error) {
	days, err := s.days(ctx, store.New(tx), employeeIDs, from, to)
	if err != nil {
		return nil, err
	}
	out := make(map[uuid.UUID]Summary, len(employeeIDs))
	for _, id := range employeeIDs {
		out[id] = summarize(days[id])
	}
	return out, nil
}
