package attendance

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"

	"github.com/google/uuid"

	"github.com/sourcei/ringi/backend/internal/api"
	"github.com/sourcei/ringi/backend/internal/attendance/store"
	"github.com/sourcei/ringi/backend/internal/platform/civil"
	"github.com/sourcei/ringi/backend/internal/platform/page"
)

// Handler implements the attendance operations of api.StrictServerInterface.
type Handler struct{ svc *Service }

// NewHandler returns the attendance HTTP handler.
func NewHandler(s *Service) *Handler { return &Handler{svc: s} }

type dateCursor struct {
	D string    `json:"d"`
	I uuid.UUID `json:"i"`
}

func encodeCursor(d civil.Date, id uuid.UUID) *string {
	b, _ := json.Marshal(dateCursor{D: d.String(), I: id})
	s := base64.RawURLEncoding.EncodeToString(b)
	return &s
}

func decodeCursor(s *string) (*civil.Date, *uuid.UUID, error) {
	if s == nil || *s == "" {
		return nil, nil, nil
	}
	raw, err := base64.RawURLEncoding.DecodeString(*s)
	var c dateCursor
	if err != nil || json.Unmarshal(raw, &c) != nil {
		return nil, nil, page.ErrBadCursor
	}
	d, err := civil.Parse(c.D)
	if err != nil {
		return nil, nil, page.ErrBadCursor
	}
	return &d, &c.I, nil
}

func limitOf(l *int) int {
	if l == nil {
		return page.DefaultLimit
	}
	return min(max(*l, 1), page.MaxLimit)
}

func clockTime(m int) api.ClockTime { return fmt.Sprintf("%02d:%02d", m/60, m%60) }

// minutesOf parses HH:MM (the spec's pattern guarantees the shape).
func minutesOf(c api.ClockTime) int {
	var h, m int
	_, _ = fmt.Sscanf(c, "%d:%d", &h, &m)
	return h*60 + m
}

func orInt(p *int, def int) int {
	if p == nil {
		return def
	}
	return *p
}

// Shift types.

func shiftDTO(t store.ShiftType) api.ShiftType {
	return api.ShiftType{Id: t.ID, Name: t.Name, StartTime: clockTime(int(t.StartMinute)), EndTime: clockTime(int(t.EndMinute)),
		Overnight: t.EndMinute <= t.StartMinute, GraceMinutes: int(t.GraceMinutes), HalfDayMinutes: int(t.HalfDayMinutes),
		AbsentMinutes: int(t.AbsentMinutes), IsDefault: t.IsDefault, Active: t.Active}
}

func shiftInput(b *api.ShiftTypeInput) ShiftInput {
	return ShiftInput{Name: b.Name, StartMinute: minutesOf(b.StartTime), EndMinute: minutesOf(b.EndTime), GraceMinutes: orInt(b.GraceMinutes, 15),
		HalfDayMinutes: b.HalfDayMinutes, AbsentMinutes: orInt(b.AbsentMinutes, 0), IsDefault: b.IsDefault != nil && *b.IsDefault}
}

func (h *Handler) ListShiftTypes(ctx context.Context, r api.ListShiftTypesRequestObject) (api.ListShiftTypesResponseObject, error) {
	rows, err := h.svc.ListShifts(ctx, r.Params.IncludeArchived != nil && *r.Params.IncludeArchived)
	if err != nil {
		return nil, err
	}
	items := make([]api.ShiftType, 0, len(rows))
	for _, t := range rows {
		items = append(items, shiftDTO(t))
	}
	return api.ListShiftTypes200JSONResponse{Items: items}, nil
}

func (h *Handler) CreateShiftType(ctx context.Context, r api.CreateShiftTypeRequestObject) (api.CreateShiftTypeResponseObject, error) {
	t, err := h.svc.CreateShift(ctx, shiftInput(r.Body))
	if err != nil {
		return nil, err
	}
	return api.CreateShiftType201JSONResponse(shiftDTO(t)), nil
}

func (h *Handler) UpdateShiftType(ctx context.Context, r api.UpdateShiftTypeRequestObject) (api.UpdateShiftTypeResponseObject, error) {
	t, err := h.svc.UpdateShift(ctx, r.Id, shiftInput(r.Body))
	if err != nil {
		return nil, err
	}
	return api.UpdateShiftType200JSONResponse(shiftDTO(t)), nil
}

func (h *Handler) ArchiveShiftType(ctx context.Context, r api.ArchiveShiftTypeRequestObject) (api.ArchiveShiftTypeResponseObject, error) {
	if err := h.svc.ArchiveShift(ctx, r.Id); err != nil {
		return nil, err
	}
	return api.ArchiveShiftType204Response{}, nil
}

// Assignments.

