package leave

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"mime"

	"github.com/google/uuid"

	"github.com/sourcei/ringi/backend/internal/api"
	"github.com/sourcei/ringi/backend/internal/leave/store"
	"github.com/sourcei/ringi/backend/internal/platform/civil"
	"github.com/sourcei/ringi/backend/internal/platform/page"
)

// Handler implements the leave operations of api.StrictServerInterface.
type Handler struct{ svc *Service }

// NewHandler returns the leave HTTP handler.
func NewHandler(s *Service) *Handler { return &Handler{svc: s} }

// Cursors encode (date, id) keyset positions.
type cursor struct {
	D string    `json:"d"`
	I uuid.UUID `json:"i"`
}

func encodeCursor(d civil.Date, id uuid.UUID) *string {
	b, _ := json.Marshal(cursor{D: d.String(), I: id})
	s := base64.RawURLEncoding.EncodeToString(b)
	return &s
}

func decodeCursor(s *string) (*LedgerCursor, error) {
	if s == nil || *s == "" {
		return nil, nil
	}
	raw, err := base64.RawURLEncoding.DecodeString(*s)
	var c cursor
	if err != nil || json.Unmarshal(raw, &c) != nil {
		return nil, page.ErrBadCursor
	}
	d, err := civil.Parse(c.D)
	if err != nil {
		return nil, page.ErrBadCursor
	}
	return &LedgerCursor{Date: d, ID: c.I}, nil
}

func limitOf(l *int) int {
	if l == nil {
		return page.DefaultLimit
	}
	return min(max(*l, 1), page.MaxLimit)
}

func i32(p *int) *int32 {
	if p == nil {
		return nil
	}
	v := int32(*p)
	return &v
}

func intp(p *int32) *int {
	if p == nil {
		return nil
	}
	v := int(*p)
	return &v
}

func orTrue(b *bool) bool  { return b == nil || *b }
func orFalse(b *bool) bool { return b != nil && *b }

// Types.

func typeDTO(t store.LeaveType) api.LeaveType {
	out := api.LeaveType{Id: t.ID, Code: t.Code, Name: t.Name, Paid: t.Paid, AllowHalfDay: t.AllowHalfDay, TracksBalance: t.TracksBalance,
		AttachmentAfterDays: intp(t.AttachmentAfterDays), MinTenureDays: int(t.MinTenureDays), Archived: t.ArchivedAt != nil}
	if t.EligibleGender != nil {
		g := api.Gender(*t.EligibleGender)
		out.EligibleGender = &g
	}
	return out
}

func typeInput(b *api.LeaveTypeInput) TypeInput {
	in := TypeInput{Code: b.Code, Name: b.Name, Paid: b.Paid, AllowHalfDay: orTrue(b.AllowHalfDay), TracksBalance: orTrue(b.TracksBalance),
		AttachmentAfterDays: i32(b.AttachmentAfterDays)}
	if b.MinTenureDays != nil {
		in.MinTenureDays = int32(*b.MinTenureDays)
	}
	if b.EligibleGender != nil {
		g := string(*b.EligibleGender)
		in.EligibleGender = &g
	}
	return in
}

func (h *Handler) ListLeaveTypes(ctx context.Context, r api.ListLeaveTypesRequestObject) (api.ListLeaveTypesResponseObject, error) {
	rows, err := h.svc.ListTypes(ctx, orFalse(r.Params.IncludeArchived))
	if err != nil {
		return nil, err
	}
	items := make([]api.LeaveType, 0, len(rows))
	for _, t := range rows {
		items = append(items, typeDTO(t))
	}
	return api.ListLeaveTypes200JSONResponse{Items: items}, nil
}

func (h *Handler) CreateLeaveType(ctx context.Context, r api.CreateLeaveTypeRequestObject) (api.CreateLeaveTypeResponseObject, error) {
	t, err := h.svc.CreateType(ctx, typeInput(r.Body))
	if err != nil {
		return nil, err
	}
	return api.CreateLeaveType201JSONResponse(typeDTO(t)), nil
}

