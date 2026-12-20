package leave

import (
	"context"
	"fmt"
	"io"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/sourcei/ringi/backend/internal/audit"
	"github.com/sourcei/ringi/backend/internal/files"
	"github.com/sourcei/ringi/backend/internal/leave/store"
	"github.com/sourcei/ringi/backend/internal/notify"
	"github.com/sourcei/ringi/backend/internal/platform/authz"
	"github.com/sourcei/ringi/backend/internal/platform/civil"
	"github.com/sourcei/ringi/backend/internal/platform/ids"
	"github.com/sourcei/ringi/backend/internal/platform/problem"
)

// maxSpanDays caps one request's calendar length.
const maxSpanDays = 366

// RequestInput is a leave application.
type RequestInput struct {
	TypeID       uuid.UUID
	Span         Span
	Reason       *string
	AttachmentID *uuid.UUID
}

// Quote is what a request would cost.
type Quote struct {
	Amount             int64
	Days               []Day
	TracksBalance      bool
	AvailableBefore    *int64
	AvailableAfter     *int64
	AttachmentRequired bool
}

// checked is a validated application, ready to store.
type checked struct {
	me    Person
	ltype store.LeaveType
	rule  *store.LeavePolicyRule
	quote Quote
}

// validate applies every rule to an application by the caller. Problems that
// the quote screen should show (balance, attachment) are returned in the quote
// when quoting, and as errors when applying.
func (s *Service) validate(ctx context.Context, tx pgx.Tx, q *store.Queries, p authz.Principal, in RequestInput, applying bool) (checked, error) {
	var c checked
	me, err := s.me(ctx, tx, p)
	if err != nil {
		return c, err
	}
	c.me = me
	sp := in.Span
	if sp.End.Before(sp.Start) {
		return c, problem.Validation(problem.FieldError{Field: "end_date", Code: "before_start"})
	}
	if sp.Start.DaysUntil(sp.End) >= maxSpanDays {
		return c, problem.Validation(problem.FieldError{Field: "end_date", Code: "too_far"})
	}
	if sp.Start == sp.End && sp.StartHalf && sp.EndHalf {
		return c, problem.Validation(problem.FieldError{Field: "end_half", Code: "both_halves"})
	}
	today, err := s.today(ctx, tx)
	if err != nil {
		return c, err
	}
	if sp.Start.Before(today.AddDays(-30)) {
		return c, ErrPast
	}
	if sp.Start.Before(me.JoinedOn) || (me.LeftOn != nil && sp.End.After(*me.LeftOn)) {
		return c, problem.Validation(problem.FieldError{Field: "start_date", Code: "outside_employment"})
	}
	t, err := q.GetLeaveType(ctx, in.TypeID)
	if err != nil || t.ArchivedAt != nil {
		return c, problem.Validation(problem.FieldError{Field: "leave_type_id", Code: "invalid"})
	}
	c.ltype = t
	if !t.AllowHalfDay && (sp.StartHalf || sp.EndHalf) {
		return c, ErrNoHalfDay
	}
	if !eligible(t, me, sp.Start) {
		return c, ErrNotEligible
	}
	cal, _, err := s.calendarFor(ctx, tx, me, sp.Start, sp.End)
	if err != nil {
		return c, err
	}
	amount, days := cal.Count(sp)
	if amount == 0 {
		return c, ErrNoWorkingDays
	}
	c.quote = Quote{Amount: amount, Days: days, TracksBalance: t.TracksBalance}
	if t.AttachmentAfterDays != nil && amount > int64(*t.AttachmentAfterDays)*FullDay {
		c.quote.AttachmentRequired = true
	}
	rule, err := s.ruleFor(ctx, q, me, t.ID, sp.Start)
	if err != nil {
		return c, err
	}
	c.rule = rule
	if t.TracksBalance && rule == nil {
		return c, ErrNoPolicy
	}
	if rule != nil && rule.MaxConsecutiveDays != nil && amount > int64(*rule.MaxConsecutiveDays)*FullDay {
		return c, ErrTooLong
	}
	if t.TracksBalance {
		total, err := q.TotalBalance(ctx, store.TotalBalanceParams{EmployeeID: me.ID, LeaveTypeID: t.ID})
		if err != nil {
			return c, err
		}
		pending, err := q.PendingAmount(ctx, store.PendingAmountParams{EmployeeID: me.ID, LeaveTypeID: t.ID})
		if err != nil {
			return c, err
		}
		before, after := total-pending, total-pending-amount
		c.quote.AvailableBefore, c.quote.AvailableAfter = &before, &after
		if applying && after < 0 && !rule.AllowNegative {
			return c, ErrNoBalance
		}
	}
	if applying {
		if c.quote.AttachmentRequired && in.AttachmentID == nil {
			return c, ErrNeedsFile
		}
		if in.AttachmentID != nil {
			if err := s.files.CheckAttachable(ctx, tx, *in.AttachmentID, p.UserID, files.PurposeLeaveAttachment); err != nil {
				return c, err
			}
		}
		n, err := q.OverlappingRequests(ctx, store.OverlappingRequestsParams{EmployeeID: me.ID, FromDate: sp.Start, ToDate: sp.End})
		if err != nil {
			return c, err
		}
		if n > 0 {
			return c, ErrOverlap
		}
	}
	return c, nil
}