func assignmentDTO(a Assignment) api.ShiftAssignment {
	return api.ShiftAssignment{Id: a.Row.ID, EmployeeId: a.Row.EmployeeID, EmployeeName: a.EmployeeName, ShiftTypeId: a.Row.ShiftTypeID,
		ShiftTypeName: a.ShiftName, EffectiveFrom: a.Row.EffectiveFrom.API(), EffectiveTo: civil.APIPtr(a.Row.EffectiveTo)}
}

func (h *Handler) ListShiftAssignments(ctx context.Context, r api.ListShiftAssignmentsRequestObject) (api.ListShiftAssignmentsResponseObject, error) {
	afterDate, afterID, err := decodeCursor(r.Params.Cursor)
	if err != nil {
		return nil, err
	}
	rows, more, err := h.svc.ListAssignments(ctx, AssignmentFilter{EmployeeID: r.Params.EmployeeId, ShiftTypeID: r.Params.ShiftTypeId,
		OnOrAfter: civil.FromAPIPtr(r.Params.OnOrAfter), AfterFrom: afterDate, AfterID: afterID, Limit: limitOf(r.Params.Limit)})
	if err != nil {
		return nil, err
	}
	out := api.ListShiftAssignments200JSONResponse{Items: make([]api.ShiftAssignment, 0, len(rows))}
	for _, a := range rows {
		out.Items = append(out.Items, assignmentDTO(a))
	}
	if more {
		last := rows[len(rows)-1].Row
		out.NextCursor = encodeCursor(last.EffectiveFrom, last.ID)
	}
	return out, nil
}

func (h *Handler) AssignShift(ctx context.Context, r api.AssignShiftRequestObject) (api.AssignShiftResponseObject, error) {
	rows, err := h.svc.Assign(ctx, RosterInput{EmployeeIDs: r.Body.EmployeeIds, ShiftTypeID: r.Body.ShiftTypeId,
		From: civil.FromAPI(r.Body.EffectiveFrom), To: civil.FromAPIPtr(r.Body.EffectiveTo)})
	if err != nil {
		return nil, err
	}
	out := api.AssignShift201JSONResponse{Items: make([]api.ShiftAssignment, 0, len(rows))}
	for _, a := range rows {
		out.Items = append(out.Items, assignmentDTO(a))
	}
	return out, nil
}

func (h *Handler) DeleteShiftAssignment(ctx context.Context, r api.DeleteShiftAssignmentRequestObject) (api.DeleteShiftAssignmentResponseObject, error) {
	if err := h.svc.RemoveAssignment(ctx, r.Id); err != nil {
		return nil, err
	}
	return api.DeleteShiftAssignment204Response{}, nil
}

// Check-ins.

func todayDTO(t Today) api.TodayAttendance {
	out := api.TodayAttendance{WorkDate: t.WorkDate.API(), TimeZone: t.TimeZone, CheckedIn: t.CheckedIn,
		ShiftStart: t.ShiftStart, ShiftEnd: t.ShiftEnd, Geofence: api.TodayAttendanceGeofenceNone}
	if t.Geofence {
		out.Geofence = api.TodayAttendanceGeofenceRequired
	}
	if t.Shift != nil {
		sh := shiftTypeDTO(t.Shift)
		out.Shift = &sh
		w := t.WorkedMinutes
		out.WorkedMinutes = &w
	}
	out.Checkins = checkinsDTO(t.Checkins)
	if t.OffReason != "" {
		r := api.TodayAttendanceOffReason(t.OffReason)
		out.OffReason = &r
	}
	if t.HolidayName != "" {
		out.HolidayName = &t.HolidayName
	}
	return out
}

func (h *Handler) GetMyCheckins(ctx context.Context, _ api.GetMyCheckinsRequestObject) (api.GetMyCheckinsResponseObject, error) {
	t, err := h.svc.MyToday(ctx)
	if err != nil {
		return nil, err
	}
	return api.GetMyCheckins200JSONResponse(todayDTO(t)), nil
}

func shiftTypeDTO(sh *Shift) api.ShiftType {
	return api.ShiftType{Id: sh.ID, Name: sh.Name, StartTime: clockTime(sh.Start), EndTime: clockTime(sh.End), Overnight: sh.Overnight(),
		GraceMinutes: sh.Grace, HalfDayMinutes: sh.HalfDay, AbsentMinutes: sh.Absent, Active: true}
}

func checkinsDTO(rows []store.Checkin) []api.Checkin {
	out := make([]api.Checkin, 0, len(rows))
	for _, c := range rows {
		var dist *int
		if c.DistanceM != nil {
			d := int(*c.DistanceM)
			dist = &d
		}
		out = append(out, api.Checkin{Id: c.ID, Kind: api.CheckinKind(c.Kind), At: c.At, Source: api.CheckinSource(c.Source),
			WithinGeofence: c.WithinGeofence, DistanceM: dist})
	}
	return out
}

