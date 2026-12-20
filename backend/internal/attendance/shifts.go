package attendance

import (
	"context"
	"net/http"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/sourcei/ringi/backend/internal/attendance/store"
	"github.com/sourcei/ringi/backend/internal/audit"
	"github.com/sourcei/ringi/backend/internal/platform/authz"
	"github.com/sourcei/ringi/backend/internal/platform/civil"
	"github.com/sourcei/ringi/backend/internal/platform/db"
	"github.com/sourcei/ringi/backend/internal/platform/ids"
	"github.com/sourcei/ringi/backend/internal/platform/problem"
)

// ShiftInput creates or updates a shift type. Times are minutes after
// midnight.
type ShiftInput struct {
	Name           string
	StartMinute    int
	EndMinute      int
	GraceMinutes   int
	HalfDayMinutes int
	AbsentMinutes  int
	IsDefault      bool
}

func (in ShiftInput) validate() error {
	var errs []problem.FieldError
	if in.StartMinute == in.EndMinute {
		errs = append(errs, problem.FieldError{Field: "end_time", Code: "same_as_start"})
	}
	length := (&Shift{Start: in.StartMinute, End: in.EndMinute}).Minutes()
	if in.HalfDayMinutes > length {
		errs = append(errs, problem.FieldError{Field: "half_day_minutes", Code: "longer_than_shift"})
	}
	if in.AbsentMinutes > in.HalfDayMinutes {
		errs = append(errs, problem.FieldError{Field: "absent_minutes", Code: "more_than_half_day"})
	}
	if len(errs) > 0 {
		return problem.Validation(errs...)
	}
	return nil
}

// ListShifts returns shift types; everyone can read them (the check-in
// screen shows the shift's name and times).
func (s *Service) ListShifts(ctx context.Context, includeArchived bool) (out []store.ShiftType, err error) {
	err = s.tx(ctx, func(ctx context.Context, _ pgx.Tx, q *store.Queries, _ authz.Principal) error {
		out, err = q.ListShiftTypes(ctx, includeArchived)
		return err
	})
	return out, err
}

// CreateShift adds a shift type.
func (s *Service) CreateShift(ctx context.Context, in ShiftInput) (out store.ShiftType, err error) {
	if err := in.validate(); err != nil {
		return out, err
	}
	err = s.tx(ctx, func(ctx context.Context, tx pgx.Tx, q *store.Queries, p authz.Principal) error {
		if err := s.policy.CanManageShifts(p); err != nil {
			return err
		}
		now := s.clock.Now()
		out, err = q.CreateShiftType(ctx, store.CreateShiftTypeParams{ID: ids.New(), TenantID: p.TenantID, Name: strings.TrimSpace(in.Name),
			StartMinute: int16(in.StartMinute), EndMinute: int16(in.EndMinute), GraceMinutes: int16(in.GraceMinutes),
			HalfDayMinutes: int16(in.HalfDayMinutes), AbsentMinutes: int16(in.AbsentMinutes), IsDefault: false, Now: now})
		if err != nil {
			return mapErr(err)
		}
		if in.IsDefault {
			if out, err = s.makeDefault(ctx, q, out, in); err != nil {
				return err
			}
		}
		return s.audit.Record(ctx, tx, audit.Event{Action: "shift_type.created", EntityType: "shift_type", EntityID: out.ID, Data: map[string]any{"name": out.Name}})
	})
	return out, err
}

func (s *Service) makeDefault(ctx context.Context, q *store.Queries, t store.ShiftType, in ShiftInput) (store.ShiftType, error) {
	now := s.clock.Now()
	if err := q.ClearDefaultShift(ctx, store.ClearDefaultShiftParams{KeepID: t.ID, Now: now}); err != nil {
		return t, err
	}
	out, err := q.UpdateShiftType(ctx, store.UpdateShiftTypeParams{ID: t.ID, Name: t.Name, StartMinute: t.StartMinute, EndMinute: t.EndMinute,
		GraceMinutes: t.GraceMinutes, HalfDayMinutes: t.HalfDayMinutes, AbsentMinutes: t.AbsentMinutes, IsDefault: in.IsDefault, Now: now})
	return out, mapErr(err)
}

