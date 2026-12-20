package attendance

import (
	"context"
	"math"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/sourcei/ringi/backend/internal/attendance/store"
	"github.com/sourcei/ringi/backend/internal/audit"
	"github.com/sourcei/ringi/backend/internal/platform/authz"
	"github.com/sourcei/ringi/backend/internal/platform/civil"
	"github.com/sourcei/ringi/backend/internal/platform/ids"
)

// Today is a person's current shift date with its check-ins.
type Today struct {
	WorkDate      civil.Date
	TimeZone      string
	Shift         *Shift
	ShiftStart    *time.Time
	ShiftEnd      *time.Time
	Checkins      []store.Checkin
	CheckedIn     bool
	WorkedMinutes int
	Geofence      bool
	OffReason     string // holiday, weekly_off or on_leave
	HolidayName   string
	HalfDayLeave  bool
}

func (t *Today) markLeave(id uuid.UUID, spans []LeaveSpan) {
	for _, sp := range spans {
		if sp.EmployeeID != id {
			continue
		}
		switch sp.On(t.WorkDate) {
		case FullLeave:
			t.OffReason = "on_leave"
		case MorningOff, AfternoonOff:
			t.HalfDayLeave = true
		}
	}
}

// CheckinInput is a check-in or check-out from the web app.
type CheckinInput struct {
	In        bool
	Latitude  *float64
	Longitude *float64
	AccuracyM *float64
}

// MyToday returns the caller's current shift date and check-ins.
func (s *Service) MyToday(ctx context.Context) (out Today, err error) {
	err = s.tx(ctx, func(ctx context.Context, tx pgx.Tx, q *store.Queries, p authz.Principal) error {
		me, err := s.me(ctx, tx, p)
		if err != nil {
			return err
		}
		out, err = s.today(ctx, tx, me)
		return err
	})
	return out, err
}

func (s *Service) today(ctx context.Context, tx pgx.Tx, me Person) (Today, error) {
	l, err := s.newLoader(ctx, tx)
	if err != nil {
		return Today{}, err
	}
	now := s.clock.Now()
	local := civil.In(now, l.tenantLoc)
	spans, err := s.leave.Approved(ctx, tx, []uuid.UUID{me.ID}, local.AddDays(-2), local.AddDays(2))
	if err != nil {
		return Today{}, err
	}
	return s.todayWith(ctx, l, me, now, spans)
}

// todayWith computes Today for one person with a shared loader and the
// approved leave spans around today (any person's; others are ignored).
func (s *Service) todayWith(ctx context.Context, l *loader, me Person, now time.Time, spans []LeaveSpan) (Today, error) {
	local := civil.In(now, l.tenantLoc)
	b, err := l.branch(ctx, me, local.AddDays(-2), local.AddDays(2))
	if err != nil {
		return Today{}, err
	}
	local = civil.In(now, b.loc)
	shiftOn, err := l.roster(ctx, me.ID, local.AddDays(-2), local.AddDays(2))
	if err != nil {
		return Today{}, err
	}
	out := Today{TimeZone: b.loc.String(), Geofence: b.hasGeofence(), Checkins: []store.Checkin{}}
	out.WorkDate = WorkDateAt(now, b.loc, shiftOn)
	sh := shiftOn(out.WorkDate)
	if sh == nil {
		out.WorkDate = local
		out.markLeave(me.ID, spans)
		return out, nil
	}
	out.Shift = sh
	start, end := sh.Bounds(out.WorkDate, b.loc)
	out.ShiftStart, out.ShiftEnd = &start, &end
	from, to := Window(out.WorkDate, b.loc, shiftOn(out.WorkDate.AddDays(-1)), sh, shiftOn(out.WorkDate.AddDays(1)))
	rows, err := l.q.CheckinsBetween(ctx, store.CheckinsBetweenParams{EmployeeIds: []uuid.UUID{me.ID}, FromAt: from, ToAt: to})
	if err != nil {
		return Today{}, err
	}
	out.Checkins = rows
	punches := toPunches(rows)
	out.WorkedMinutes, _, _ = Worked(punches)
	if n := len(rows); n > 0 && rows[n-1].Kind == "in" {
		out.CheckedIn = true
		// Count the open stretch so far, so the screen shows time worked.
		out.WorkedMinutes += int(now.Sub(rows[n-1].At) / time.Minute)
	}
	if name, ok := b.holidays[out.WorkDate]; ok {
		out.OffReason, out.HolidayName = "holiday", name
	} else if b.weeklyOff[out.WorkDate.ISOWeekday()] {
		out.OffReason = "weekly_off"
	}
	out.markLeave(me.ID, spans)
	return out, nil
}

