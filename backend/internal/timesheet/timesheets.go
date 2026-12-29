package timesheet

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/sourcei/ringi/backend/internal/platform/authz"
	"github.com/sourcei/ringi/backend/internal/platform/civil"
	"github.com/sourcei/ringi/backend/internal/platform/ids"
	"github.com/sourcei/ringi/backend/internal/platform/page"
	"github.com/sourcei/ringi/backend/internal/platform/problem"
	"github.com/sourcei/ringi/backend/internal/timesheet/store"
)

// Timesheet statuses. NotStarted is never stored: it is a week with no row.
const (
	StatusNotStarted = "not_started"
	StatusDraft      = "draft"
	StatusSubmitted  = "submitted"
	StatusApproved   = "approved"
	StatusRejected   = "rejected"
)

// Day warnings: logged time and attendance disagree.
const (
	WarnOnLeave       = "logged_on_leave"
	WarnOnHoliday     = "logged_on_holiday"
	WarnOnWeeklyOff   = "logged_on_weekly_off"
	WarnWhenAbsent    = "logged_when_absent"
	WarnOverAttended  = "more_than_attended"
	WarnNothingLogged = "nothing_logged"
)

// OverAttendedMargin is how far logged time may exceed attended time on a day
// before it is flagged.
const OverAttendedMargin = 30

// Summary is a week's status and totals.
type Summary struct {
	ID           *uuid.UUID
	EmployeeID   uuid.UUID
	EmployeeName string
	WeekStart    civil.Date
	Status       string
	Logged       int
	Billable     int
	Warnings     int
	SubmittedAt  *time.Time
	ApprovalID   *uuid.UUID
}

// Day is one day of a week: logged time beside attendance.
type Day struct {
	Date        civil.Date
	Logged      int
	AttStatus   *string
	Attended    *int
	HolidayName *string
	Warning     *string
}

// Sheet is a full timesheet.
type Sheet struct {
	Summary
	WeekEnd      civil.Date
	Entries      []store.ListEntriesRow
	Days         []Day
	DecisionNote *string
	DecidedAt    *time.Time
	// TodoTitles are the to-dos logged to each entry, keyed by entryKey.
	TodoTitles map[string][]string
}

func entryKey(taskID uuid.UUID, d civil.Date) string { return taskID.String() + "/" + d.String() }

// EntryInput is one cell of the week: a task, a day, minutes and a note.
type EntryInput struct {
	TaskID  uuid.UUID
	Date    civil.Date
	Minutes int
	Note    *string
}

func checkWeek(week civil.Date) error {
	if week.Weekday() != time.Monday {
		return ErrNotMonday
	}
	return nil
}

// warning compares a day's logged minutes with its attendance.
func warning(logged int, a *AttendanceDay) *string {
	if a == nil {
		return nil
	}
	var w string
	switch a.Status {
	case "on_leave":
		if logged > 0 {
			w = WarnOnLeave
		}
	case "holiday":
		if logged > 0 {
			w = WarnOnHoliday
		}
	case "weekly_off":
		if logged > 0 {
			w = WarnOnWeeklyOff
		}
	case "absent":
		if logged > 0 {
			w = WarnWhenAbsent
		}
	case "present", "late", "half_day":
		switch {
		case logged == 0:
			w = WarnNothingLogged
		case logged > a.WorkedMinutes+OverAttendedMargin:
			w = WarnOverAttended
		}
	}
	if w == "" {
		return nil
	}
	return &w
}

// weekData is what building summaries needs, loaded once for many sheets.
type weekData struct {
	entries    map[uuid.UUID][]store.ListEntriesRow
	latest     map[uuid.UUID]store.TimesheetSubmission
	attendance map[uuid.UUID][]AttendanceDay
	titles     map[uuid.UUID]map[string][]string
}