// GetAttendanceDayDetail implements api.StrictServerInterface.
func (h *Handler) GetAttendanceDayDetail(ctx context.Context, r api.GetAttendanceDayDetailRequestObject) (api.GetAttendanceDayDetailResponseObject, error) {
	d, err := h.svc.DayDetail(ctx, r.Id, civil.FromAPI(r.Date))
	if err != nil {
		return nil, err
	}
	out := api.GetAttendanceDayDetail200JSONResponse{EmployeeId: d.Person.ID, EmployeeName: d.Person.Name, Date: d.Date.API(), TimeZone: d.TimeZone,
		ShiftStart: d.ShiftStart, ShiftEnd: d.ShiftEnd, Checkins: checkinsDTO(d.Checkins), Corrections: make([]api.Regularization, 0, len(d.Corrections))}
	if d.Day != nil {
		day := dayDTO(*d.Day)
		out.Day = &day
	}
	if d.Shift != nil {
		sh := shiftTypeDTO(d.Shift)
		out.Shift = &sh
	}
	for _, c := range d.Corrections {
		out.Corrections = append(out.Corrections, regDTO(c))
	}
	return out, nil
}

func (h *Handler) CheckIn(ctx context.Context, r api.CheckInRequestObject) (api.CheckInResponseObject, error) {
	t, err := h.svc.CheckIn(ctx, CheckinInput{In: r.Body.Kind == api.CheckinInputKindIn, Latitude: r.Body.Latitude, Longitude: r.Body.Longitude,
		AccuracyM: r.Body.AccuracyM})
	if err != nil {
		return nil, err
	}
	return api.CheckIn201JSONResponse(todayDTO(t)), nil
}

// Attendance days.

func dayDTO(d Day) api.AttendanceDay {
	out := api.AttendanceDay{Date: d.Row.WorkDate.API(), Status: api.AttendanceStatus(d.Row.Status), FirstIn: d.Row.FirstIn, LastOut: d.Row.LastOut,
		WorkedMinutes: int(d.Row.WorkedMinutes), LateMinutes: int(d.Row.LateMinutes), HalfDayLeave: d.Row.HalfDayLeave,
		HolidayName: d.Row.HolidayName, Regularized: d.Row.Regularized}
	if d.ShiftName != "" {
		out.ShiftName = &d.ShiftName
	}
	return out
}

func summaryDTO(days []Day) api.AttendanceSummary {
	s := summarize(days)
	return api.AttendanceSummary{Present: s.Counts[StatusPresent], Late: s.Counts[StatusLate], HalfDay: s.Counts[StatusHalfDay],
		Absent: s.Counts[StatusAbsent], OnLeave: s.Counts[StatusOnLeave], Holiday: s.Counts[StatusHoliday], WeeklyOff: s.Counts[StatusWeeklyOff],
		WorkedMinutes: s.WorkedMinutes}
}

func daysDTO(days []Day) []api.AttendanceDay {
	out := make([]api.AttendanceDay, 0, len(days))
	for _, d := range days {
		out = append(out, dayDTO(d))
	}
	return out
}

func (h *Handler) GetMyAttendance(ctx context.Context, r api.GetMyAttendanceRequestObject) (api.GetMyAttendanceResponseObject, error) {
	days, tz, err := h.svc.MyAttendance(ctx, civil.FromAPI(r.Params.From), civil.FromAPI(r.Params.To))
	if err != nil {
		return nil, err
	}
	return api.GetMyAttendance200JSONResponse{Items: daysDTO(days), Summary: summaryDTO(days), TimeZone: tz}, nil
}

func (h *Handler) ListAttendance(ctx context.Context, r api.ListAttendanceRequestObject) (api.ListAttendanceResponseObject, error) {
	pg, err := page.Parse(r.Params.Cursor, r.Params.Limit)
	if err != nil {
		return nil, err
	}
	rows, next, err := h.svc.TeamAttendance(ctx, TeamFilter{From: civil.FromAPI(r.Params.From), To: civil.FromAPI(r.Params.To),
		EmployeeID: r.Params.EmployeeId, DepartmentID: r.Params.DepartmentId, Page: pg})
	if err != nil {
		return nil, err
	}
	out := api.ListAttendance200JSONResponse{Items: make([]api.PersonAttendance, 0, len(rows)), NextCursor: next}
	for _, p := range rows {
		out.Items = append(out.Items, api.PersonAttendance{EmployeeId: p.Person.ID, EmployeeName: p.Person.Name, Days: daysDTO(p.Days), Summary: summaryDTO(p.Days)})
	}
	return out, nil
}

