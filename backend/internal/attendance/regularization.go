package attendance

import (
	"context"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/sourcei/ringi/backend/internal/attendance/store"
	"github.com/sourcei/ringi/backend/internal/audit"
	"github.com/sourcei/ringi/backend/internal/platform/authz"
	"github.com/sourcei/ringi/backend/internal/platform/civil"
	"github.com/sourcei/ringi/backend/internal/platform/ids"
	"github.com/sourcei/ringi/backend/internal/platform/problem"
)

// RegularizationWindowDays is how far back a correction may be requested.
const RegularizationWindowDays = 30

// RegularizationInput asks to add a missing check-in and/or check-out.
// Times are minutes after midnight in the employee's time zone.
type RegularizationInput struct {
	Date     civil.Date
	InMinute *int
	OutMin   *int
	Reason   string
}

// Regularization is a request with display fields.
type Regularization struct {
	Row          store.RegularizationRequest
	EmployeeName string
	ApprovalID   *uuid.UUID
}

// RequestRegularization submits a correction for approval.
func (s *Service) RequestRegularization(ctx context.Context, in RegularizationInput) (out Regularization, err error) {
	in.Reason = strings.TrimSpace(in.Reason)
	if in.InMinute == nil && in.OutMin == nil {
		return out, problem.Validation(problem.FieldError{Field: "check_in_time", Code: "required"})
	}
	if len(in.Reason) < 3 {
		return out, problem.Validation(problem.FieldError{Field: "reason", Code: "too_short"})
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
		b, err := l.branch(ctx, me, in.Date, in.Date)
		if err != nil {
			return err
		}
		now := s.clock.Now()
		today := civil.In(now, b.loc)
		switch {
		case in.Date.After(today):
			return problem.Validation(problem.FieldError{Field: "date", Code: "must_be_past"})
		case in.Date.DaysUntil(today) > RegularizationWindowDays:
			return problem.New(http.StatusUnprocessableEntity, "too_old", "Corrections can only be requested for the last 30 days; ask HR")
		case !me.Employed(in.Date):
			return problem.Validation(problem.FieldError{Field: "date", Code: "outside_employment"})
		}
		shiftOn, err := l.roster(ctx, me.ID, in.Date.AddDays(-1), in.Date.AddDays(1))
		if err != nil {
			return err
		}
		sh := shiftOn(in.Date)
		if sh == nil {
			return ErrNoShift
		}
		inAt, outAt := resolveTimes(in, sh, b.loc)
		from, to := Window(in.Date, b.loc, shiftOn(in.Date.AddDays(-1)), sh, shiftOn(in.Date.AddDays(1)))
		for _, t := range []*time.Time{inAt, outAt} {
			if t != nil && (t.Before(from) || !t.Before(to)) {
				return problem.Validation(problem.FieldError{Field: "check_in_time", Code: "outside_shift"})
			}
			if t != nil && t.After(now) {
				return problem.Validation(problem.FieldError{Field: "check_out_time", Code: "must_be_past"})
			}
		}
		row, err := q.CreateRegularization(ctx, store.CreateRegularizationParams{ID: ids.New(), TenantID: p.TenantID, EmployeeID: me.ID,
			WorkDate: in.Date, CheckInAt: inAt, CheckOutAt: outAt, Reason: in.Reason, Now: now})
		if err != nil {
			return mapErr(err)
		}
		approvalID, err := s.approvals.Start(ctx, tx, RequestType, row.ID, me.ID)
		if err != nil {
			return err
		}
		if err := s.audit.Record(ctx, tx, audit.Event{Action: "attendance.regularization_requested", EntityType: "regularization", EntityID: row.ID,
			Data: map[string]any{"date": in.Date.String()}}); err != nil {
			return err
		}
		out = Regularization{Row: row, EmployeeName: me.Name, ApprovalID: &approvalID}
		return nil
	})
	return out, err
}

// resolveTimes turns wall-clock minutes into instants for a shift date. On
// an overnight shift, a time before the shift's start (with a margin)
// belongs to the next day, and a check-out not after the check-in does too.
func resolveTimes(in RegularizationInput, sh *Shift, loc *time.Location) (inAt, outAt *time.Time) {
	nextDay := func(m int) bool {
		if !sh.Overnight() {
			return false
		}
		// Times between the end of the shift's morning half and its start
		// are evenings of the shift date; earlier ones are the next morning.
		return m < (sh.End+sh.Start)/2
	}
	resolve := func(m int, forceNext bool) *time.Time {
		d := in.Date
		if forceNext || nextDay(m) {
			d = d.AddDays(1)
		}
		t := at(d, m, loc)
		return &t
	}
	if in.InMinute != nil {
		inAt = resolve(*in.InMinute, false)
	}
	if in.OutMin != nil {
		outAt = resolve(*in.OutMin, false)
		if inAt != nil && !outAt.After(*inAt) {
			outAt = resolve(*in.OutMin, true)
		}
	}
	return inAt, outAt
}