func (h *Handler) UpdateLeaveType(ctx context.Context, r api.UpdateLeaveTypeRequestObject) (api.UpdateLeaveTypeResponseObject, error) {
	t, err := h.svc.UpdateType(ctx, r.Id, typeInput(r.Body))
	if err != nil {
		return nil, err
	}
	return api.UpdateLeaveType200JSONResponse(typeDTO(t)), nil
}

func (h *Handler) ArchiveLeaveType(ctx context.Context, r api.ArchiveLeaveTypeRequestObject) (api.ArchiveLeaveTypeResponseObject, error) {
	if err := h.svc.ArchiveType(ctx, r.Id); err != nil {
		return nil, err
	}
	return api.ArchiveLeaveType204Response{}, nil
}

// Policies.

func policyDTO(v PolicyView) api.LeavePolicy {
	out := api.LeavePolicy{Id: v.Policy.ID, Name: v.Policy.Name, Archived: v.Policy.ArchivedAt != nil,
		Rules: make([]api.LeavePolicyRule, 0, len(v.Rules)), Assignments: make([]api.LeavePolicyAssignment, 0, len(v.Assignments))}
	for _, r := range v.Rules {
		id := r.ID
		rule := api.LeavePolicyRule{Id: &id, LeaveTypeId: r.LeaveTypeID, EffectiveFrom: r.EffectiveFrom.API(), EffectiveTo: civil.APIPtr(r.EffectiveTo),
			Accrual: api.LeavePolicyRuleAccrual(r.Accrual), AnnualDays: ToDays(r.AnnualAmount), ProrateJoiners: r.ProrateJoiners,
			CarryForwardExpiryMonths: intp(r.CarryForwardExpiryMonths), MaxConsecutiveDays: intp(r.MaxConsecutiveDays), AllowNegative: r.AllowNegative}
		if r.CarryForwardMax != nil {
			d := ToDays(*r.CarryForwardMax)
			rule.CarryForwardMaxDays = &d
		}
		out.Rules = append(out.Rules, rule)
	}
	for _, a := range v.Assignments {
		id := a.ID
		as := api.LeavePolicyAssignment{Id: &id, Scope: api.LeavePolicyAssignmentScope(a.Scope), ScopeId: a.ScopeID,
			EffectiveFrom: a.EffectiveFrom.API(), EffectiveTo: civil.APIPtr(a.EffectiveTo)}
		if n, ok := v.ScopeNames[a.ScopeID]; ok {
			as.ScopeName = &n
		}
		out.Assignments = append(out.Assignments, as)
	}
	return out
}

func policyInput(b *api.LeavePolicyInput) PolicyInput {
	in := PolicyInput{Name: b.Name}
	for _, r := range b.Rules {
		ri := RuleInput{LeaveTypeID: r.LeaveTypeId, From: civil.FromAPI(r.EffectiveFrom), To: civil.FromAPIPtr(r.EffectiveTo), Accrual: string(r.Accrual),
			Annual: FromDays(r.AnnualDays), ProrateJoiners: r.ProrateJoiners, CarryExpiryMonths: i32(r.CarryForwardExpiryMonths),
			MaxConsecutiveDays: i32(r.MaxConsecutiveDays), AllowNegative: r.AllowNegative}
		if r.CarryForwardMaxDays != nil {
			c := FromDays(*r.CarryForwardMaxDays)
			ri.CarryForwardMax = &c
		}
		in.Rules = append(in.Rules, ri)
	}
	for _, a := range b.Assignments {
		in.Assignments = append(in.Assignments, AssignmentInput{Scope: string(a.Scope), ScopeID: a.ScopeId, From: civil.FromAPI(a.EffectiveFrom), To: civil.FromAPIPtr(a.EffectiveTo)})
	}
	return in
}

func (h *Handler) ListLeavePolicies(ctx context.Context, r api.ListLeavePoliciesRequestObject) (api.ListLeavePoliciesResponseObject, error) {
	rows, err := h.svc.ListPolicies(ctx, orFalse(r.Params.IncludeArchived))
	if err != nil {
		return nil, err
	}
	items := make([]api.LeavePolicy, 0, len(rows))
	for _, v := range rows {
		items = append(items, policyDTO(v))
	}
	return api.ListLeavePolicies200JSONResponse{Items: items}, nil
}

