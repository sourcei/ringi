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
)

// Presence is a person's state right now.
type Presence string

// Presence values.
const (
	PresenceIn      Presence = "in"
	PresenceOut     Presence = "out"
	PresenceNotIn   Presence = "not_in"
	PresenceOnLeave Presence = "on_leave"
	PresenceOff     Presence = "off"
)

// PersonToday is one row of the team's day.
type PersonToday struct {
	Person Person
	State  Presence
	Today  Today
}

// TeamTodayResult is a page of people plus totals over everyone in scope.
type TeamTodayResult struct {
	Counts map[Presence]int
	Items  []PersonToday
	Next   *string
}

// TeamToday returns who is in, out, on leave or off right now. Managers see
// their reports; HR sees everyone. Totals cover the whole scope, the items
// one page of it ordered by name.
func (s *Service) TeamToday(ctx context.Context, deptID *uuid.UUID, pg page.Request) (out TeamTodayResult, err error) {
	out.Counts = map[Presence]int{PresenceIn: 0, PresenceOut: 0, PresenceNotIn: 0, PresenceOnLeave: 0, PresenceOff: 0}
	err = s.tx(ctx, func(ctx context.Context, tx pgx.Tx, _ *store.Queries, p authz.Principal) error {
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
			if (sc.All || sc.Reports[x.ID]) && (deptID == nil || (x.DeptID != nil && *x.DeptID == *deptID)) {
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
		l, err := s.newLoader(ctx, tx)
		if err != nil {
			return err
		}
		now := s.clock.Now()
		local := civil.In(now, l.tenantLoc)
		ids := make([]uuid.UUID, 0, len(people))
		for _, x := range people {
			ids = append(ids, x.ID)
		}
		spans, err := s.leave.Approved(ctx, tx, ids, local.AddDays(-2), local.AddDays(2))
		if err != nil {
			return err
		}
		rows := make([]PersonToday, 0, len(people))
		for _, x := range people {
			t, err := s.todayWith(ctx, l, x, now, spans)
			if err != nil {
				return err
			}
			st := presence(t)
			out.Counts[st]++
			rows = append(rows, PersonToday{Person: x, State: st, Today: t})
		}
		if after := pg.After; after != nil {
			i := sort.Search(len(rows), func(i int) bool {
				k := key(rows[i].Person)
				return k > after.Key || (k == after.Key && rows[i].Person.ID.String() > after.ID.String())
			})
			rows = rows[i:]
		}
		if len(rows) > pg.Limit+1 {
			rows = rows[:pg.Limit+1]
		}
		out.Items, out.Next = page.Trim(pg, rows, func(r PersonToday) (string, uuid.UUID) { return key(r.Person), r.Person.ID })
		return nil
	})
	return out, err
}

// presence turns a person's day into one state. Leave and days off win over
// "not in yet", but someone who checked in anyway shows as in or out.
func presence(t Today) Presence {
	switch {
	case t.CheckedIn:
		return PresenceIn
	case len(t.Checkins) > 0:
		return PresenceOut
	case t.OffReason == "on_leave":
		return PresenceOnLeave
	case t.OffReason != "" || t.Shift == nil:
		return PresenceOff
	}
	return PresenceNotIn
}
