package employee

import (
	"context"

	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/sourcei/ringi/backend/internal/api"
	"github.com/sourcei/ringi/backend/internal/auth"
	"github.com/sourcei/ringi/backend/internal/platform/authz"
	"github.com/sourcei/ringi/backend/internal/platform/civil"
	"github.com/sourcei/ringi/backend/internal/platform/page"
)

// Handler implements the employee operations of api.StrictServerInterface.
type Handler struct {
	svc *Service
}

// NewHandler returns the employee HTTP handler.
func NewHandler(s *Service) *Handler { return &Handler{svc: s} }

func strPtr(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

func emailPtr(s *string) *openapi_types.Email {
	if s == nil {
		return nil
	}
	e := openapi_types.Email(*s)
	return &e
}

func fromEmail(e *openapi_types.Email) *string {
	if e == nil {
		return nil
	}
	s := string(*e)
	return &s
}

func accountDTO(a *auth.Account) *api.Account {
	if a == nil {
		return nil
	}
	roles := make([]api.Role, 0, len(a.Roles))
	for _, r := range a.Roles {
		roles = append(roles, api.Role(r))
	}
	return &api.Account{UserId: a.UserID, Email: openapi_types.Email(a.Email), Status: api.AccountStatus(a.Status), Roles: roles}
}

// EmployeeDTO maps a view to the API, omitting fields the viewer may not see.
func EmployeeDTO(v View) api.Employee {
	r := v.Row
	out := api.Employee{
		Id: r.ID, EmployeeCode: r.EmployeeCode, FirstName: r.FirstName, LastName: r.LastName, FullName: FullName(r),
		WorkEmail: emailPtr(r.WorkEmail), Phone: r.Phone, DateOfJoining: r.DateOfJoining.API(), DateOfLeaving: civil.APIPtr(r.DateOfLeaving),
		EmploymentType: api.EmploymentType(r.EmploymentType), Status: api.EmployeeStatus(r.Status),
		CompanyId: r.CompanyID, CompanyName: strPtr(v.CompanyName), BranchId: r.BranchID, BranchName: strPtr(v.BranchName),
		DepartmentId: r.DepartmentID, DepartmentName: strPtr(v.DepartmentName), DesignationId: r.DesignationID,
		DesignationName: strPtr(v.DesignationName), ManagerId: r.ManagerID, ManagerName: strPtr(v.ManagerName),
		CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt,
	}
	if v.Level == LevelFull {
		out.LegalName = r.LegalName
		out.PersonalEmail = emailPtr(r.PersonalEmail)
		out.DateOfBirth = civil.APIPtr(r.DateOfBirth)
		if r.Gender != nil {
			g := api.Gender(*r.Gender)
			out.Gender = &g
		}
		out.Account = accountDTO(v.Account)
	}
	return out
}

func inputFrom(b *api.EmployeeInput) Input {
	in := Input{
		EmployeeCode: b.EmployeeCode, FirstName: b.FirstName, LegalName: b.LegalName, WorkEmail: fromEmail(b.WorkEmail),
		PersonalEmail: fromEmail(b.PersonalEmail), Phone: b.Phone, DateOfBirth: civil.FromAPIPtr(b.DateOfBirth),
		DateOfJoining: civil.FromAPI(b.DateOfJoining), DateOfLeaving: civil.FromAPIPtr(b.DateOfLeaving), CompanyID: b.CompanyId,
		BranchID: b.BranchId, DepartmentID: b.DepartmentId, DesignationID: b.DesignationId, Manager: b.ManagerId,
	}
	if b.LastName != nil {
		in.LastName = *b.LastName
	}
	if b.Gender != nil {
		g := string(*b.Gender)
		in.Gender = &g
	}
	if b.EmploymentType != nil {
		in.EmploymentType = string(*b.EmploymentType)
	}
	if b.Status != nil {
		in.Status = string(*b.Status)
	}
	return in
}

func (h *Handler) ListEmployees(ctx context.Context, r api.ListEmployeesRequestObject) (api.ListEmployeesResponseObject, error) {
	pr, err := page.Parse(r.Params.Cursor, r.Params.Limit)
	if err != nil {
		return nil, err
	}
	lp := ListParams{Page: pr, Q: r.Params.Q, CompanyID: r.Params.CompanyId, DepartmentID: r.Params.DepartmentId,
		BranchID: r.Params.BranchId, Manager: r.Params.ManagerId}
	if r.Params.Status != nil {
		s := string(*r.Params.Status)
		lp.Status = &s
	}
	views, next, err := h.svc.List(ctx, lp)
	if err != nil {
		return nil, err
	}
	items := make([]api.Employee, 0, len(views))
	for _, v := range views {
		items = append(items, EmployeeDTO(v))
	}
	return api.ListEmployees200JSONResponse{Items: items, NextCursor: next}, nil
}

func (h *Handler) CreateEmployee(ctx context.Context, r api.CreateEmployeeRequestObject) (api.CreateEmployeeResponseObject, error) {
	v, err := h.svc.Create(ctx, inputFrom(r.Body))
	if err != nil {
		return nil, err
	}
	return api.CreateEmployee201JSONResponse(EmployeeDTO(v)), nil
}

func (h *Handler) GetEmployee(ctx context.Context, r api.GetEmployeeRequestObject) (api.GetEmployeeResponseObject, error) {
	v, err := h.svc.Get(ctx, r.Id)
	if err != nil {
		return nil, err
	}
	return api.GetEmployee200JSONResponse(EmployeeDTO(v)), nil
}

func (h *Handler) UpdateEmployee(ctx context.Context, r api.UpdateEmployeeRequestObject) (api.UpdateEmployeeResponseObject, error) {
	v, err := h.svc.Update(ctx, r.Id, inputFrom(r.Body))
	if err != nil {
		return nil, err
	}
	return api.UpdateEmployee200JSONResponse(EmployeeDTO(v)), nil
}

func (h *Handler) ImportEmployees(ctx context.Context, r api.ImportEmployeesRequestObject) (api.ImportEmployeesResponseObject, error) {
	dry := r.Params.DryRun != nil && *r.Params.DryRun
	res, err := h.svc.Import(ctx, r.Body, dry)
	if err != nil {
		return nil, err
	}
	errs := make([]api.ImportError, 0, len(res.Errors))
	for _, e := range res.Errors {
		errs = append(errs, api.ImportError{Row: e.Row, Field: strPtr(e.Field), Code: e.Code, Message: strPtr(e.Message)})
	}
	return api.ImportEmployees200JSONResponse{DryRun: res.DryRun, TotalRows: res.TotalRows, Created: res.Created, Errors: errs}, nil
}

func roles(in []api.Role) []authz.Role {
	out := make([]authz.Role, 0, len(in))
	for _, r := range in {
		out = append(out, authz.Role(r))
	}
	return out
}

func (h *Handler) InviteEmployee(ctx context.Context, r api.InviteEmployeeRequestObject) (api.InviteEmployeeResponseObject, error) {
	var rs []authz.Role
	if r.Body != nil && r.Body.Roles != nil {
		rs = roles(*r.Body.Roles)
	}
	v, err := h.svc.Invite(ctx, r.Id, rs)
	if err != nil {
		return nil, err
	}
	return api.InviteEmployee200JSONResponse(EmployeeDTO(v)), nil
}

// CreateEmployeeAccount gives someone a login with a password HR chooses, for
// people who can't receive the invitation email.
func (h *Handler) CreateEmployeeAccount(ctx context.Context, r api.CreateEmployeeAccountRequestObject) (api.CreateEmployeeAccountResponseObject, error) {
	var rs []authz.Role
	if r.Body.Roles != nil {
		rs = roles(*r.Body.Roles)
	}
	v, err := h.svc.CreateAccount(ctx, r.Id, r.Body.Password, rs)
	if err != nil {
		return nil, err
	}
	return api.CreateEmployeeAccount201JSONResponse(EmployeeDTO(v)), nil
}

func (h *Handler) SetEmployeeRoles(ctx context.Context, r api.SetEmployeeRolesRequestObject) (api.SetEmployeeRolesResponseObject, error) {
	v, err := h.svc.SetRoles(ctx, r.Id, roles(r.Body.Roles))
	if err != nil {
		return nil, err
	}
	return api.SetEmployeeRoles200JSONResponse(EmployeeDTO(v)), nil
}

// contacts.

func contactsDTO(c Contacts) api.Contacts {
	out := api.Contacts{Addresses: make([]api.Address, 0, len(c.Addresses)), EmergencyContacts: make([]api.EmergencyContact, 0, len(c.EmergencyContacts))}
	for _, a := range c.Addresses {
		out.Addresses = append(out.Addresses, api.Address{Kind: api.AddressKind(a.Kind), Line1: a.Line1, Line2: a.Line2, City: a.City, State: a.State, PostalCode: a.PostalCode, CountryCode: a.CountryCode})
	}
	for _, e := range c.EmergencyContacts {
		out.EmergencyContacts = append(out.EmergencyContacts, api.EmergencyContact{Name: e.Name, Relationship: e.Relationship, Phone: e.Phone, Email: emailPtr(e.Email)})
	}
	return out
}

func contactsFrom(c *api.Contacts) Contacts {
	out := Contacts{}
	for _, a := range c.Addresses {
		out.Addresses = append(out.Addresses, Address{Kind: string(a.Kind), Line1: a.Line1, Line2: a.Line2, City: a.City, State: a.State, PostalCode: a.PostalCode, CountryCode: a.CountryCode})
	}
	for _, e := range c.EmergencyContacts {
		out.EmergencyContacts = append(out.EmergencyContacts, EmergencyContact{Name: e.Name, Relationship: e.Relationship, Phone: e.Phone, Email: fromEmail(e.Email)})
	}
	return out
}

func (h *Handler) GetEmployeeContacts(ctx context.Context, r api.GetEmployeeContactsRequestObject) (api.GetEmployeeContactsResponseObject, error) {
	c, err := h.svc.GetContacts(ctx, r.Id)
	if err != nil {
		return nil, err
	}
	return api.GetEmployeeContacts200JSONResponse(contactsDTO(c)), nil
}

func (h *Handler) SetEmployeeContacts(ctx context.Context, r api.SetEmployeeContactsRequestObject) (api.SetEmployeeContactsResponseObject, error) {
	c, err := h.svc.SetContacts(ctx, r.Id, contactsFrom(r.Body))
	if err != nil {
		return nil, err
	}
	return api.SetEmployeeContacts200JSONResponse(contactsDTO(c)), nil
}

// sensitive data.

func sensitiveDTO(s Sensitive) api.SensitiveInfo {
	out := api.SensitiveInfo{GovernmentIds: make([]api.MaskedGovernmentId, 0, len(s.IDs))}
	if s.Bank != nil {
		out.BankAccount = &api.MaskedBankAccount{AccountHolderName: s.Bank.AccountHolderName, BankName: s.Bank.BankName,
			AccountNumberLast4: s.Bank.Last4, RoutingType: api.RoutingType(s.Bank.RoutingType)}
	}
	for _, g := range s.IDs {
		out.GovernmentIds = append(out.GovernmentIds, api.MaskedGovernmentId{IdType: api.GovernmentIdType(g.IDType), Last4: g.Last4, ExpiresOn: civil.APIPtr(g.ExpiresOn)})
	}
	return out
}

func bankFrom(b *api.BankAccountInput) BankAccount {
	return BankAccount{AccountHolderName: b.AccountHolderName, BankName: b.BankName, AccountNumber: b.AccountNumber,
		RoutingType: string(b.RoutingType), RoutingCode: b.RoutingCode}
}

func idFrom(g *api.GovernmentIdInput) GovernmentID {
	return GovernmentID{IDType: string(g.IdType), Number: g.Number, ExpiresOn: civil.FromAPIPtr(g.ExpiresOn)}
}

func (h *Handler) GetEmployeeSensitive(ctx context.Context, r api.GetEmployeeSensitiveRequestObject) (api.GetEmployeeSensitiveResponseObject, error) {
	s, err := h.svc.GetSensitive(ctx, r.Id)
	if err != nil {
		return nil, err
	}
	return api.GetEmployeeSensitive200JSONResponse(sensitiveDTO(s)), nil
}

func (h *Handler) RevealEmployeeSensitive(ctx context.Context, r api.RevealEmployeeSensitiveRequestObject) (api.RevealEmployeeSensitiveResponseObject, error) {
	rv, err := h.svc.Reveal(ctx, r.Id)
	if err != nil {
		return nil, err
	}
	out := api.RevealEmployeeSensitive200JSONResponse{GovernmentIds: make([]api.GovernmentIdInput, 0, len(rv.IDs))}
	if rv.Bank != nil {
		out.BankAccount = &api.BankAccountInput{AccountHolderName: rv.Bank.AccountHolderName, BankName: rv.Bank.BankName,
			AccountNumber: rv.Bank.AccountNumber, RoutingType: api.RoutingType(rv.Bank.RoutingType), RoutingCode: rv.Bank.RoutingCode}
	}
	for _, g := range rv.IDs {
		out.GovernmentIds = append(out.GovernmentIds, api.GovernmentIdInput{IdType: api.GovernmentIdType(g.IDType), Number: g.Number, ExpiresOn: civil.APIPtr(g.ExpiresOn)})
	}
	return out, nil
}

func (h *Handler) SetEmployeeBankAccount(ctx context.Context, r api.SetEmployeeBankAccountRequestObject) (api.SetEmployeeBankAccountResponseObject, error) {
	s, err := h.svc.SetBankAccount(ctx, r.Id, bankFrom(r.Body))
	if err != nil {
		return nil, err
	}
	return api.SetEmployeeBankAccount200JSONResponse(sensitiveDTO(s)), nil
}

func (h *Handler) SetEmployeeGovernmentId(ctx context.Context, r api.SetEmployeeGovernmentIdRequestObject) (api.SetEmployeeGovernmentIdResponseObject, error) {
	s, err := h.svc.SetGovernmentID(ctx, r.Id, idFrom(r.Body))
	if err != nil {
		return nil, err
	}
	return api.SetEmployeeGovernmentId200JSONResponse(sensitiveDTO(s)), nil
}

// self-service.

func profileDTO(p MyProfile) api.MyProfile {
	return api.MyProfile{Employee: EmployeeDTO(p.Employee), Contacts: contactsDTO(p.Contacts), Sensitive: sensitiveDTO(p.Sensitive)}
}

func (h *Handler) GetMyProfile(ctx context.Context, _ api.GetMyProfileRequestObject) (api.GetMyProfileResponseObject, error) {
	p, err := h.svc.GetMyProfile(ctx)
	if err != nil {
		return nil, err
	}
	return api.GetMyProfile200JSONResponse(profileDTO(p)), nil
}

func (h *Handler) UpdateMyProfile(ctx context.Context, r api.UpdateMyProfileRequestObject) (api.UpdateMyProfileResponseObject, error) {
	p, err := h.svc.UpdateMyProfile(ctx, r.Body.Phone, fromEmail(r.Body.PersonalEmail))
	if err != nil {
		return nil, err
	}
	return api.UpdateMyProfile200JSONResponse(profileDTO(p)), nil
}

func (h *Handler) SetMyContacts(ctx context.Context, r api.SetMyContactsRequestObject) (api.SetMyContactsResponseObject, error) {
	c, err := h.svc.SetMyContacts(ctx, contactsFrom(r.Body))
	if err != nil {
		return nil, err
	}
	return api.SetMyContacts200JSONResponse(contactsDTO(c)), nil
}

// change requests.

func changeDTO(c ChangeRequest) api.ProfileChangeRequest {
	r := c.Row
	return api.ProfileChangeRequest{Id: r.ID, EmployeeId: r.EmployeeID, EmployeeName: c.EmployeeName, Kind: api.ProfileChangeKind(r.Kind),
		Summary: c.Summary, Status: api.ProfileChangeRequestStatus(r.Status), DecisionNote: r.DecisionNote, CreatedAt: r.CreatedAt, DecidedAt: r.DecidedAt,
		ApprovalId: c.ApprovalID}
}

func changeList(cs []ChangeRequest) []api.ProfileChangeRequest {
	out := make([]api.ProfileChangeRequest, 0, len(cs))
	for _, c := range cs {
		out = append(out, changeDTO(c))
	}
	return out
}

func (h *Handler) ListMyProfileChangeRequests(ctx context.Context, _ api.ListMyProfileChangeRequestsRequestObject) (api.ListMyProfileChangeRequestsResponseObject, error) {
	cs, err := h.svc.ListMyChangeRequests(ctx)
	if err != nil {
		return nil, err
	}
	return api.ListMyProfileChangeRequests200JSONResponse{Items: changeList(cs)}, nil
}

func (h *Handler) CreateProfileChangeRequest(ctx context.Context, r api.CreateProfileChangeRequestRequestObject) (api.CreateProfileChangeRequestResponseObject, error) {
	in := ChangeInput{Kind: string(r.Body.Kind), LegalName: r.Body.LegalName}
	if r.Body.BankAccount != nil {
		b := bankFrom(r.Body.BankAccount)
		in.BankAccount = &b
	}
	if r.Body.GovernmentId != nil {
		g := idFrom(r.Body.GovernmentId)
		in.GovernmentID = &g
	}
	c, err := h.svc.CreateChangeRequest(ctx, in)
	if err != nil {
		return nil, err
	}
	return api.CreateProfileChangeRequest201JSONResponse(changeDTO(c)), nil
}

func (h *Handler) CancelProfileChangeRequest(ctx context.Context, r api.CancelProfileChangeRequestRequestObject) (api.CancelProfileChangeRequestResponseObject, error) {
	c, err := h.svc.CancelChangeRequest(ctx, r.Id)
	if err != nil {
		return nil, err
	}
	return api.CancelProfileChangeRequest200JSONResponse(changeDTO(c)), nil
}

func (h *Handler) ListProfileChangeRequests(ctx context.Context, r api.ListProfileChangeRequestsRequestObject) (api.ListProfileChangeRequestsResponseObject, error) {
	var status *string
	if r.Params.Status != nil {
		s := string(*r.Params.Status)
		status = &s
	}
	cs, err := h.svc.ListChangeRequests(ctx, status)
	if err != nil {
		return nil, err
	}
	return api.ListProfileChangeRequests200JSONResponse{Items: changeList(cs)}, nil
}