func (h *Handler) CreateLeavePolicy(ctx context.Context, r api.CreateLeavePolicyRequestObject) (api.CreateLeavePolicyResponseObject, error) {
	v, err := h.svc.CreatePolicy(ctx, policyInput(r.Body))
	if err != nil {
		return nil, err
	}
	return api.CreateLeavePolicy201JSONResponse(policyDTO(v)), nil
}

func (h *Handler) GetLeavePolicy(ctx context.Context, r api.GetLeavePolicyRequestObject) (api.GetLeavePolicyResponseObject, error) {
	v, err := h.svc.GetPolicy(ctx, r.Id)
	if err != nil {
		return nil, err
	}
	return api.GetLeavePolicy200JSONResponse(policyDTO(v)), nil
}

func (h *Handler) UpdateLeavePolicy(ctx context.Context, r api.UpdateLeavePolicyRequestObject) (api.UpdateLeavePolicyResponseObject, error) {
	v, err := h.svc.UpdatePolicy(ctx, r.Id, policyInput(r.Body))
	if err != nil {
		return nil, err
	}
	return api.UpdateLeavePolicy200JSONResponse(policyDTO(v)), nil
}

func (h *Handler) ArchiveLeavePolicy(ctx context.Context, r api.ArchiveLeavePolicyRequestObject) (api.ArchiveLeavePolicyResponseObject, error) {
	if err := h.svc.ArchivePolicy(ctx, r.Id); err != nil {
		return nil, err
	}
	return api.ArchiveLeavePolicy204Response{}, nil
}

// Balances and ledger.

func balancesDTO(on civil.Date, bs []Balance) api.LeaveBalances {
	out := api.LeaveBalances{AsOf: on.API(), Items: make([]api.LeaveBalance, 0, len(bs))}
	for _, b := range bs {
		out.Items = append(out.Items, api.LeaveBalance{LeaveTypeId: b.TypeID, LeaveTypeName: b.TypeName, TracksBalance: b.TracksBalance,
			Balance: ToDays(b.Balance), Pending: ToDays(b.Pending), Available: ToDays(b.Available),
			AccruedThisYear: ToDays(b.AccruedThisYear), TakenThisYear: ToDays(b.TakenThisYear)})
	}
	return out
}

func (h *Handler) GetMyLeaveBalances(ctx context.Context, r api.GetMyLeaveBalancesRequestObject) (api.GetMyLeaveBalancesResponseObject, error) {
	on, bs, err := h.svc.MyBalances(ctx, civil.FromAPIPtr(r.Params.AsOf))
	if err != nil {
		return nil, err
	}
	return api.GetMyLeaveBalances200JSONResponse(balancesDTO(on, bs)), nil
}

func (h *Handler) GetEmployeeLeaveBalances(ctx context.Context, r api.GetEmployeeLeaveBalancesRequestObject) (api.GetEmployeeLeaveBalancesResponseObject, error) {
	on, bs, err := h.svc.EmployeeBalances(ctx, r.Id, civil.FromAPIPtr(r.Params.AsOf))
	if err != nil {
		return nil, err
	}
	return api.GetEmployeeLeaveBalances200JSONResponse(balancesDTO(on, bs)), nil
}

func entryDTO(e LedgerEntry) api.LeaveLedgerEntry {
	r := e.Row
	return api.LeaveLedgerEntry{Id: r.ID, LeaveTypeId: r.LeaveTypeID, LeaveTypeName: e.TypeName, EntryDate: r.EntryDate.API(),
		Kind: api.LeaveLedgerEntryKind(r.Kind), Days: ToDays(r.Amount), LeaveRequestId: r.LeaveRequestID, Note: r.Note, CreatedAt: r.CreatedAt}
}

func (h *Handler) ledgerPage(ctx context.Context, emp *uuid.UUID, cur *string, limit *int, typeID *uuid.UUID) (api.LeaveLedgerPage, error) {
	after, err := decodeCursor(cur)
	if err != nil {
		return api.LeaveLedgerPage{}, err
	}
	n := limitOf(limit)
	rows, more, err := h.svc.Ledger(ctx, emp, typeID, after, n)
	if err != nil {
		return api.LeaveLedgerPage{}, err
	}
	out := api.LeaveLedgerPage{Items: make([]api.LeaveLedgerEntry, 0, len(rows))}
	for _, e := range rows {
		out.Items = append(out.Items, entryDTO(e))
	}
	if more {
		last := rows[len(rows)-1].Row
		out.NextCursor = encodeCursor(last.EntryDate, last.ID)
	}
	return out, nil
}