func (s *Service) load(ctx context.Context, tx pgx.Tx, q *store.Queries, sheets []store.Timesheet, employeeIDs []uuid.UUID, from, to civil.Date) (weekData, error) {
	w := weekData{entries: map[uuid.UUID][]store.ListEntriesRow{}, latest: map[uuid.UUID]store.TimesheetSubmission{}, titles: map[uuid.UUID]map[string][]string{}}
	sheetIDs := make([]uuid.UUID, 0, len(sheets))
	for _, t := range sheets {
		sheetIDs = append(sheetIDs, t.ID)
	}
	if len(sheetIDs) > 0 {
		rows, err := q.ListEntries(ctx, sheetIDs)
		if err != nil {
			return w, err
		}
		for _, e := range rows {
			w.entries[e.TimesheetID] = append(w.entries[e.TimesheetID], e)
		}
		subs, err := q.LatestSubmissions(ctx, sheetIDs)
		if err != nil {
			return w, err
		}
		for _, x := range subs {
			w.latest[x.TimesheetID] = x
		}
		titles, err := q.TodoTitlesForSheets(ctx, sheetIDs)
		if err != nil {
			return w, err
		}
		for _, x := range titles {
			m := w.titles[x.TimesheetID]
			if m == nil {
				m = map[string][]string{}
				w.titles[x.TimesheetID] = m
			}
			k := entryKey(x.TaskID, x.WorkDate)
			m[k] = append(m[k], x.Title)
		}
	}
	att, err := s.attendance.Days(ctx, tx, employeeIDs, from, to)
	if err != nil {
		return w, err
	}
	w.attendance = att
	return w, nil
}

// build assembles a week for one person; t is nil for a week not started.
func (s *Service) build(ctx context.Context, tx pgx.Tx, w weekData, person Person, week civil.Date, t *store.Timesheet) (Sheet, error) {
	sh := Sheet{Summary: Summary{EmployeeID: person.ID, EmployeeName: person.Name, WeekStart: week, Status: StatusNotStarted},
		WeekEnd: week.AddDays(6), Entries: []store.ListEntriesRow{}}
	logged := map[civil.Date]int{}
	if t != nil {
		id := t.ID
		sh.ID, sh.Status = &id, t.Status
		if e := w.entries[t.ID]; e != nil {
			sh.Entries = e
		}
		sh.TodoTitles = w.titles[t.ID]
		for _, e := range sh.Entries {
			logged[e.WorkDate] += int(e.Minutes)
			sh.Logged += int(e.Minutes)
			if e.Billable {
				sh.Billable += int(e.Minutes)
			}
		}
		if sub, ok := w.latest[t.ID]; ok {
			at := sub.SubmittedAt
			sh.SubmittedAt = &at
			if sub.Status == "approved" || sub.Status == "rejected" {
				sh.DecidedAt, sh.DecisionNote = sub.DecidedAt, sub.DecisionNote
			}
			inst, err := s.approvals.InstanceFor(ctx, tx, RequestType, sub.ID)
			if err != nil {
				return sh, err
			}
			sh.ApprovalID = inst
		}
	}
	att := map[civil.Date]*AttendanceDay{}
	for i, a := range w.attendance[person.ID] {
		att[a.Date] = &w.attendance[person.ID][i]
	}
	for i := range 7 {
		d := week.AddDays(i)
		day := Day{Date: d, Logged: logged[d]}
		if a := att[d]; a != nil {
			st, worked := a.Status, a.WorkedMinutes
			day.AttStatus, day.Attended, day.HolidayName = &st, &worked, a.HolidayName
			day.Warning = warning(day.Logged, a)
		}
		if day.Warning != nil {
			sh.Warnings++
		}
		sh.Days = append(sh.Days, day)
	}
	return sh, nil
}

func (s *Service) one(ctx context.Context, tx pgx.Tx, q *store.Queries, person Person, week civil.Date, t *store.Timesheet) (Sheet, error) {
	var sheets []store.Timesheet
	if t != nil {
		sheets = append(sheets, *t)
	}
	w, err := s.load(ctx, tx, q, sheets, []uuid.UUID{person.ID}, week, week.AddDays(6))
	if err != nil {
		return Sheet{}, err
	}
	return s.build(ctx, tx, w, person, week, t)
}