func toPunches(rows []store.Checkin) []Punch {
	out := make([]Punch, 0, len(rows))
	for _, r := range rows {
		out = append(out, Punch{At: r.At, In: r.Kind == "in", Reg: r.Source == "regularization"})
	}
	return out
}

func (b *branchInfo) hasGeofence() bool {
	return b.Latitude != nil && b.Longitude != nil && b.RadiusM != nil
}

// distanceM is the great-circle distance in metres (haversine).
func distanceM(lat1, lng1, lat2, lng2 float64) float64 {
	const r = 6371000.0
	rad := math.Pi / 180
	dLat, dLng := (lat2-lat1)*rad, (lng2-lng1)*rad
	a := math.Sin(dLat/2)*math.Sin(dLat/2) + math.Cos(lat1*rad)*math.Cos(lat2*rad)*math.Sin(dLng/2)*math.Sin(dLng/2)
	return 2 * r * math.Asin(math.Sqrt(a))
}

// maxAccuracyAllowance caps how much GPS uncertainty can widen a geofence.
const maxAccuracyAllowance = 50.0

// CheckIn records a check-in or check-out for the caller.
func (s *Service) CheckIn(ctx context.Context, in CheckinInput) (out Today, err error) {
	if (in.Latitude == nil) != (in.Longitude == nil) {
		return out, ErrLocationNeeded
	}
	err = s.tx(ctx, func(ctx context.Context, tx pgx.Tx, q *store.Queries, p authz.Principal) error {
		me, err := s.me(ctx, tx, p)
		if err != nil {
			return err
		}
		// Serialise a person's check-ins so a double tap can't record two.
		if _, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock(hashtextextended($1, 0))", "checkin:"+me.ID.String()); err != nil {
			return err
		}
		cur, err := s.today(ctx, tx, me)
		if err != nil {
			return err
		}
		if cur.Shift == nil {
			return ErrNoShift
		}
		now := s.clock.Now()
		if n := len(cur.Checkins); n > 0 && now.Sub(cur.Checkins[n-1].At) < time.Minute {
			return ErrTooSoon
		}
		switch {
		case in.In && cur.CheckedIn:
			return ErrAlreadyIn
		case !in.In && !cur.CheckedIn:
			return ErrNotIn
		}
		l, err := s.newLoader(ctx, tx)
		if err != nil {
			return err
		}
		b, err := l.branch(ctx, me, cur.WorkDate, cur.WorkDate)
		if err != nil {
			return err
		}
		params := store.InsertCheckinParams{ID: ids.New(), TenantID: p.TenantID, EmployeeID: me.ID, Kind: kind(in.In), At: now, Source: "web",
			Latitude: in.Latitude, Longitude: in.Longitude, BranchID: me.BranchID, Now: now}
		if in.AccuracyM != nil {
			acc := float32(*in.AccuracyM)
			params.AccuracyM = &acc
		}
		if b.hasGeofence() {
			if in.Latitude == nil {
				return ErrLocationNeeded
			}
			dist := distanceM(*in.Latitude, *in.Longitude, *b.Latitude, *b.Longitude)
			allowance := 0.0
			if in.AccuracyM != nil {
				allowance = math.Min(*in.AccuracyM, maxAccuracyAllowance)
			}
			inside := dist-allowance <= float64(*b.RadiusM)
			if !inside {
				return ErrOutsideGeofence
			}
			d := int32(math.Round(dist))
			params.DistanceM, params.WithinGeofence = &d, &inside
		}
		row, err := q.InsertCheckin(ctx, params)
		if err != nil {
			return err
		}
		action := "attendance.checked_in"
		if !in.In {
			action = "attendance.checked_out"
		}
		// Coordinates are personal data: the audit log keeps only the outcome.
		if err := s.audit.Record(ctx, tx, audit.Event{Action: action, EntityType: "checkin", EntityID: row.ID,
			Data: map[string]any{"work_date": cur.WorkDate.String(), "within_geofence": params.WithinGeofence}}); err != nil {
			return err
		}
		out, err = s.today(ctx, tx, me)
		return err
	})
	return out, err
}

func kind(in bool) string {
	if in {
		return "in"
	}
	return "out"
}