// UpdateShift changes a shift type. Already computed days keep their status.
func (s *Service) UpdateShift(ctx context.Context, id uuid.UUID, in ShiftInput) (out store.ShiftType, err error) {
	if err := in.validate(); err != nil {
		return out, err
	}
	err = s.tx(ctx, func(ctx context.Context, tx pgx.Tx, q *store.Queries, p authz.Principal) error {
		if err := s.policy.CanManageShifts(p); err != nil {
			return err
		}
		now := s.clock.Now()
		if in.IsDefault {
			if err := q.ClearDefaultShift(ctx, store.ClearDefaultShiftParams{KeepID: id, Now: now}); err != nil {
				return err
			}
		}
		out, err = q.UpdateShiftType(ctx, store.UpdateShiftTypeParams{ID: id, Name: strings.TrimSpace(in.Name), StartMinute: int16(in.StartMinute),
			EndMinute: int16(in.EndMinute), GraceMinutes: int16(in.GraceMinutes), HalfDayMinutes: int16(in.HalfDayMinutes),
			AbsentMinutes: int16(in.AbsentMinutes), IsDefault: in.IsDefault, Now: now})
		if err != nil {
			return mapErr(err)
		}
		return s.audit.Record(ctx, tx, audit.Event{Action: "shift_type.updated", EntityType: "shift_type", EntityID: id})
	})
	return out, err
}

// ArchiveShift stops a shift type being assigned.
func (s *Service) ArchiveShift(ctx context.Context, id uuid.UUID) error {
	return s.tx(ctx, func(ctx context.Context, tx pgx.Tx, q *store.Queries, p authz.Principal) error {
		if err := s.policy.CanManageShifts(p); err != nil {
			return err
		}
		t, err := q.GetShiftType(ctx, id)
		if err != nil {
			return mapErr(err)
		}
		if t.IsDefault {
			return ErrDefaultArchive
		}
		if _, err := q.ArchiveShiftType(ctx, store.ArchiveShiftTypeParams{ID: id, Now: s.clock.Now()}); err != nil {
			return mapErr(err)
		}
		return s.audit.Record(ctx, tx, audit.Event{Action: "shift_type.archived", EntityType: "shift_type", EntityID: id})
	})
}

// RosterInput puts people on a shift from a date.
type RosterInput struct {
	EmployeeIDs []uuid.UUID
	ShiftTypeID uuid.UUID
	From        civil.Date
	To          *civil.Date
}

// Assignment is a shift assignment with display names.
type Assignment struct {
	Row          store.ShiftAssignment
	EmployeeName string
	ShiftName    string
}

// Assign creates shift assignments. An open-ended assignment already in
// effect ends the day before the new one; other overlaps are rejected.
func (s *Service) Assign(ctx context.Context, in RosterInput) (out []Assignment, err error) {
	if in.To != nil && in.To.Before(in.From) {
		return nil, problem.Validation(problem.FieldError{Field: "effective_to", Code: "before_start"})
	}
	err = s.tx(ctx, func(ctx context.Context, tx pgx.Tx, q *store.Queries, p authz.Principal) error {
		if err := s.policy.CanManageShifts(p); err != nil {
			return err
		}
		t, err := q.GetShiftType(ctx, in.ShiftTypeID)
		if err != nil || !t.Active {
			return problem.Validation(problem.FieldError{Field: "shift_type_id", Code: "invalid"})
		}
		people, err := s.people.People(ctx, tx, in.EmployeeIDs)
		if err != nil {
			return err
		}
		now := s.clock.Now()
		seen := map[uuid.UUID]bool{}
		for _, id := range in.EmployeeIDs {
			person, ok := people[id]
			if !ok {
				return problem.Validation(problem.FieldError{Field: "employee_ids", Code: "invalid"})
			}
			if seen[id] {
				continue
			}
			seen[id] = true
			if open, err := q.OpenAssignmentBefore(ctx, store.OpenAssignmentBeforeParams{EmployeeID: id, FromDate: in.From}); err == nil {
				if _, err := q.EndShiftAssignment(ctx, store.EndShiftAssignmentParams{ID: open.ID, EffectiveTo: in.From.AddDays(-1)}); err != nil {
					return err
				}
			} else if !db.IsNoRows(err) {
				return err
			}
			row, err := q.InsertShiftAssignment(ctx, store.InsertShiftAssignmentParams{ID: ids.New(), TenantID: p.TenantID, EmployeeID: id,
				ShiftTypeID: t.ID, EffectiveFrom: in.From, EffectiveTo: in.To, CreatedBy: &p.UserID, Now: now})
			if err != nil {
				return mapErr(err)
			}
			out = append(out, Assignment{Row: row, EmployeeName: person.Name, ShiftName: t.Name})
			if err := s.audit.Record(ctx, tx, audit.Event{Action: "shift.assigned", EntityType: "shift_assignment", EntityID: row.ID,
				Data: map[string]any{"employee_id": id, "shift_type_id": t.ID, "from": in.From.String()}}); err != nil {
				return err
			}
		}
		return nil
	})
	return out, err
}