func optional(t store.Timesheet, err error) (*store.Timesheet, error) {
	if err != nil {
		if errors.Is(mapErr(err), ErrNotFound) {
			return nil, nil
		}
		return nil, err
	}
	return &t, nil
}

// MyTimesheet returns the caller's week.
func (s *Service) MyTimesheet(ctx context.Context, week civil.Date) (out Sheet, err error) {
	if err := checkWeek(week); err != nil {
		return out, err
	}
	err = s.tx(ctx, func(ctx context.Context, tx pgx.Tx, q *store.Queries, p authz.Principal) error {
		me, err := s.me(ctx, tx, p)
		if err != nil {
			return err
		}
		t, err := optional(q.GetTimesheetByWeek(ctx, store.GetTimesheetByWeekParams{EmployeeID: me.ID, WeekStart: week}))
		if err != nil {
			return err
		}
		out, err = s.one(ctx, tx, q, me, week, t)
		return err
	})
	return out, err
}

func (s *Service) today(ctx context.Context, tx pgx.Tx, employeeID uuid.UUID) (civil.Date, error) {
	loc, err := s.people.Location(ctx, tx, employeeID)
	if err != nil {
		return civil.Date{}, err
	}
	return civil.In(s.clock.Now(), loc), nil
}

func editable(status string) error {
	switch status {
	case StatusSubmitted:
		return ErrSubmitted
	case StatusApproved:
		return ErrApproved
	}
	return nil
}

// SaveMyTimesheet replaces the caller's entries for a week and leaves it as a
// draft.
func (s *Service) SaveMyTimesheet(ctx context.Context, week civil.Date, in []EntryInput) (out Sheet, err error) {
	if err := checkWeek(week); err != nil {
		return out, err
	}
	err = s.tx(ctx, func(ctx context.Context, tx pgx.Tx, q *store.Queries, p authz.Principal) error {
		me, err := s.me(ctx, tx, p)
		if err != nil {
			return err
		}
		now := s.clock.Now()
		t, err := optional(q.GetTimesheetByWeekForUpdate(ctx, store.GetTimesheetByWeekForUpdateParams{EmployeeID: me.ID, WeekStart: week}))
		if err != nil {
			return err
		}
		kept := map[uuid.UUID]bool{}
		if t != nil {
			if err := editable(t.Status); err != nil {
				return err
			}
			old, err := q.ListEntries(ctx, []uuid.UUID{t.ID})
			if err != nil {
				return err
			}
			for _, e := range old {
				kept[e.TaskID] = true
			}
		}
		today, err := s.today(ctx, tx, me.ID)
		if err != nil {
			return err
		}
		if err := s.validate(ctx, q, me, week, today, in, kept); err != nil {
			return err
		}
		if t == nil {
			row, err := q.CreateTimesheet(ctx, store.CreateTimesheetParams{ID: ids.New(), TenantID: p.TenantID, EmployeeID: me.ID, WeekStart: week, Now: now})
			if err != nil {
				return err
			}
			t = &row
		}
		if err := q.DeleteEntries(ctx, t.ID); err != nil {
			return err
		}
		total := 0
		for _, e := range in {
			total += e.Minutes
			if err := q.InsertEntry(ctx, store.InsertEntryParams{ID: ids.New(), TenantID: p.TenantID, TimesheetID: t.ID, TaskID: e.TaskID,
				WorkDate: e.Date, Minutes: int32(e.Minutes), Note: trimPtr(e.Note), Now: now}); err != nil {
				return err
			}
		}
		row, err := q.SetTimesheetStatus(ctx, store.SetTimesheetStatusParams{ID: t.ID, Status: StatusDraft, Now: now})
		if err != nil {
			return err
		}
		if err := s.record(ctx, tx, "saved", "timesheet", t.ID, map[string]any{"week_start": week.String(), "entries": len(in), "logged_minutes": total}); err != nil {
			return err
		}
		out, err = s.one(ctx, tx, q, me, week, &row)
		return err
	})
	return out, err
}

