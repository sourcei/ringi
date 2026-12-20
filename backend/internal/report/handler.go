package report

import (
	"bytes"
	"context"
	"encoding/csv"
	"fmt"
	"strconv"
	"strings"

	"github.com/sourcei/ringi/backend/internal/api"
	"github.com/sourcei/ringi/backend/internal/platform/civil"
	"github.com/sourcei/ringi/backend/internal/platform/page"
)

// Handler implements the report operations of api.StrictServerInterface.
type Handler struct{ svc *Service }

// NewHandler returns the reports HTTP handler.
func NewHandler(s *Service) *Handler { return &Handler{svc: s} }

func filter(cursor *string, limit *int, csvOut bool) (Filter, error) {
	if csvOut {
		return Filter{All: true}, nil
	}
	pg, err := page.Parse(cursor, limit)
	return Filter{Page: pg}, err
}

func days(hundredths int64) float64 { return float64(hundredths) / 100 }

// formatDays writes hundredths of a day without float rounding: 1250 -> 12.5.
func formatDays(h int64) string {
	sign := ""
	if h < 0 {
		sign, h = "-", -h
	}
	whole, frac := h/100, h%100
	if frac == 0 {
		return sign + strconv.FormatInt(whole, 10)
	}
	return strings.TrimRight(fmt.Sprintf("%s%d.%02d", sign, whole, frac), "0")
}

// safeCell stops spreadsheet apps treating a value as a formula (CSV
// injection): names and codes come from users.
func safeCell(s string) string {
	if s != "" && strings.ContainsRune("=+-@\t\r", rune(s[0])) {
		return "'" + s
	}
	return s
}

func writeCSV(header []string, rows [][]string) (*bytes.Buffer, error) {
	var b bytes.Buffer
	b.WriteString("\uFEFF") // so spreadsheet apps read UTF-8 names correctly
	w := csv.NewWriter(&b)
	if err := w.Write(header); err != nil {
		return nil, err
	}
	for _, r := range rows {
		for i := range r {
			r[i] = safeCell(r[i])
		}
		if err := w.Write(r); err != nil {
			return nil, err
		}
	}
	w.Flush()
	return &b, w.Error()
}

func disposition(name string) *string {
	v := `attachment; filename="` + name + `"`
	return &v
}

// ReportLeaveBalances implements api.StrictServerInterface.
func (h *Handler) ReportLeaveBalances(ctx context.Context, r api.ReportLeaveBalancesRequestObject) (api.ReportLeaveBalancesResponseObject, error) {
	csvOut := r.Params.Format != nil && *r.Params.Format == api.ReportLeaveBalancesParamsFormatCsv
	f, err := filter(r.Params.Cursor, r.Params.Limit, csvOut)
	if err != nil {
		return nil, err
	}
	f.DepartmentID = r.Params.DepartmentId
	var asOf *civil.Date
	if r.Params.AsOf != nil {
		d := civil.FromAPI(*r.Params.AsOf)
		asOf = &d
	}
	on, rows, next, err := h.svc.LeaveBalances(ctx, f, asOf)
	if err != nil {
		return nil, err
	}
	if csvOut {
		out := make([][]string, 0, len(rows))
		for _, x := range rows {
			out = append(out, []string{x.Person.Code, x.Person.Name, x.Person.DepartmentName, x.TypeCode, x.TypeName,
				formatDays(x.Balance.Balance), formatDays(x.AccruedThisYear), formatDays(x.TakenThisYear), formatDays(x.Pending), formatDays(x.Avail)})
		}
		b, err := writeCSV([]string{"employee_code", "employee_name", "department", "leave_type_code", "leave_type", "balance", "accrued_this_year", "taken_this_year", "pending", "available"}, out)
		if err != nil {
			return nil, err
		}
		name := "leave-balances-" + on.String() + ".csv"
		return api.ReportLeaveBalances200TextcsvResponse{Body: b, ContentLength: int64(b.Len()), Headers: api.ReportLeaveBalances200ResponseHeaders{ContentDisposition: disposition(name)}}, nil
	}
	body := api.LeaveBalanceReport{AsOf: on.API(), NextCursor: next, Items: make([]api.LeaveBalanceRow, 0, len(rows))}
	for _, x := range rows {
		row := api.LeaveBalanceRow{EmployeeId: x.Person.ID, EmployeeCode: x.Person.Code, EmployeeName: x.Person.Name, LeaveTypeCode: x.TypeCode,
			LeaveTypeName: x.TypeName, Balance: days(x.Balance.Balance), AccruedThisYear: days(x.AccruedThisYear), TakenThisYear: days(x.TakenThisYear),
			Pending: days(x.Pending), Available: days(x.Avail)}
		if x.Person.DepartmentName != "" {
			row.DepartmentName = &x.Person.DepartmentName
		}
		body.Items = append(body.Items, row)
	}
	return api.ReportLeaveBalances200JSONResponse{Body: body}, nil
}

// ReportAttendanceSummary implements api.StrictServerInterface.
func (h *Handler) ReportAttendanceSummary(ctx context.Context, r api.ReportAttendanceSummaryRequestObject) (api.ReportAttendanceSummaryResponseObject, error) {
	csvOut := r.Params.Format != nil && *r.Params.Format == api.ReportAttendanceSummaryParamsFormatCsv
	f, err := filter(r.Params.Cursor, r.Params.Limit, csvOut)
	if err != nil {
		return nil, err
	}
	f.DepartmentID = r.Params.DepartmentId
	from, to := civil.FromAPI(r.Params.From), civil.FromAPI(r.Params.To)
	rows, next, err := h.svc.AttendanceTotals(ctx, f, from, to)
	if err != nil {
		return nil, err
	}
	if csvOut {
		out := make([][]string, 0, len(rows))
		itoa := strconv.Itoa
		for _, x := range rows {
			out = append(out, []string{x.Person.Code, x.Person.Name, x.Person.DepartmentName, itoa(x.Present), itoa(x.Late), itoa(x.HalfDay),
				itoa(x.Absent), itoa(x.OnLeave), itoa(x.Holiday), itoa(x.WeeklyOff), itoa(x.WorkedMinutes)})
		}
		b, err := writeCSV([]string{"employee_code", "employee_name", "department", "present", "late", "half_day", "absent", "on_leave", "holiday", "weekly_off", "worked_minutes"}, out)
		if err != nil {
			return nil, err
		}
		name := "attendance-" + from.String() + "-to-" + to.String() + ".csv"
		return api.ReportAttendanceSummary200TextcsvResponse{Body: b, ContentLength: int64(b.Len()), Headers: api.ReportAttendanceSummary200ResponseHeaders{ContentDisposition: disposition(name)}}, nil
	}
	body := api.AttendanceReport{From: r.Params.From, To: r.Params.To, NextCursor: next, Items: make([]api.AttendanceReportRow, 0, len(rows))}
	for _, x := range rows {
		row := api.AttendanceReportRow{EmployeeId: x.Person.ID, EmployeeCode: x.Person.Code, EmployeeName: x.Person.Name,
			Summary: api.AttendanceSummary{Present: x.Present, Late: x.Late, HalfDay: x.HalfDay, Absent: x.Absent, OnLeave: x.OnLeave,
				Holiday: x.Holiday, WeeklyOff: x.WeeklyOff, WorkedMinutes: x.WorkedMinutes}}
		if x.Person.DepartmentName != "" {
			row.DepartmentName = &x.Person.DepartmentName
		}
		body.Items = append(body.Items, row)
	}
	return api.ReportAttendanceSummary200JSONResponse{Body: body}, nil
}