// AssignmentFilter narrows ListAssignments.
type AssignmentFilter struct {
	EmployeeID  *uuid.UUID
	ShiftTypeID *uuid.UUID
	OnOrAfter   *civil.Date
	AfterFrom   *civil.Date
	AfterID     *uuid.UUID
	Limit       int
}

// ListAssignments lists assignments in effect on or after a date (HR).
func (s *Service) ListAssignments(ctx context.Context, f AssignmentFilter) (out []Assignment, more bool, err error) {
	err = s.tx(ctx, func(ctx context.Context, tx pgx.Tx, q *store.Queries, p authz.Principal) error {
		if err := s.policy.CanManageShifts(p); err != nil {
			return err
		}
		on := f.OnOrAfter
		if on == nil {
			loc, err := s.tenants.Location(ctx, tx)
			if err != nil {
				return err
			}
			today := civil.In(s.clock.Now(), loc)
			on = &today
		}
		rows, err := q.ListShiftAssignments(ctx, store.ListShiftAssignmentsParams{OnOrAfter: *on, EmployeeID: f.EmployeeID, ShiftTypeID: f.ShiftTypeID,
			AfterFrom: f.AfterFrom, AfterID: f.AfterID, RowLimit: int32(f.Limit + 1)})
		if err != nil {
			return err
		}
		if len(rows) > f.Limit {
			rows, more = rows[:f.Limit], true
		}
		out, err = s.assignmentViews(ctx, tx, q, rows)
		return err
	})
	return out, more, err
}

func (s *Service) assignmentViews(ctx context.Context, tx pgx.Tx, q *store.Queries, rows []store.ShiftAssignment) ([]Assignment, error) {
	empIDs := make([]uuid.UUID, 0, len(rows))
	for _, r := range rows {
		empIDs = append(empIDs, r.EmployeeID)
	}
	people, err := s.people.People(ctx, tx, empIDs)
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
	out := make([]Assignment, 0, len(rows))
	for _, r := range rows {
		out = append(out, Assignment{Row: r, EmployeeName: people[r.EmployeeID].Name, ShiftName: names[r.ShiftTypeID]})
	}
	return out, nil
}

// RemoveAssignment deletes an assignment that hasn't started, or ends a
// running one today.
func (s *Service) RemoveAssignment(ctx context.Context, id uuid.UUID) error {
	return s.tx(ctx, func(ctx context.Context, tx pgx.Tx, q *store.Queries, p authz.Principal) error {
		if err := s.policy.CanManageShifts(p); err != nil {
			return err
		}
		a, err := q.GetShiftAssignment(ctx, id)
		if err != nil {
			return mapErr(err)
		}
		loc, err := s.tenants.Location(ctx, tx)
		if err != nil {
			return err
		}
		today := civil.In(s.clock.Now(), loc)
		action := "shift.unassigned"
		switch {
		case a.EffectiveFrom.After(today):
			err = q.DeleteShiftAssignment(ctx, id)
		case a.EffectiveTo == nil || a.EffectiveTo.After(today):
			action = "shift.ended"
			_, err = q.EndShiftAssignment(ctx, store.EndShiftAssignmentParams{ID: id, EffectiveTo: today})
		default:
			return problem.New(http.StatusConflict, "assignment_ended", "This assignment has already ended")
		}
		if err != nil {
			return mapErr(err)
		}
		return s.audit.Record(ctx, tx, audit.Event{Action: action, EntityType: "shift_assignment", EntityID: id})
	})
}