// validate checks the week's entries: dates in the week and not in the
// future, one entry per task and day, at most 24 hours a day, and tasks the
// person may log on (or already had in this week).
func (s *Service) validate(ctx context.Context, q *store.Queries, me Person, week, today civil.Date, in []EntryInput, kept map[uuid.UUID]bool) error {
	projects, err := s.memberProjects(ctx, q, me.ID)
	if err != nil {
		return err
	}
	allowed := map[uuid.UUID]bool{}
	for _, p := range projects {
		for _, t := range p.Tasks {
			allowed[t.ID] = true
		}
	}
	var errs []problem.FieldError
	seen := map[string]bool{}
	perDay := map[civil.Date]int{}
	for i, e := range in {
		f := func(name string) string { return fmt.Sprintf("entries.%d.%s", i, name) }
		switch {
		case e.Date.Before(week) || e.Date.After(week.AddDays(6)):
			errs = append(errs, problem.FieldError{Field: f("date"), Code: "outside_week"})
			continue
		case e.Date.After(today):
			errs = append(errs, problem.FieldError{Field: f("date"), Code: "must_be_past"})
			continue
		}
		if !allowed[e.TaskID] && !kept[e.TaskID] {
			errs = append(errs, problem.FieldError{Field: f("task_id"), Code: "not_allowed"})
			continue
		}
		k := e.TaskID.String() + e.Date.String()
		if seen[k] {
			errs = append(errs, problem.FieldError{Field: f("date"), Code: "duplicate"})
			continue
		}
		seen[k] = true
		perDay[e.Date] += e.Minutes
		if perDay[e.Date] > 24*60 {
			errs = append(errs, problem.FieldError{Field: f("minutes"), Code: "day_over_24_hours"})
		}
	}
	if len(errs) > 0 {
		return problem.Validation(errs...)
	}
	return nil
}

// SubmitMyTimesheet sends the caller's week for approval.
func (s *Service) SubmitMyTimesheet(ctx context.Context, week civil.Date) (out Sheet, err error) {
	if err := checkWeek(week); err != nil {
		return out, err
	}
	err = s.tx(ctx, func(ctx context.Context, tx pgx.Tx, q *store.Queries, p authz.Principal) error {
		me, err := s.me(ctx, tx, p)
		if err != nil {
			return err
		}
		t, err := optional(q.GetTimesheetByWeekForUpdate(ctx, store.GetTimesheetByWeekForUpdateParams{EmployeeID: me.ID, WeekStart: week}))
		if err != nil {
			return err
		}
		if t == nil {
			return ErrEmpty
		}
		if err := editable(t.Status); err != nil {
			return err
		}
		today, err := s.today(ctx, tx, me.ID)
		if err != nil {
			return err
		}
		if week.After(today) {
			return ErrFutureWeek
		}
		entries, err := q.ListEntries(ctx, []uuid.UUID{t.ID})
		if err != nil {
			return err
		}
		if len(entries) == 0 {
			return ErrEmpty
		}
		total := 0
		for _, e := range entries {
			total += int(e.Minutes)
		}
		now := s.clock.Now()
		sub, err := q.CreateSubmission(ctx, store.CreateSubmissionParams{ID: ids.New(), TenantID: p.TenantID, TimesheetID: t.ID,
			LoggedMinutes: int32(total), SubmittedBy: p.UserID, Now: now})
		if err != nil {
			return err
		}
		if _, err := s.approvals.Start(ctx, tx, RequestType, sub.ID, me.ID); err != nil {
			return err
		}
		row, err := q.SetTimesheetStatus(ctx, store.SetTimesheetStatusParams{ID: t.ID, Status: StatusSubmitted, Now: now})
		if err != nil {
			return err
		}
		if err := s.record(ctx, tx, "submitted", "timesheet", t.ID, map[string]any{"week_start": week.String(), "logged_minutes": total, "submission_id": sub.ID}); err != nil {
			return err
		}
		out, err = s.one(ctx, tx, q, me, week, &row)
		return err
	})
	return out, err
}