func (h *Handler) ListMyLeaveLedger(ctx context.Context, r api.ListMyLeaveLedgerRequestObject) (api.ListMyLeaveLedgerResponseObject, error) {
	p, err := h.ledgerPage(ctx, nil, r.Params.Cursor, r.Params.Limit, r.Params.LeaveTypeId)
	if err != nil {
		return nil, err
	}
	return api.ListMyLeaveLedger200JSONResponse(p), nil
}

func (h *Handler) ListEmployeeLeaveLedger(ctx context.Context, r api.ListEmployeeLeaveLedgerRequestObject) (api.ListEmployeeLeaveLedgerResponseObject, error) {
	p, err := h.ledgerPage(ctx, &r.Id, r.Params.Cursor, r.Params.Limit, r.Params.LeaveTypeId)
	if err != nil {
		return nil, err
	}
	return api.ListEmployeeLeaveLedger200JSONResponse(p), nil
}

func (h *Handler) AdjustLeaveBalance(ctx context.Context, r api.AdjustLeaveBalanceRequestObject) (api.AdjustLeaveBalanceResponseObject, error) {
	e, err := h.svc.Adjust(ctx, r.Id, AdjustmentInput{TypeID: r.Body.LeaveTypeId, Date: civil.FromAPIPtr(r.Body.EntryDate), Amount: FromDays(r.Body.Days), Note: r.Body.Note})
	if err != nil {
		return nil, err
	}
	return api.AdjustLeaveBalance201JSONResponse(entryDTO(e)), nil
}

// Requests.

func requestInput(b *api.LeaveRequestInput) RequestInput {
	return RequestInput{TypeID: b.LeaveTypeId, Span: Span{Start: civil.FromAPI(b.StartDate), End: civil.FromAPI(b.EndDate),
		StartHalf: orFalse(b.StartHalf), EndHalf: orFalse(b.EndHalf)}, Reason: b.Reason, AttachmentID: b.AttachmentId}
}

func requestDTO(v Request) api.LeaveRequest {
	r := v.Row
	return api.LeaveRequest{Id: r.ID, EmployeeId: r.EmployeeID, EmployeeName: v.EmployeeName, LeaveTypeId: r.LeaveTypeID, LeaveTypeName: v.TypeName,
		StartDate: r.StartDate.API(), EndDate: r.EndDate.API(), StartHalf: r.StartHalf, EndHalf: r.EndHalf, Days: ToDays(r.Amount), Reason: r.Reason,
		Status: api.LeaveRequestStatus(r.Status), DecisionNote: r.DecisionNote, HasAttachment: r.AttachmentID != nil, ApprovalId: v.ApprovalID,
		CreatedAt: r.CreatedAt, DecidedAt: r.DecidedAt}
}

func (h *Handler) QuoteLeave(ctx context.Context, r api.QuoteLeaveRequestObject) (api.QuoteLeaveResponseObject, error) {
	q, err := h.svc.QuoteLeave(ctx, requestInput(r.Body))
	if err != nil {
		return nil, err
	}
	out := api.LeaveQuote{Days: ToDays(q.Amount), TracksBalance: q.TracksBalance, AttachmentRequired: q.AttachmentRequired,
		Breakdown: make([]api.LeaveDay, 0, len(q.Days))}
	if q.AvailableBefore != nil {
		b, a := ToDays(*q.AvailableBefore), ToDays(*q.AvailableAfter)
		out.AvailableBefore, out.AvailableAfter = &b, &a
	}
	for _, d := range q.Days {
		day := api.LeaveDay{Date: d.Date.API(), Days: ToDays(d.Amount), Kind: api.LeaveDayKind(d.Kind)}
		if d.HolidayName != "" {
			n := d.HolidayName
			day.HolidayName = &n
		}
		out.Breakdown = append(out.Breakdown, day)
	}
	return api.QuoteLeave200JSONResponse(out), nil
}