// QuoteLeave counts what an application would cost without submitting it.
func (s *Service) QuoteLeave(ctx context.Context, in RequestInput) (out Quote, err error) {
	err = s.tx(ctx, func(ctx context.Context, tx pgx.Tx, q *store.Queries, p authz.Principal) error {
		c, err := s.validate(ctx, tx, q, p, in, false)
		out = c.quote
		return err
	})
	return out, err
}

// Request is a leave request with display names.
type Request struct {
	Row          store.LeaveRequest
	EmployeeName string
	TypeName     string
	ApprovalID   *uuid.UUID
}

// Apply submits a leave application by the caller and starts its approval.
func (s *Service) Apply(ctx context.Context, in RequestInput) (out Request, err error) {
	if in.Reason != nil {
		r := strings.TrimSpace(*in.Reason)
		in.Reason = &r
		if r == "" {
			in.Reason = nil
		}
	}
	err = s.tx(ctx, func(ctx context.Context, tx pgx.Tx, q *store.Queries, p authz.Principal) error {
		c, err := s.validate(ctx, tx, q, p, in, true)
		if err != nil {
			return err
		}
		row, err := q.CreateLeaveRequest(ctx, store.CreateLeaveRequestParams{ID: ids.New(), TenantID: p.TenantID, EmployeeID: c.me.ID, LeaveTypeID: c.ltype.ID,
			StartDate: in.Span.Start, EndDate: in.Span.End, StartHalf: in.Span.StartHalf, EndHalf: in.Span.EndHalf, Amount: c.quote.Amount,
			Reason: in.Reason, AttachmentID: in.AttachmentID, Now: s.clock.Now()})
		if err != nil {
			return mapErr(err)
		}
		if err := s.audit.Record(ctx, tx, audit.Event{Action: "leave.requested", EntityType: "leave_request", EntityID: row.ID,
			Data: map[string]any{"leave_type_id": c.ltype.ID, "start": row.StartDate.String(), "end": row.EndDate.String(), "amount": row.Amount}}); err != nil {
			return err
		}
		approval, err := s.approvals.Start(ctx, tx, RequestType, row.ID, c.me.ID)
		if err != nil {
			return err
		}
		out = Request{Row: row, EmployeeName: c.me.Name, TypeName: c.ltype.Name, ApprovalID: &approval}
		return nil
	})
	return out, err
}

// Get returns a request the caller may see.
func (s *Service) Get(ctx context.Context, id uuid.UUID) (out Request, err error) {
	err = s.tx(ctx, func(ctx context.Context, tx pgx.Tx, q *store.Queries, p authz.Principal) error {
		row, err := q.GetLeaveRequest(ctx, id)
		if err != nil {
			return mapErr(err)
		}
		sc, err := s.people.Scope(ctx, tx, p)
		if err != nil {
			return err
		}
		if !s.policy.CanSeeRequest(sc, row.EmployeeID) {
			return ErrNotFound
		}
		views, err := s.views(ctx, tx, q, []store.LeaveRequest{row})
		if err != nil {
			return err
		}
		out = views[0]
		return nil
	})
	return out, err
}

func (s *Service) views(ctx context.Context, tx pgx.Tx, q *store.Queries, rows []store.LeaveRequest) ([]Request, error) {
	var empIDs []uuid.UUID
	for _, r := range rows {
		empIDs = append(empIDs, r.EmployeeID)
	}
	people, err := s.people.People(ctx, tx, empIDs)
	if err != nil {
		return nil, err
	}
	names, err := s.typeNames(ctx, q)
	if err != nil {
		return nil, err
	}
	out := make([]Request, 0, len(rows))
	for _, r := range rows {
		approval, err := s.approvals.InstanceFor(ctx, tx, RequestType, r.ID)
		if err != nil {
			return nil, err
		}
		out = append(out, Request{Row: r, EmployeeName: people[r.EmployeeID].Name, TypeName: names[r.LeaveTypeID], ApprovalID: approval})
	}
	return out, nil
}