// WithdrawMyTimesheet takes a submitted week back to draft.
func (s *Service) WithdrawMyTimesheet(ctx context.Context, week civil.Date) (out Sheet, err error) {
	if err := checkWeek(week); err != nil {
		return out, err
	}
	err = s.tx(ctx, func(ctx context.Context, tx pgx.Tx, q *store.Queries, p authz.Principal) error {
		me, err := s.me(ctx, tx, p)
		if err != nil {
			return err
		}
		t, err := optional(q.GetTimesheetByWeekForUpdate(ctx, store.GetTimesheetByWeekForUpdateParams{EmployeeID: me.ID, WeekStart: week}))
		if err != nil {
			return err
		}
		if t == nil || t.Status != StatusSubmitted {
			return ErrNotSubmitted
		}
		sub, err := q.PendingSubmission(ctx, t.ID)
		if err != nil {
			return err
		}
		if err := s.approvals.Cancel(ctx, tx, RequestType, sub.ID); err != nil {
			return err
		}
		now := s.clock.Now()
		if _, err := q.DecideSubmission(ctx, store.DecideSubmissionParams{ID: sub.ID, Status: "withdrawn", DecidedBy: &p.UserID, Now: now}); err != nil {
			return err
		}
		row, err := q.SetTimesheetStatus(ctx, store.SetTimesheetStatusParams{ID: t.ID, Status: StatusDraft, Now: now})
		if err != nil {
			return err
		}
		if err := s.record(ctx, tx, "withdrawn", "timesheet", t.ID, map[string]any{"week_start": week.String(), "submission_id": sub.ID}); err != nil {
			return err
		}
		out, err = s.one(ctx, tx, q, me, week, &row)
		return err
	})
	return out, err
}

// GetTimesheet returns a saved timesheet to its owner, their managers or HR.
func (s *Service) GetTimesheet(ctx context.Context, id uuid.UUID) (out Sheet, err error) {
	err = s.tx(ctx, func(ctx context.Context, tx pgx.Tx, q *store.Queries, p authz.Principal) error {
		t, err := q.GetTimesheet(ctx, id)
		if err != nil {
			return err
		}
		sc, err := s.people.Scope(ctx, tx, p)
		if err != nil {
			return err
		}
		if !s.policy.CanSeeTimesheet(sc, t.EmployeeID) {
			return ErrNotFound
		}
		people, err := s.people.People(ctx, tx, []uuid.UUID{t.EmployeeID})
		if err != nil {
			return err
		}
		out, err = s.one(ctx, tx, q, people[t.EmployeeID], t.WeekStart, &t)
		return err
	})
	return out, err
}

// ListMyTimesheets lists the caller's saved weeks, newest first.
func (s *Service) ListMyTimesheets(ctx context.Context, pg page.Request) (out []Summary, next *string, err error) {
	err = s.tx(ctx, func(ctx context.Context, tx pgx.Tx, q *store.Queries, p authz.Principal) error {
		me, err := s.me(ctx, tx, p)
		if err != nil {
			return err
		}
		var afterWeek *civil.Date
		var afterID *uuid.UUID
		if pg.After != nil {
			d, err := civil.Parse(pg.After.Key)
			if err != nil {
				return page.ErrBadCursor
			}
			afterWeek, afterID = &d, &pg.After.ID
		}
		rows, err := q.ListEmployeeTimesheets(ctx, store.ListEmployeeTimesheetsParams{EmployeeID: me.ID, AfterWeek: afterWeek, AfterID: afterID, RowLimit: pg.Fetch()})
		if err != nil {
			return err
		}
		rows, next = page.Trim(pg, rows, func(t store.Timesheet) (string, uuid.UUID) { return t.WeekStart.String(), t.ID })
		if len(rows) == 0 {
			return nil
		}
		from, to := rows[len(rows)-1].WeekStart, rows[0].WeekStart.AddDays(6)
		w, err := s.load(ctx, tx, q, rows, []uuid.UUID{me.ID}, from, to)
		if err != nil {
			return err
		}
		for i := range rows {
			sh, err := s.build(ctx, tx, w, me, rows[i].WeekStart, &rows[i])
			if err != nil {
				return err
			}
			out = append(out, sh.Summary)
		}
		return nil
	})
	if out == nil {
		out = []Summary{}
	}
	return out, next, err
}