// GetRegularization returns a request the caller may see.
func (s *Service) GetRegularization(ctx context.Context, id uuid.UUID) (out Regularization, err error) {
	err = s.tx(ctx, func(ctx context.Context, tx pgx.Tx, q *store.Queries, p authz.Principal) error {
		r, err := q.GetRegularization(ctx, id)
		if err != nil {
			return mapErr(err)
		}
		sc, err := s.people.Scope(ctx, tx, p)
		if err != nil {
			return err
		}
		if !s.policy.CanSeeAttendance(sc, r.EmployeeID) {
			return ErrNotFound
		}
		views, err := s.regViews(ctx, tx, []store.RegularizationRequest{r})
		if err != nil {
			return err
		}
		out = views[0]
		return nil
	})
	return out, err
}

// RegFilter narrows ListRegularizations.
type RegFilter struct {
	Team      bool
	Status    *string
	AfterDate *civil.Date
	AfterID   *uuid.UUID
	Limit     int
}

// ListRegularizations lists the caller's own requests, or their team's.
func (s *Service) ListRegularizations(ctx context.Context, f RegFilter) (out []Regularization, more bool, err error) {
	err = s.tx(ctx, func(ctx context.Context, tx pgx.Tx, q *store.Queries, p authz.Principal) error {
		sc, err := s.people.Scope(ctx, tx, p)
		if err != nil {
			return err
		}
		var empIDs []uuid.UUID
		switch {
		case f.Team && sc.All:
		case f.Team:
			for id := range sc.Reports {
				empIDs = append(empIDs, id)
			}
			if len(empIDs) == 0 {
				return nil
			}
		default:
			if sc.Self == nil {
				return ErrNoProfile
			}
			empIDs = []uuid.UUID{*sc.Self}
		}
		rows, err := q.ListRegularizations(ctx, store.ListRegularizationsParams{EmployeeIds: empIDs, Status: f.Status,
			AfterDate: f.AfterDate, AfterID: f.AfterID, RowLimit: int32(f.Limit + 1)})
		if err != nil {
			return err
		}
		if len(rows) > f.Limit {
			rows, more = rows[:f.Limit], true
		}
		out, err = s.regViews(ctx, tx, rows)
		return err
	})
	return out, more, err
}

func (s *Service) regViews(ctx context.Context, tx pgx.Tx, rows []store.RegularizationRequest) ([]Regularization, error) {
	empIDs := make([]uuid.UUID, 0, len(rows))
	for _, r := range rows {
		empIDs = append(empIDs, r.EmployeeID)
	}
	people, err := s.people.People(ctx, tx, empIDs)
	if err != nil {
		return nil, err
	}
	out := make([]Regularization, 0, len(rows))
	for _, r := range rows {
		inst, err := s.approvals.InstanceFor(ctx, tx, RequestType, r.ID)
		if err != nil {
			return nil, err
		}
		out = append(out, Regularization{Row: r, EmployeeName: people[r.EmployeeID].Name, ApprovalID: inst})
	}
	return out, nil
}

// CancelRegularization withdraws a pending request.
func (s *Service) CancelRegularization(ctx context.Context, id uuid.UUID) (out Regularization, err error) {
	err = s.tx(ctx, func(ctx context.Context, tx pgx.Tx, q *store.Queries, p authz.Principal) error {
		r, err := q.GetRegularizationForUpdate(ctx, id)
		if err != nil {
			return mapErr(err)
		}
		sc, err := s.people.Scope(ctx, tx, p)
		if err != nil {
			return err
		}
		if !s.policy.CanSeeAttendance(sc, r.EmployeeID) {
			return ErrNotFound
		}
		if !s.policy.CanCancelRegularization(p, sc, r.EmployeeID) {
			return problem.ErrForbidden
		}
		if r.Status != "pending" {
			return ErrNotPending
		}
		if err := s.approvals.Cancel(ctx, tx, RequestType, r.ID); err != nil {
			return err
		}
		r, err = q.SetRegularizationStatus(ctx, store.SetRegularizationStatusParams{ID: r.ID, Status: "cancelled", Now: s.clock.Now()})
		if err != nil {
			return err
		}
		if err := s.audit.Record(ctx, tx, audit.Event{Action: "attendance.regularization_cancelled", EntityType: "regularization", EntityID: r.ID}); err != nil {
			return err
		}
		views, err := s.regViews(ctx, tx, []store.RegularizationRequest{r})
		if err == nil {
			out = views[0]
		}
		return err
	})
	return out, err
}