// ListFilter selects requests.
type ListFilter struct {
	Team       bool
	Status     *string
	EmployeeID *uuid.UUID
	After      *LedgerCursor // start date and id
	Limit      int
}

// List returns the caller's own requests, or their team's.
func (s *Service) List(ctx context.Context, f ListFilter) (out []Request, more bool, err error) {
	err = s.tx(ctx, func(ctx context.Context, tx pgx.Tx, q *store.Queries, p authz.Principal) error {
		sc, err := s.people.Scope(ctx, tx, p)
		if err != nil {
			return err
		}
		var empIDs []uuid.UUID
		switch {
		case f.Team && sc.All:
			empIDs = nil // everyone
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
		if f.EmployeeID != nil {
			if !sc.Sees(*f.EmployeeID) {
				return nil
			}
			if f.Team || (sc.Self != nil && *sc.Self == *f.EmployeeID) {
				empIDs = []uuid.UUID{*f.EmployeeID}
			}
		}
		params := store.ListLeaveRequestsParams{EmployeeIds: empIDs, Status: f.Status, RowLimit: int32(f.Limit + 1)}
		if f.After != nil {
			params.AfterDate, params.AfterID = &f.After.Date, &f.After.ID
		}
		rows, err := q.ListLeaveRequests(ctx, params)
		if err != nil {
			return err
		}
		if len(rows) > f.Limit {
			rows, more = rows[:f.Limit], true
		}
		out, err = s.views(ctx, tx, q, rows)
		return err
	})
	return out, more, err
}

// Cancel withdraws pending leave or cancels approved leave, returning the
// days to the balance with a reversal entry.
func (s *Service) Cancel(ctx context.Context, id uuid.UUID) (out Request, err error) {
	err = s.tx(ctx, func(ctx context.Context, tx pgx.Tx, q *store.Queries, p authz.Principal) error {
		row, err := q.GetLeaveRequestForUpdate(ctx, id)
		if err != nil {
			return mapErr(err)
		}
		sc, err := s.people.Scope(ctx, tx, p)
		if err != nil {
			return err
		}
		right := s.policy.CancelRightFor(p, sc, row.EmployeeID)
		if right == CancelNone {
			if sc.Sees(row.EmployeeID) {
				return problem.ErrForbidden
			}
			return ErrNotFound
		}
		today, err := s.today(ctx, tx)
		if err != nil {
			return err
		}
		switch {
		case row.Status == "pending":
			if err := s.approvals.Cancel(ctx, tx, RequestType, row.ID); err != nil {
				return err
			}
		case row.Status == "approved" && (right == CancelAnything || today.Before(row.StartDate)):
			if _, err := q.InsertLedger(ctx, store.InsertLedgerParams{ID: ids.New(), TenantID: p.TenantID, EmployeeID: row.EmployeeID,
				LeaveTypeID: row.LeaveTypeID, EntryDate: row.StartDate, Kind: "taken_reversal", Amount: row.Amount, LeaveRequestID: &row.ID,
				CreatedBy: &p.UserID, Now: s.clock.Now()}); err != nil {
				return err
			}
			if err := s.notifyManager(ctx, tx, row); err != nil {
				return err
			}
		default:
			return ErrNotCancelable
		}
		now := s.clock.Now()
		row, err = q.SetLeaveStatus(ctx, store.SetLeaveStatusParams{ID: row.ID, Status: "cancelled", DecisionNote: row.DecisionNote,
			DecidedBy: row.DecidedBy, DecidedAt: row.DecidedAt, CancelledBy: &p.UserID, Now: now})
		if err != nil {
			return err
		}
		if err := s.audit.Record(ctx, tx, audit.Event{Action: "leave.cancelled", EntityType: "leave_request", EntityID: row.ID}); err != nil {
			return err
		}
		views, err := s.views(ctx, tx, q, []store.LeaveRequest{row})
		if err != nil {
			return err
		}
		out = views[0]
		return nil
	})
	return out, err
}

func (s *Service) notifyManager(ctx context.Context, tx pgx.Tx, r store.LeaveRequest) error {
	e, err := s.people.Person(ctx, tx, r.EmployeeID)
	if err != nil || e.ManagerID == nil {
		return err
	}
	m, err := s.people.Person(ctx, tx, *e.ManagerID)
	if err != nil || m.UserID == nil {
		return err
	}
	return s.notify.Notify(ctx, tx, notify.Notice{UserIDs: []uuid.UUID{*m.UserID}, Kind: "leave.cancelled", Link: "/leave/team",
		Data: map[string]string{"employee_name": e.Name, "start_date": r.StartDate.String(), "end_date": r.EndDate.String()}})
}

// Attachment opens a request's attachment for someone who may see it.
func (s *Service) Attachment(ctx context.Context, id uuid.UUID) (f files.File, body io.ReadCloser, err error) {
	err = s.tx(ctx, func(ctx context.Context, tx pgx.Tx, q *store.Queries, p authz.Principal) error {
		row, err := q.GetLeaveRequest(ctx, id)
		if err != nil {
			return mapErr(err)
		}
		sc, err := s.people.Scope(ctx, tx, p)
		if err != nil {
			return err
		}
		if !s.policy.CanSeeRequest(sc, row.EmployeeID) || row.AttachmentID == nil {
			return ErrNotFound
		}
		f, body, err = s.files.Open(ctx, tx, *row.AttachmentID)
		if err != nil {
			return err
		}
		return s.audit.Record(ctx, tx, audit.Event{Action: "leave.attachment_downloaded", EntityType: "leave_request", EntityID: id})
	})
	return f, body, err
}

// CalendarEntry is someone's leave in the team calendar.
type CalendarEntry struct {
	Row          store.LeaveRequest
	EmployeeName string
	TypeName     *string // only for managers and HR
}

// TeamCalendar returns leave overlapping [from, to] for the caller's team,
// plus holidays in the caller's own calendar.
func (s *Service) TeamCalendar(ctx context.Context, from, to civil.Date, deptID *uuid.UUID) (out []CalendarEntry, hols []HolidayInfo, err error) {
	if to.Before(from) || from.DaysUntil(to) > 92 {
		return nil, nil, problem.Validation(problem.FieldError{Field: "to", Code: "range_too_long"})
	}
	err = s.tx(ctx, func(ctx context.Context, tx pgx.Tx, q *store.Queries, p authz.Principal) error {
		sc, err := s.people.Scope(ctx, tx, p)
		if err != nil {
			return err
		}
		ids := map[uuid.UUID]bool{}
		var me *Person
		if sc.Self != nil {
			m, err := s.people.Person(ctx, tx, *sc.Self)
			if err != nil {
				return err
			}
			me = &m
			ids[m.ID] = true
			if m.ManagerID != nil { // peers and the manager
				ids[*m.ManagerID] = true
				peers, err := s.people.DirectReports(ctx, tx, *m.ManagerID)
				if err != nil {
					return err
				}
				for _, id := range peers {
					ids[id] = true
				}
			}
		}
		for id := range sc.Reports {
			ids[id] = true
		}
		var filter []uuid.UUID
		if !sc.All {
			for id := range ids {
				filter = append(filter, id)
			}
			if len(filter) == 0 {
				return nil
			}
		}
		rows, err := q.LeaveInRange(ctx, store.LeaveInRangeParams{EmployeeIds: filter, FromDate: from, ToDate: to})
		if err != nil {
			return err
		}
		var empIDs []uuid.UUID
		for _, r := range rows {
			empIDs = append(empIDs, r.EmployeeID)
		}
		people, err := s.people.People(ctx, tx, empIDs)
		if err != nil {
			return err
		}
		names, err := s.typeNames(ctx, q)
		if err != nil {
			return err
		}
		for _, r := range rows {
			person := people[r.EmployeeID]
			if deptID != nil && (person.DeptID == nil || *person.DeptID != *deptID) {
				continue
			}
			e := CalendarEntry{Row: r, EmployeeName: person.Name}
			if s.policy.CanSeeLeaveType(sc, r.EmployeeID) {
				n := names[r.LeaveTypeID]
				e.TypeName = &n
			}
			out = append(out, e)
		}
		if me != nil {
			_, hols, err = s.calendarFor(ctx, tx, *me, from, to)
		}
		return err
	})
	return out, hols, err
}

// Approvals returns the callbacks to register with the approval engine.
func (s *Service) Approvals() ApprovalCallbacks { return ApprovalCallbacks{s} }

// ApprovalCallbacks apply the engine's decisions to leave requests.
type ApprovalCallbacks struct{ s *Service }

// OnApproved marks the request approved and books the days in the ledger.
func (c ApprovalCallbacks) OnApproved(ctx context.Context, tx pgx.Tx, subjectID uuid.UUID) error {
	q := store.New(tx)
	r, err := q.GetLeaveRequestForUpdate(ctx, subjectID)
	if err != nil {
		return err
	}
	if r.Status != "pending" {
		return ErrNotCancelable
	}
	now := c.s.clock.Now()
	var by *uuid.UUID
	if p, ok := authz.FromContext(ctx); ok {
		by = &p.UserID
	}
	if _, err := q.SetLeaveStatus(ctx, store.SetLeaveStatusParams{ID: r.ID, Status: "approved", DecidedBy: by, DecidedAt: &now, Now: now}); err != nil {
		return err
	}
	if _, err := q.InsertLedger(ctx, store.InsertLedgerParams{ID: ids.New(), TenantID: r.TenantID, EmployeeID: r.EmployeeID, LeaveTypeID: r.LeaveTypeID,
		EntryDate: r.StartDate, Kind: "taken", Amount: -r.Amount, LeaveRequestID: &r.ID, CreatedBy: by, Now: now}); err != nil {
		return err
	}
	return c.s.audit.Record(ctx, tx, audit.Event{Action: "leave.approved", EntityType: "leave_request", EntityID: r.ID, Data: map[string]any{"amount": r.Amount}})
}

// OnRejected marks the request rejected with the reason.
func (c ApprovalCallbacks) OnRejected(ctx context.Context, tx pgx.Tx, subjectID uuid.UUID, reason string) error {
	q := store.New(tx)
	r, err := q.GetLeaveRequestForUpdate(ctx, subjectID)
	if err != nil {
		return err
	}
	now := c.s.clock.Now()
	var by *uuid.UUID
	if p, ok := authz.FromContext(ctx); ok {
		by = &p.UserID
	}
	if _, err := q.SetLeaveStatus(ctx, store.SetLeaveStatusParams{ID: r.ID, Status: "rejected", DecisionNote: &reason, DecidedBy: by, DecidedAt: &now, Now: now}); err != nil {
		return err
	}
	return c.s.audit.Record(ctx, tx, audit.Event{Action: "leave.rejected", EntityType: "leave_request", EntityID: r.ID})
}

// Summary describes the request for approvers and the approval timeline.
func (c ApprovalCallbacks) Summary(ctx context.Context, tx pgx.Tx, subjectID uuid.UUID) (map[string]string, error) {
	q := store.New(tx)
	r, err := q.GetLeaveRequest(ctx, subjectID)
	if err != nil {
		return nil, err
	}
	t, err := q.GetLeaveType(ctx, r.LeaveTypeID)
	if err != nil {
		return nil, err
	}
	out := map[string]string{
		"leave_type": t.Name, "start_date": r.StartDate.String(), "end_date": r.EndDate.String(),
		"days": fmt.Sprintf("%g", ToDays(r.Amount)), "has_attachment": fmt.Sprint(r.AttachmentID != nil),
		"leave_request_id": r.ID.String(),
	}
	if r.Reason != nil {
		out["reason"] = *r.Reason
	}
	if r.StartHalf {
		out["start_half"] = "true"
	}
	if r.EndHalf {
		out["end_half"] = "true"
	}
	return out, nil
}

// ApprovedSpan is approved leave, for other modules (attendance).
type ApprovedSpan struct {
	EmployeeID uuid.UUID
	Start, End civil.Date
	StartHalf  bool
	EndHalf    bool
}

// ApprovedBetween returns approved leave overlapping [from, to] for some
// employees, within the caller's transaction.
func (s *Service) ApprovedBetween(ctx context.Context, tx pgx.Tx, employeeIDs []uuid.UUID, from, to civil.Date) ([]ApprovedSpan, error) {
	rows, err := store.New(tx).LeaveInRange(ctx, store.LeaveInRangeParams{EmployeeIds: employeeIDs, FromDate: from, ToDate: to})
	if err != nil {
		return nil, err
	}
	out := make([]ApprovedSpan, 0, len(rows))
	for _, r := range rows {
		if r.Status == "approved" {
			out = append(out, ApprovedSpan{EmployeeID: r.EmployeeID, Start: r.StartDate, End: r.EndDate, StartHalf: r.StartHalf, EndHalf: r.EndHalf})
		}
	}
	return out, nil
}