// TeamTimesheets lists the week's timesheets of the caller's reports, or of
// everyone for HR: people on an active project or with time saved that week.
func (s *Service) TeamTimesheets(ctx context.Context, week civil.Date, pg page.Request) (out []Summary, next *string, err error) {
	if err := checkWeek(week); err != nil {
		return nil, nil, err
	}
	err = s.tx(ctx, func(ctx context.Context, tx pgx.Tx, q *store.Queries, p authz.Principal) error {
		sc, err := s.people.Scope(ctx, tx, p)
		if err != nil {
			return err
		}
		if err := s.policy.CanListTeam(sc); err != nil {
			return err
		}
		var candidates []Person
		if sc.All {
			if candidates, err = s.people.Active(ctx, tx); err != nil {
				return err
			}
		} else {
			reportIDs := make([]uuid.UUID, 0, len(sc.Reports))
			for id := range sc.Reports {
				reportIDs = append(reportIDs, id)
			}
			m, err := s.people.People(ctx, tx, reportIDs)
			if err != nil {
				return err
			}
			for _, x := range m {
				candidates = append(candidates, x)
			}
		}
		candIDs := make([]uuid.UUID, 0, len(candidates))
		for _, c := range candidates {
			candIDs = append(candIDs, c.ID)
		}
		onProjects, err := q.EmployeesOnProjects(ctx, candIDs)
		if err != nil {
			return err
		}
		sheets, err := q.TimesheetsForWeek(ctx, store.TimesheetsForWeekParams{WeekStart: week, EmployeeIds: candIDs})
		if err != nil {
			return err
		}
		include := map[uuid.UUID]bool{}
		for _, id := range onProjects {
			include[id] = true
		}
		byEmployee := map[uuid.UUID]*store.Timesheet{}
		for i := range sheets {
			include[sheets[i].EmployeeID] = true
			byEmployee[sheets[i].EmployeeID] = &sheets[i]
		}
		var people []Person
		for _, c := range candidates {
			if include[c.ID] {
				people = append(people, c)
			}
		}
		key := func(x Person) string { return strings.ToLower(x.Name) }
		sort.Slice(people, func(i, j int) bool {
			if key(people[i]) != key(people[j]) {
				return key(people[i]) < key(people[j])
			}
			return people[i].ID.String() < people[j].ID.String()
		})
		if after := pg.After; after != nil {
			i := sort.Search(len(people), func(i int) bool {
				k := key(people[i])
				return k > after.Key || (k == after.Key && people[i].ID.String() > after.ID.String())
			})
			people = people[i:]
		}
		if len(people) > pg.Limit+1 {
			people = people[:pg.Limit+1]
		}
		people, next = page.Trim(pg, people, func(x Person) (string, uuid.UUID) { return key(x), x.ID })
		pageSheets := []store.Timesheet{}
		pageIDs := make([]uuid.UUID, 0, len(people))
		for _, x := range people {
			pageIDs = append(pageIDs, x.ID)
			if t := byEmployee[x.ID]; t != nil {
				pageSheets = append(pageSheets, *t)
			}
		}
		w, err := s.load(ctx, tx, q, pageSheets, pageIDs, week, week.AddDays(6))
		if err != nil {
			return err
		}
		for _, x := range people {
			sh, err := s.build(ctx, tx, w, x, week, byEmployee[x.ID])
			if err != nil {
				return err
			}
			out = append(out, sh.Summary)
		}
		return nil
	})
	if out == nil {
		out = []Summary{}
	}
	return out, next, err
}

// --- Approvals ---------------------------------------------------------------

// Approvals returns the callbacks the workflow engine calls.
func (s *Service) Approvals() ApprovalCallbacks { return ApprovalCallbacks{s} }

// ApprovalCallbacks apply the engine's decisions to submissions.
type ApprovalCallbacks struct{ s *Service }