func (h *Handler) ApplyLeave(ctx context.Context, r api.ApplyLeaveRequestObject) (api.ApplyLeaveResponseObject, error) {
	v, err := h.svc.Apply(ctx, requestInput(r.Body))
	if err != nil {
		return nil, err
	}
	return api.ApplyLeave201JSONResponse(requestDTO(v)), nil
}

func (h *Handler) GetLeaveRequest(ctx context.Context, r api.GetLeaveRequestRequestObject) (api.GetLeaveRequestResponseObject, error) {
	v, err := h.svc.Get(ctx, r.Id)
	if err != nil {
		return nil, err
	}
	return api.GetLeaveRequest200JSONResponse(requestDTO(v)), nil
}

func (h *Handler) ListLeaveRequests(ctx context.Context, r api.ListLeaveRequestsRequestObject) (api.ListLeaveRequestsResponseObject, error) {
	after, err := decodeCursor(r.Params.Cursor)
	if err != nil {
		return nil, err
	}
	f := ListFilter{Team: r.Params.Scope != nil && *r.Params.Scope == api.ListLeaveRequestsParamsScopeTeam, EmployeeID: r.Params.EmployeeId,
		After: after, Limit: limitOf(r.Params.Limit)}
	if r.Params.Status != nil {
		st := string(*r.Params.Status)
		f.Status = &st
	}
	rows, more, err := h.svc.List(ctx, f)
	if err != nil {
		return nil, err
	}
	out := api.ListLeaveRequests200JSONResponse{Items: make([]api.LeaveRequest, 0, len(rows))}
	for _, v := range rows {
		out.Items = append(out.Items, requestDTO(v))
	}
	if more {
		last := rows[len(rows)-1].Row
		out.NextCursor = encodeCursor(last.StartDate, last.ID)
	}
	return out, nil
}

func (h *Handler) CancelLeave(ctx context.Context, r api.CancelLeaveRequestObject) (api.CancelLeaveResponseObject, error) {
	v, err := h.svc.Cancel(ctx, r.Id)
	if err != nil {
		return nil, err
	}
	return api.CancelLeave200JSONResponse(requestDTO(v)), nil
}

func (h *Handler) DownloadLeaveAttachment(ctx context.Context, r api.DownloadLeaveAttachmentRequestObject) (api.DownloadLeaveAttachmentResponseObject, error) {
	f, body, err := h.svc.Attachment(ctx, r.Id)
	if err != nil {
		return nil, err
	}
	cd := mime.FormatMediaType("attachment", map[string]string{"filename": f.Name})
	return api.DownloadLeaveAttachment200ApplicationoctetStreamResponse{Body: body, ContentLength: f.Size,
		Headers: api.DownloadLeaveAttachment200ResponseHeaders{ContentDisposition: &cd}}, nil
}

func (h *Handler) GetTeamLeaveCalendar(ctx context.Context, r api.GetTeamLeaveCalendarRequestObject) (api.GetTeamLeaveCalendarResponseObject, error) {
	entries, hols, err := h.svc.TeamCalendar(ctx, civil.FromAPI(r.Params.From), civil.FromAPI(r.Params.To), r.Params.DepartmentId)
	if err != nil {
		return nil, err
	}
	out := api.GetTeamLeaveCalendar200JSONResponse{Items: make([]api.TeamLeaveEntry, 0, len(entries)), Holidays: make([]api.Holiday, 0, len(hols))}
	for _, e := range entries {
		r := e.Row
		out.Items = append(out.Items, api.TeamLeaveEntry{EmployeeId: r.EmployeeID, EmployeeName: e.EmployeeName, StartDate: r.StartDate.API(),
			EndDate: r.EndDate.API(), StartHalf: r.StartHalf, EndHalf: r.EndHalf, Status: api.TeamLeaveEntryStatus(r.Status), LeaveTypeName: e.TypeName})
	}
	for _, hol := range hols {
		out.Holidays = append(out.Holidays, api.Holiday{Id: hol.ID, CalendarId: hol.CalendarID, Date: hol.Date.API(), Name: hol.Name, Optional: hol.Optional})
	}
	return out, nil
}