// GetTeamToday implements api.StrictServerInterface.
func (h *Handler) GetTeamToday(ctx context.Context, r api.GetTeamTodayRequestObject) (api.GetTeamTodayResponseObject, error) {
	pg, err := page.Parse(r.Params.Cursor, r.Params.Limit)
	if err != nil {
		return nil, err
	}
	res, err := h.svc.TeamToday(ctx, r.Params.DepartmentId, pg)
	if err != nil {
		return nil, err
	}
	out := api.GetTeamToday200JSONResponse{NextCursor: res.Next, Items: make([]api.TeamTodayPerson, 0, len(res.Items))}
	out.Counts.In, out.Counts.Out, out.Counts.NotIn = res.Counts[PresenceIn], res.Counts[PresenceOut], res.Counts[PresenceNotIn]
	out.Counts.OnLeave, out.Counts.Off = res.Counts[PresenceOnLeave], res.Counts[PresenceOff]
	for _, it := range res.Items {
		row := api.TeamTodayPerson{EmployeeId: it.Person.ID, EmployeeName: it.Person.Name, State: api.TeamTodayState(it.State)}
		if len(it.Today.Checkins) > 0 {
			row.Since = &it.Today.Checkins[0].At
		}
		if sh := it.Today.Shift; sh != nil {
			row.ShiftName, row.ShiftStart = &sh.Name, it.Today.ShiftStart
		}
		if it.Today.HolidayName != "" {
			row.HolidayName = &it.Today.HolidayName
		}
		if it.Today.HalfDayLeave {
			row.HalfDayLeave = &it.Today.HalfDayLeave
		}
		out.Items = append(out.Items, row)
	}
	return out, nil
}

// Regularizations.

func regDTO(v Regularization) api.Regularization {
	return api.Regularization{Id: v.Row.ID, EmployeeId: v.Row.EmployeeID, EmployeeName: v.EmployeeName, Date: v.Row.WorkDate.API(),
		CheckInAt: v.Row.CheckInAt, CheckOutAt: v.Row.CheckOutAt, Reason: v.Row.Reason, Status: api.LeaveRequestStatus(v.Row.Status),
		DecisionNote: v.Row.DecisionNote, ApprovalId: v.ApprovalID, CreatedAt: v.Row.CreatedAt}
}

func (h *Handler) RequestRegularization(ctx context.Context, r api.RequestRegularizationRequestObject) (api.RequestRegularizationResponseObject, error) {
	in := RegularizationInput{Date: civil.FromAPI(r.Body.Date), Reason: r.Body.Reason}
	if r.Body.CheckInTime != nil {
		m := minutesOf(*r.Body.CheckInTime)
		in.InMinute = &m
	}
	if r.Body.CheckOutTime != nil {
		m := minutesOf(*r.Body.CheckOutTime)
		in.OutMin = &m
	}
	v, err := h.svc.RequestRegularization(ctx, in)
	if err != nil {
		return nil, err
	}
	return api.RequestRegularization201JSONResponse(regDTO(v)), nil
}

func (h *Handler) GetRegularization(ctx context.Context, r api.GetRegularizationRequestObject) (api.GetRegularizationResponseObject, error) {
	v, err := h.svc.GetRegularization(ctx, r.Id)
	if err != nil {
		return nil, err
	}
	return api.GetRegularization200JSONResponse(regDTO(v)), nil
}

func (h *Handler) ListRegularizations(ctx context.Context, r api.ListRegularizationsRequestObject) (api.ListRegularizationsResponseObject, error) {
	afterDate, afterID, err := decodeCursor(r.Params.Cursor)
	if err != nil {
		return nil, err
	}
	f := RegFilter{Team: r.Params.Scope != nil && *r.Params.Scope == api.ListRegularizationsParamsScopeTeam, AfterDate: afterDate, AfterID: afterID,
		Limit: limitOf(r.Params.Limit)}
	if r.Params.Status != nil {
		st := string(*r.Params.Status)
		f.Status = &st
	}
	rows, more, err := h.svc.ListRegularizations(ctx, f)
	if err != nil {
		return nil, err
	}
	out := api.ListRegularizations200JSONResponse{Items: make([]api.Regularization, 0, len(rows))}
	for _, v := range rows {
		out.Items = append(out.Items, regDTO(v))
	}
	if more {
		last := rows[len(rows)-1].Row
		out.NextCursor = encodeCursor(last.WorkDate, last.ID)
	}
	return out, nil
}

func (h *Handler) CancelRegularization(ctx context.Context, r api.CancelRegularizationRequestObject) (api.CancelRegularizationResponseObject, error) {
	v, err := h.svc.CancelRegularization(ctx, r.Id)
	if err != nil {
		return nil, err
	}
	return api.CancelRegularization200JSONResponse(regDTO(v)), nil
}