func (c ApprovalCallbacks) decide(ctx context.Context, tx pgx.Tx, subjectID uuid.UUID, status string, note *string) error {
	q := store.New(tx)
	sub, err := q.GetSubmissionForUpdate(ctx, subjectID)
	if err != nil {
		return err
	}
	if sub.Status != "pending" {
		return ErrNotPending
	}
	now := c.s.clock.Now()
	var by *uuid.UUID
	if p, ok := authz.FromContext(ctx); ok {
		by = &p.UserID
	}
	if _, err := q.DecideSubmission(ctx, store.DecideSubmissionParams{ID: sub.ID, Status: status, DecidedBy: by, DecisionNote: note, Now: now}); err != nil {
		return err
	}
	if _, err := q.SetTimesheetStatus(ctx, store.SetTimesheetStatusParams{ID: sub.TimesheetID, Status: status, Now: now}); err != nil {
		return err
	}
	return c.s.record(ctx, tx, status, "timesheet", sub.TimesheetID, map[string]any{"submission_id": sub.ID})
}

// OnApproved locks the week.
func (c ApprovalCallbacks) OnApproved(ctx context.Context, tx pgx.Tx, subjectID uuid.UUID) error {
	return c.decide(ctx, tx, subjectID, StatusApproved, nil)
}

// OnRejected sends the week back to the employee with the reason.
func (c ApprovalCallbacks) OnRejected(ctx context.Context, tx pgx.Tx, subjectID uuid.UUID, reason string) error {
	return c.decide(ctx, tx, subjectID, StatusRejected, &reason)
}

// Summary describes the submission for approvers.
func (c ApprovalCallbacks) Summary(ctx context.Context, tx pgx.Tx, subjectID uuid.UUID) (map[string]string, error) {
	q := store.New(tx)
	sub, err := q.GetSubmission(ctx, subjectID)
	if err != nil {
		return nil, err
	}
	t, err := q.GetTimesheet(ctx, sub.TimesheetID)
	if err != nil {
		return nil, err
	}
	people, err := c.s.people.People(ctx, tx, []uuid.UUID{t.EmployeeID})
	if err != nil {
		return nil, err
	}
	sh, err := c.s.one(ctx, tx, q, people[t.EmployeeID], t.WeekStart, &t)
	if err != nil {
		return nil, err
	}
	projects := map[string]bool{}
	var names []string
	for _, e := range sh.Entries {
		if !projects[e.ProjectName] {
			projects[e.ProjectName] = true
			names = append(names, e.ProjectName)
		}
	}
	return map[string]string{
		"timesheet_id":     t.ID.String(),
		"week_start":       t.WeekStart.String(),
		"week_end":         sh.WeekEnd.String(),
		"logged_minutes":   strconv.Itoa(int(sub.LoggedMinutes)),
		"billable_minutes": strconv.Itoa(sh.Billable),
		"warnings":         strconv.Itoa(sh.Warnings),
		"projects":         strings.Join(names, ", "),
	}, nil
}

// --- Reports -----------------------------------------------------------------

// Totals are approved minutes for one person.
type Totals struct {
	Logged, Billable int64
}

// ApprovedTotals sums approved time per person over [from, to], within the
// caller's transaction. The caller has already checked who may see them.
func (s *Service) ApprovedTotals(ctx context.Context, tx pgx.Tx, employeeIDs []uuid.UUID, from, to civil.Date) (map[uuid.UUID]Totals, error) {
	rows, err := store.New(tx).ApprovedTotalsByEmployee(ctx, store.ApprovedTotalsByEmployeeParams{EmployeeIds: employeeIDs, FromDate: from, ToDate: to})
	if err != nil {
		return nil, err
	}
	out := make(map[uuid.UUID]Totals, len(rows))
	for _, r := range rows {
		out[r.EmployeeID] = Totals{Logged: r.LoggedMinutes, Billable: r.BillableMinutes}
	}
	return out, nil
}

// ProjectTotals sums approved time per project, in [from, to] and to date.
func (s *Service) ProjectTotals(ctx context.Context, tx pgx.Tx, from, to civil.Date) ([]store.ApprovedTotalsByProjectRow, error) {
	return store.New(tx).ApprovedTotalsByProject(ctx, store.ApprovedTotalsByProjectParams{FromDate: from, ToDate: to})
}