// Approvals returns the callbacks the workflow engine calls.
func (s *Service) Approvals() ApprovalCallbacks { return ApprovalCallbacks{s} }

// ApprovalCallbacks apply the engine's decisions to regularizations.
type ApprovalCallbacks struct{ s *Service }

// OnApproved adds the requested check-ins and recomputes the day.
func (c ApprovalCallbacks) OnApproved(ctx context.Context, tx pgx.Tx, subjectID uuid.UUID) error {
	q := store.New(tx)
	r, err := q.GetRegularizationForUpdate(ctx, subjectID)
	if err != nil {
		return err
	}
	if r.Status != "pending" {
		return ErrNotPending
	}
	now := c.s.clock.Now()
	var by *uuid.UUID
	if p, ok := authz.FromContext(ctx); ok {
		by = &p.UserID
	}
	if _, err := q.SetRegularizationStatus(ctx, store.SetRegularizationStatusParams{ID: r.ID, Status: "approved", DecidedBy: by, DecidedAt: &now, Now: now}); err != nil {
		return err
	}
	for _, x := range []struct {
		at *time.Time
		in bool
	}{{r.CheckInAt, true}, {r.CheckOutAt, false}} {
		if x.at == nil {
			continue
		}
		if _, err := q.InsertCheckin(ctx, store.InsertCheckinParams{ID: ids.New(), TenantID: r.TenantID, EmployeeID: r.EmployeeID, Kind: kind(x.in),
			At: *x.at, Source: "regularization", RegularizationID: &r.ID, Now: now}); err != nil {
			return err
		}
	}
	person, err := c.s.people.Person(ctx, tx, r.EmployeeID)
	if err != nil {
		return err
	}
	l, err := c.s.newLoader(ctx, tx)
	if err != nil {
		return err
	}
	if _, err := c.s.recompute(ctx, l, person, r.WorkDate, r.WorkDate, now); err != nil {
		return err
	}
	return c.s.audit.Record(ctx, tx, audit.Event{Action: "attendance.regularization_approved", EntityType: "regularization", EntityID: r.ID})
}

// OnRejected records the rejection.
func (c ApprovalCallbacks) OnRejected(ctx context.Context, tx pgx.Tx, subjectID uuid.UUID, reason string) error {
	q := store.New(tx)
	r, err := q.GetRegularizationForUpdate(ctx, subjectID)
	if err != nil {
		return err
	}
	now := c.s.clock.Now()
	var by *uuid.UUID
	if p, ok := authz.FromContext(ctx); ok {
		by = &p.UserID
	}
	if _, err := q.SetRegularizationStatus(ctx, store.SetRegularizationStatusParams{ID: r.ID, Status: "rejected", DecisionNote: &reason,
		DecidedBy: by, DecidedAt: &now, Now: now}); err != nil {
		return err
	}
	return c.s.audit.Record(ctx, tx, audit.Event{Action: "attendance.regularization_rejected", EntityType: "regularization", EntityID: r.ID})
}

// Summary describes the request for approvers, with times in the
// employee's time zone.
func (c ApprovalCallbacks) Summary(ctx context.Context, tx pgx.Tx, subjectID uuid.UUID) (map[string]string, error) {
	q := store.New(tx)
	r, err := q.GetRegularization(ctx, subjectID)
	if err != nil {
		return nil, err
	}
	person, err := c.s.people.Person(ctx, tx, r.EmployeeID)
	if err != nil {
		return nil, err
	}
	l, err := c.s.newLoader(ctx, tx)
	if err != nil {
		return nil, err
	}
	b, err := l.branch(ctx, person, r.WorkDate, r.WorkDate)
	if err != nil {
		return nil, err
	}
	out := map[string]string{"date": r.WorkDate.String(), "reason": r.Reason, "time_zone": b.loc.String()}
	if r.CheckInAt != nil {
		out["check_in"] = r.CheckInAt.In(b.loc).Format("15:04")
	}
	if r.CheckOutAt != nil {
		out["check_out"] = r.CheckOutAt.In(b.loc).Format("15:04")
		if civil.In(*r.CheckOutAt, b.loc) != r.WorkDate {
			out["check_out_next_day"] = "true"
		}
	}
	return out, nil
}
