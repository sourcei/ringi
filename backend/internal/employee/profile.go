package employee

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/sourcei/ringi/backend/internal/audit"
	"github.com/sourcei/ringi/backend/internal/employee/store"
	"github.com/sourcei/ringi/backend/internal/platform/authz"
	"github.com/sourcei/ringi/backend/internal/platform/civil"
	"github.com/sourcei/ringi/backend/internal/platform/crypto"
	"github.com/sourcei/ringi/backend/internal/platform/db"
	"github.com/sourcei/ringi/backend/internal/platform/ids"
	"github.com/sourcei/ringi/backend/internal/platform/problem"
)

// Address is a postal address.
type Address struct {
	Kind, Line1, City, CountryCode string
	Line2, State, PostalCode       *string
}

// EmergencyContact is someone to call.
type EmergencyContact struct {
	Name, Relationship, Phone string
	Email                     *string
}

// Contacts are an employee's addresses and emergency contacts.
type Contacts struct {
	Addresses         []Address
	EmergencyContacts []EmergencyContact
}

// BankAccount is a decrypted bank account.
type BankAccount struct {
	AccountHolderName, BankName, AccountNumber, RoutingType, RoutingCode string
}

// GovernmentID is a decrypted government id.
type GovernmentID struct {
	IDType, Number string
	ExpiresOn      *civil.Date
}

// MaskedBank is a bank account with only the last four digits.
type MaskedBank struct {
	AccountHolderName, BankName, Last4, RoutingType string
}

// MaskedID is a government id with only the last four characters.
type MaskedID struct {
	IDType, Last4 string
	ExpiresOn     *civil.Date
}

// Sensitive is masked sensitive data.
type Sensitive struct {
	Bank *MaskedBank
	IDs  []MaskedID
}

// Revealed is decrypted sensitive data.
type Revealed struct {
	Bank *BankAccount
	IDs  []GovernmentID
}

// --- contacts ------------------------------------------------------------------

func loadContacts(ctx context.Context, q *store.Queries, id uuid.UUID) (Contacts, error) {
	c := Contacts{Addresses: []Address{}, EmergencyContacts: []EmergencyContact{}}
	addrs, err := q.ListAddresses(ctx, id)
	if err != nil {
		return c, err
	}
	for _, a := range addrs {
		c.Addresses = append(c.Addresses, Address{Kind: a.Kind, Line1: a.Line1, Line2: a.Line2, City: a.City, State: a.State, PostalCode: a.PostalCode, CountryCode: a.CountryCode})
	}
	ecs, err := q.ListEmergencyContacts(ctx, id)
	if err != nil {
		return c, err
	}
	for _, e := range ecs {
		c.EmergencyContacts = append(c.EmergencyContacts, EmergencyContact{Name: e.Name, Relationship: e.Relationship, Phone: e.Phone, Email: e.Email})
	}
	return c, nil
}

func (c Contacts) validate() error {
	seen := map[string]bool{}
	for _, a := range c.Addresses {
		if seen[a.Kind] {
			return problem.Validation(problem.FieldError{Field: "addresses", Code: "duplicate_kind"})
		}
		seen[a.Kind] = true
	}
	return nil
}

// GetContacts returns an employee's contacts (self or HR).
func (s *Service) GetContacts(ctx context.Context, id uuid.UUID) (c Contacts, err error) {
	err = s.tx(ctx, func(ctx context.Context, tx pgx.Tx, q *store.Queries, v Viewer) error {
		if err := s.checkPersonal(ctx, q, v, id); err != nil {
			return err
		}
		c, err = loadContacts(ctx, q, id)
		return err
	})
	return c, err
}

// checkPersonal hides records the viewer cannot see and forbids personal data
// of records they can see only partially.
func (s *Service) checkPersonal(ctx context.Context, q *store.Queries, v Viewer, id uuid.UUID) error {
	if s.policy.Level(v, id) == LevelNone {
		return ErrNotFound
	}
	if !s.policy.CanViewPersonal(v, id) {
		return ErrForbidden
	}
	_, err := q.GetEmployee(ctx, id)
	return err
}

// SetContacts replaces an employee's contacts (self or HR).
func (s *Service) SetContacts(ctx context.Context, id uuid.UUID, c Contacts) (out Contacts, err error) {
	if err := c.validate(); err != nil {
		return out, err
	}
	err = s.tx(ctx, func(ctx context.Context, tx pgx.Tx, q *store.Queries, v Viewer) error {
		if err := s.checkPersonal(ctx, q, v, id); err != nil {
			return err
		}
		if !s.policy.CanEditContacts(v, id) {
			return ErrForbidden
		}
		if err := s.replaceContacts(ctx, tx, q, id, c); err != nil {
			return err
		}
		out, err = loadContacts(ctx, q, id)
		return err
	})
	return out, err
}

func (s *Service) replaceContacts(ctx context.Context, tx pgx.Tx, q *store.Queries, id uuid.UUID, c Contacts) error {
	tenantID, _ := db.TenantID(ctx)
	now := s.clock.Now()
	if err := q.DeleteAddresses(ctx, id); err != nil {
		return err
	}
	for _, a := range c.Addresses {
		if err := q.InsertAddress(ctx, store.InsertAddressParams{ID: ids.New(), TenantID: tenantID, EmployeeID: id, Kind: a.Kind,
			Line1: strings.TrimSpace(a.Line1), Line2: trimPtr(a.Line2), City: strings.TrimSpace(a.City), State: trimPtr(a.State),
			PostalCode: trimPtr(a.PostalCode), CountryCode: a.CountryCode, Now: now}); err != nil {
			return err
		}
	}
	if err := q.DeleteEmergencyContacts(ctx, id); err != nil {
		return err
	}
	for _, e := range c.EmergencyContacts {
		if err := q.InsertEmergencyContact(ctx, store.InsertEmergencyContactParams{ID: ids.New(), TenantID: tenantID, EmployeeID: id,
			Name: strings.TrimSpace(e.Name), Relationship: strings.TrimSpace(e.Relationship), Phone: strings.TrimSpace(e.Phone),
			Email: trimPtr(e.Email), Now: now}); err != nil {
			return err
		}
	}
	return s.audit.Record(ctx, tx, audit.Event{Action: "employee.contacts_updated", EntityType: "employee", EntityID: id})
}

// --- sensitive data ----------------------------------------------------------------

// AAD binds each ciphertext to its tenant (added by the keyring), table, column
// and employee, so a ciphertext copied to another row or tenant fails to open.
func bankAAD(employeeID uuid.UUID, column string) string {
	return crypto.AAD("employee_bank_accounts", column, employeeID)
}

func idAAD(employeeID uuid.UUID, idType string) string {
	return crypto.AAD("employee_government_ids", "number_enc/"+idType, employeeID)
}

func loadSensitive(ctx context.Context, q *store.Queries, id uuid.UUID) (Sensitive, error) {
	out := Sensitive{IDs: []MaskedID{}}
	b, err := q.GetBankAccount(ctx, id)
	switch {
	case err == nil:
		out.Bank = &MaskedBank{AccountHolderName: b.AccountHolderName, BankName: b.BankName, Last4: b.AccountNumberLast4, RoutingType: b.RoutingType}
	case !db.IsNoRows(err):
		return out, err
	}
	gids, err := q.ListGovernmentIDs(ctx, id)
	if err != nil {
		return out, err
	}
	for _, g := range gids {
		out.IDs = append(out.IDs, MaskedID{IDType: g.IDType, Last4: g.Last4, ExpiresOn: g.ExpiresOn})
	}
	return out, nil
}

// GetSensitive returns masked sensitive data (self or HR).
func (s *Service) GetSensitive(ctx context.Context, id uuid.UUID) (out Sensitive, err error) {
	err = s.tx(ctx, func(ctx context.Context, tx pgx.Tx, q *store.Queries, v Viewer) error {
		if err := s.checkPersonal(ctx, q, v, id); err != nil {
			return err
		}
		out, err = loadSensitive(ctx, q, id)
		return err
	})
	return out, err
}

// Reveal decrypts sensitive data (HR admins only) and records who looked.
func (s *Service) Reveal(ctx context.Context, id uuid.UUID) (out Revealed, err error) {
	err = s.tx(ctx, func(ctx context.Context, tx pgx.Tx, q *store.Queries, v Viewer) error {
		if err := s.policy.CanRevealSensitive(v.Principal); err != nil {
			return err
		}
		if _, err := q.GetEmployee(ctx, id); err != nil {
			return err
		}
		out = Revealed{IDs: []GovernmentID{}}
		b, err := q.GetBankAccount(ctx, id)
		switch {
		case err == nil:
			num, err := s.keys.OpenString(ctx, tx, b.AccountNumberEnc, bankAAD(id, "account_number_enc"))
			if err != nil {
				return err
			}
			code, err := s.keys.OpenString(ctx, tx, b.RoutingCodeEnc, bankAAD(id, "routing_code_enc"))
			if err != nil {
				return err
			}
			out.Bank = &BankAccount{AccountHolderName: b.AccountHolderName, BankName: b.BankName, AccountNumber: num, RoutingType: b.RoutingType, RoutingCode: code}
		case !db.IsNoRows(err):
			return err
		}
		gids, err := q.ListGovernmentIDs(ctx, id)
		if err != nil {
			return err
		}
		for _, g := range gids {
			n, err := s.keys.OpenString(ctx, tx, g.NumberEnc, idAAD(id, g.IDType))
			if err != nil {
				return err
			}
			out.IDs = append(out.IDs, GovernmentID{IDType: g.IDType, Number: n, ExpiresOn: g.ExpiresOn})
		}
		return s.audit.Record(ctx, tx, audit.Event{Action: "employee.sensitive_revealed", EntityType: "employee", EntityID: id})
	})
	return out, err
}

func (b *BankAccount) normalize() error {
	b.AccountHolderName = strings.TrimSpace(b.AccountHolderName)
	b.BankName = strings.TrimSpace(b.BankName)
	b.AccountNumber = strings.ToUpper(strings.Join(strings.Fields(b.AccountNumber), ""))
	b.RoutingCode = strings.ToUpper(strings.Join(strings.Fields(b.RoutingCode), ""))
	if len(b.AccountNumber) < 4 {
		return problem.Validation(problem.FieldError{Field: "account_number", Code: "too_short"})
	}
	return nil
}

func (g *GovernmentID) normalize() error {
	g.Number = strings.ToUpper(strings.Join(strings.Fields(g.Number), ""))
	if len(g.Number) < 4 {
		return problem.Validation(problem.FieldError{Field: "number", Code: "too_short"})
	}
	return nil
}

func (s *Service) writeBank(ctx context.Context, tx pgx.Tx, q *store.Queries, id uuid.UUID, b BankAccount) error {
	numEnc, err := s.keys.SealString(ctx, tx, b.AccountNumber, bankAAD(id, "account_number_enc"))
	if err != nil {
		return err
	}
	codeEnc, err := s.keys.SealString(ctx, tx, b.RoutingCode, bankAAD(id, "routing_code_enc"))
	if err != nil {
		return err
	}
	tenantID, _ := db.TenantID(ctx)
	if err := q.UpsertBankAccount(ctx, store.UpsertBankAccountParams{ID: ids.New(), TenantID: tenantID, EmployeeID: id,
		AccountHolderName: b.AccountHolderName, BankName: b.BankName, AccountNumberEnc: numEnc, AccountNumberLast4: crypto.Last4(b.AccountNumber),
		RoutingType: b.RoutingType, RoutingCodeEnc: codeEnc, Now: s.clock.Now()}); err != nil {
		return err
	}
	return s.audit.Record(ctx, tx, audit.Event{Action: "employee.bank_account_set", EntityType: "employee", EntityID: id,
		Data: map[string]any{"account_number_last4": crypto.Last4(b.AccountNumber)}})
}

func (s *Service) writeID(ctx context.Context, tx pgx.Tx, q *store.Queries, id uuid.UUID, g GovernmentID) error {
	enc, err := s.keys.SealString(ctx, tx, g.Number, idAAD(id, g.IDType))
	if err != nil {
		return err
	}
	tenantID, _ := db.TenantID(ctx)
	if err := q.UpsertGovernmentID(ctx, store.UpsertGovernmentIDParams{ID: ids.New(), TenantID: tenantID, EmployeeID: id, IDType: g.IDType,
		NumberEnc: enc, Last4: crypto.Last4(g.Number), ExpiresOn: g.ExpiresOn, Now: s.clock.Now()}); err != nil {
		return err
	}
	return s.audit.Record(ctx, tx, audit.Event{Action: "employee.government_id_set", EntityType: "employee", EntityID: id,
		Data: map[string]any{"id_type": g.IDType, "last4": crypto.Last4(g.Number)}})
}

// SetBankAccount sets bank details directly (HR admins).
func (s *Service) SetBankAccount(ctx context.Context, id uuid.UUID, b BankAccount) (out Sensitive, err error) {
	if err := b.normalize(); err != nil {
		return out, err
	}
	err = s.tx(ctx, func(ctx context.Context, tx pgx.Tx, q *store.Queries, v Viewer) error {
		if err := s.policy.CanSetSensitiveFor(v, id); err != nil {
			return err
		}
		if _, err := q.GetEmployee(ctx, id); err != nil {
			return err
		}
		if err := s.writeBank(ctx, tx, q, id, b); err != nil {
			return err
		}
		out, err = loadSensitive(ctx, q, id)
		return err
	})
	return out, err
}

// SetGovernmentID sets a government id directly (HR admins).
func (s *Service) SetGovernmentID(ctx context.Context, id uuid.UUID, g GovernmentID) (out Sensitive, err error) {
	if err := g.normalize(); err != nil {
		return out, err
	}
	err = s.tx(ctx, func(ctx context.Context, tx pgx.Tx, q *store.Queries, v Viewer) error {
		if err := s.policy.CanSetSensitiveFor(v, id); err != nil {
			return err
		}
		if _, err := q.GetEmployee(ctx, id); err != nil {
			return err
		}
		if err := s.writeID(ctx, tx, q, id, g); err != nil {
			return err
		}
		out, err = loadSensitive(ctx, q, id)
		return err
	})
	return out, err
}

// --- self-service ------------------------------------------------------------------

// MyProfile is the caller's own record with contacts and masked sensitive data.
type MyProfile struct {
	Employee  View
	Contacts  Contacts
	Sensitive Sensitive
}

func (s *Service) me(ctx context.Context, fn func(ctx context.Context, tx pgx.Tx, q *store.Queries, v Viewer, me uuid.UUID) error) error {
	return s.tx(ctx, func(ctx context.Context, tx pgx.Tx, q *store.Queries, v Viewer) error {
		if v.EmployeeID == nil {
			return ErrNoProfile
		}
		return fn(ctx, tx, q, v, *v.EmployeeID)
	})
}

func (s *Service) loadProfile(ctx context.Context, tx pgx.Tx, q *store.Queries, v Viewer, id uuid.UUID) (MyProfile, error) {
	var p MyProfile
	r, err := q.GetEmployee(ctx, id)
	if err != nil {
		return p, err
	}
	if p.Employee, err = s.view(ctx, tx, q, v, r); err != nil {
		return p, err
	}
	if p.Contacts, err = loadContacts(ctx, q, id); err != nil {
		return p, err
	}
	p.Sensitive, err = loadSensitive(ctx, q, id)
	return p, err
}

// GetMyProfile returns the caller's profile.
func (s *Service) GetMyProfile(ctx context.Context) (out MyProfile, err error) {
	err = s.me(ctx, func(ctx context.Context, tx pgx.Tx, q *store.Queries, v Viewer, me uuid.UUID) error {
		out, err = s.loadProfile(ctx, tx, q, v, me)
		return err
	})
	return out, err
}

// UpdateMyProfile changes the caller's phone and personal email. Nil leaves a
// field unchanged; an empty string clears it.
func (s *Service) UpdateMyProfile(ctx context.Context, phone, personalEmail *string) (out MyProfile, err error) {
	var fields []problem.FieldError
	var email *string
	if personalEmail != nil {
		email = optEmail(personalEmail, "personal_email", &fields)
	}
	if len(fields) > 0 {
		return out, problem.Validation(fields...)
	}
	err = s.me(ctx, func(ctx context.Context, tx pgx.Tx, q *store.Queries, v Viewer, me uuid.UUID) error {
		cur, err := q.GetEmployeeForUpdate(ctx, me)
		if err != nil {
			return err
		}
		newPhone, newEmail := cur.Phone, cur.PersonalEmail
		if phone != nil {
			newPhone = trimPtr(phone)
		}
		if personalEmail != nil {
			newEmail = email
		}
		if _, err := q.UpdateMyContactInfo(ctx, store.UpdateMyContactInfoParams{ID: me, Phone: newPhone, PersonalEmail: newEmail, Now: s.clock.Now()}); err != nil {
			return err
		}
		if err := s.audit.Record(ctx, tx, audit.Event{Action: "employee.self_updated", EntityType: "employee", EntityID: me}); err != nil {
			return err
		}
		out, err = s.loadProfile(ctx, tx, q, v, me)
		return err
	})
	return out, err
}

// SetMyContacts replaces the caller's contacts.
func (s *Service) SetMyContacts(ctx context.Context, c Contacts) (out Contacts, err error) {
	if err := c.validate(); err != nil {
		return out, err
	}
	err = s.me(ctx, func(ctx context.Context, tx pgx.Tx, q *store.Queries, v Viewer, me uuid.UUID) error {
		if err := s.replaceContacts(ctx, tx, q, me, c); err != nil {
			return err
		}
		out, err = loadContacts(ctx, q, me)
		return err
	})
	return out, err
}

// --- profile change requests -----------------------------------------------------------

// Change request kinds.
const (
	KindLegalName    = "legal_name"
	KindBankAccount  = "bank_account"
	KindGovernmentID = "government_id"
)

// ChangeInput is a requested change; set the field matching Kind.
type ChangeInput struct {
	Kind         string
	LegalName    *string
	BankAccount  *BankAccount
	GovernmentID *GovernmentID
}

type changePayload struct {
	LegalName    string        `json:"legal_name,omitempty"`
	BankAccount  *BankAccount  `json:"bank_account,omitempty"`
	GovernmentID *GovernmentID `json:"government_id,omitempty"`
}

// ChangeRequest is a request with the requester's name.
type ChangeRequest struct {
	Row          store.ProfileChangeRequest
	EmployeeName string
	Summary      map[string]string
	ApprovalID   *uuid.UUID
}

// ErrPendingExists blocks duplicate pending requests of one kind.
var ErrPendingExists = problem.New(http.StatusConflict, "request_pending", "You already have a pending request of this kind")

// ErrNotPending is returned when deciding a request that was already decided.
var ErrNotPending = problem.New(http.StatusConflict, "request_not_pending", "This request has already been decided")

func (in *ChangeInput) build() (changePayload, map[string]string, error) {
	var p changePayload
	switch in.Kind {
	case KindLegalName:
		if in.LegalName == nil || strings.TrimSpace(*in.LegalName) == "" {
			return p, nil, problem.Validation(problem.FieldError{Field: "legal_name", Code: "required"})
		}
		p.LegalName = strings.TrimSpace(*in.LegalName)
		return p, map[string]string{"legal_name": p.LegalName}, nil
	case KindBankAccount:
		if in.BankAccount == nil {
			return p, nil, problem.Validation(problem.FieldError{Field: "bank_account", Code: "required"})
		}
		if err := in.BankAccount.normalize(); err != nil {
			return p, nil, err
		}
		p.BankAccount = in.BankAccount
		return p, map[string]string{"bank_name": p.BankAccount.BankName, "account_number_last4": crypto.Last4(p.BankAccount.AccountNumber),
			"routing_type": p.BankAccount.RoutingType}, nil
	case KindGovernmentID:
		if in.GovernmentID == nil {
			return p, nil, problem.Validation(problem.FieldError{Field: "government_id", Code: "required"})
		}
		if err := in.GovernmentID.normalize(); err != nil {
			return p, nil, err
		}
		p.GovernmentID = in.GovernmentID
		return p, map[string]string{"id_type": p.GovernmentID.IDType, "last4": crypto.Last4(p.GovernmentID.Number)}, nil
	}
	return p, nil, problem.Validation(problem.FieldError{Field: "kind", Code: "invalid"})
}

func payloadAAD(id uuid.UUID) string { return crypto.AAD("profile_change_requests", "payload_enc", id) }

func changeRequest(r store.ProfileChangeRequest, name string) ChangeRequest {
	summary := map[string]string{}
	_ = json.Unmarshal(r.Summary, &summary)
	return ChangeRequest{Row: r, EmployeeName: name, Summary: summary}
}

// CreateChangeRequest submits a change of the caller's sensitive details.
func (s *Service) CreateChangeRequest(ctx context.Context, in ChangeInput) (out ChangeRequest, err error) {
	payload, summary, err := in.build()
	if err != nil {
		return out, err
	}
	err = s.me(ctx, func(ctx context.Context, tx pgx.Tx, q *store.Queries, v Viewer, me uuid.UUID) error {
		e, err := q.GetEmployeeForUpdate(ctx, me)
		if err != nil {
			return err
		}
		n, err := q.CountPendingChangeRequests(ctx, store.CountPendingChangeRequestsParams{EmployeeID: me, Kind: in.Kind})
		if err != nil {
			return err
		}
		if n > 0 {
			return ErrPendingExists
		}
		id := ids.New()
		raw, err := json.Marshal(payload)
		if err != nil {
			return err
		}
		enc, err := s.keys.Seal(ctx, tx, raw, payloadAAD(id))
		if err != nil {
			return err
		}
		sum, err := json.Marshal(summary)
		if err != nil {
			return err
		}
		tenantID, _ := db.TenantID(ctx)
		r, err := q.CreateChangeRequest(ctx, store.CreateChangeRequestParams{ID: id, TenantID: tenantID, EmployeeID: me, RequestedBy: v.UserID,
			Kind: in.Kind, PayloadEnc: enc, Summary: sum, Now: s.clock.Now()})
		if err != nil {
			return err
		}
		if err := s.audit.Record(ctx, tx, audit.Event{Action: "profile_change.requested", EntityType: "profile_change_request", EntityID: id,
			Data: map[string]any{"kind": in.Kind, "employee_id": me}}); err != nil {
			return err
		}
		approvalID, err := s.approvals.Start(ctx, tx, RequestTypeProfileChange, id, me)
		if err != nil {
			return err
		}
		out = changeRequest(r, FullName(e))
		out.ApprovalID = &approvalID
		return nil
	})
	return out, err
}

// ListMyChangeRequests lists the caller's requests.
func (s *Service) ListMyChangeRequests(ctx context.Context) (out []ChangeRequest, err error) {
	err = s.me(ctx, func(ctx context.Context, tx pgx.Tx, q *store.Queries, v Viewer, me uuid.UUID) error {
		e, err := q.GetEmployee(ctx, me)
		if err != nil {
			return err
		}
		rows, err := q.ListChangeRequestsForEmployee(ctx, me)
		if err != nil {
			return err
		}
		for _, r := range rows {
			c := changeRequest(r, FullName(e))
			if c.ApprovalID, err = s.approvals.InstanceFor(ctx, tx, RequestTypeProfileChange, r.ID); err != nil {
				return err
			}
			out = append(out, c)
		}
		return nil
	})
	return out, err
}

// CancelChangeRequest withdraws one of the caller's pending requests.
func (s *Service) CancelChangeRequest(ctx context.Context, id uuid.UUID) (out ChangeRequest, err error) {
	err = s.me(ctx, func(ctx context.Context, tx pgx.Tx, q *store.Queries, v Viewer, me uuid.UUID) error {
		r, err := q.GetChangeRequestForUpdate(ctx, id)
		if err != nil {
			return err
		}
		if r.EmployeeID != me {
			return ErrNotFound
		}
		if r.Status != "pending" {
			return ErrNotPending
		}
		if err := s.approvals.Cancel(ctx, tx, RequestTypeProfileChange, r.ID); err != nil {
			return err
		}
		out, err = s.decide(ctx, tx, q, r, "cancelled", nil, nil)
		return err
	})
	return out, err
}

// ListChangeRequests lists requests for HR review.
func (s *Service) ListChangeRequests(ctx context.Context, status *string) (out []ChangeRequest, err error) {
	err = s.tx(ctx, func(ctx context.Context, tx pgx.Tx, q *store.Queries, v Viewer) error {
		if err := s.policy.CanReviewChanges(v.Principal); err != nil {
			return err
		}
		rows, err := q.ListChangeRequests(ctx, status)
		if err != nil {
			return err
		}
		var empIDs []uuid.UUID
		for _, r := range rows {
			empIDs = append(empIDs, r.EmployeeID)
		}
		people, err := s.Directory().ByIDs(ctx, tx, empIDs)
		if err != nil {
			return err
		}
		for _, r := range rows {
			c := changeRequest(r, people[r.EmployeeID].Name)
			if c.ApprovalID, err = s.approvals.InstanceFor(ctx, tx, RequestTypeProfileChange, r.ID); err != nil {
				return err
			}
			out = append(out, c)
		}
		return nil
	})
	return out, err
}

// applyChange applies an approved request.
func (s *Service) applyChange(ctx context.Context, tx pgx.Tx, q *store.Queries, r store.ProfileChangeRequest) error {
	raw, err := s.keys.Open(ctx, tx, r.PayloadEnc, payloadAAD(r.ID))
	if err != nil {
		return err
	}
	var p changePayload
	if err := json.Unmarshal(raw, &p); err != nil {
		return err
	}
	switch r.Kind {
	case KindLegalName:
		if err := q.SetLegalName(ctx, store.SetLegalNameParams{ID: r.EmployeeID, LegalName: &p.LegalName, Now: s.clock.Now()}); err != nil {
			return err
		}
		return s.audit.Record(ctx, tx, audit.Event{Action: "employee.legal_name_set", EntityType: "employee", EntityID: r.EmployeeID})
	case KindBankAccount:
		return s.writeBank(ctx, tx, q, r.EmployeeID, *p.BankAccount)
	case KindGovernmentID:
		return s.writeID(ctx, tx, q, r.EmployeeID, *p.GovernmentID)
	}
	return nil
}

func (s *Service) decide(ctx context.Context, tx pgx.Tx, q *store.Queries, r store.ProfileChangeRequest, status string, by *uuid.UUID, note *string) (ChangeRequest, error) {
	if r.Status != "pending" {
		return ChangeRequest{}, ErrNotPending
	}
	d, err := q.DecideChangeRequest(ctx, store.DecideChangeRequestParams{ID: r.ID, Status: status, DecidedBy: by, Now: s.clock.Now(), DecisionNote: note})
	if err != nil {
		return ChangeRequest{}, err
	}
	if err := s.audit.Record(ctx, tx, audit.Event{Action: "profile_change." + status, EntityType: "profile_change_request", EntityID: r.ID,
		Data: map[string]any{"kind": r.Kind}}); err != nil {
		return ChangeRequest{}, err
	}
	e, err := q.GetEmployee(ctx, r.EmployeeID)
	if err != nil {
		return ChangeRequest{}, err
	}
	return changeRequest(d, FullName(e)), nil
}

// RequestTypeProfileChange is the approval request type for profile changes.
const RequestTypeProfileChange = "profile_change"

// ChangeApprovals implements the approval engine's callbacks for profile
// change requests. The engine decides; this applies the outcome.
type ChangeApprovals struct{ s *Service }

// ChangeApprovals returns the callbacks to register with the engine.
func (s *Service) ChangeApprovals() ChangeApprovals { return ChangeApprovals{s} }

// OnApproved applies the requested change.
func (c ChangeApprovals) OnApproved(ctx context.Context, tx pgx.Tx, subjectID uuid.UUID) error {
	q := store.New(tx)
	r, err := q.GetChangeRequestForUpdate(ctx, subjectID)
	if err != nil {
		return err
	}
	if err := c.s.applyChange(ctx, tx, q, r); err != nil {
		return err
	}
	_, err = c.s.decide(ctx, tx, q, r, "approved", approver(ctx), nil)
	return err
}

// OnRejected records the rejection and its reason.
func (c ChangeApprovals) OnRejected(ctx context.Context, tx pgx.Tx, subjectID uuid.UUID, reason string) error {
	q := store.New(tx)
	r, err := q.GetChangeRequestForUpdate(ctx, subjectID)
	if err != nil {
		return err
	}
	_, err = c.s.decide(ctx, tx, q, r, "rejected", approver(ctx), &reason)
	return err
}

// Summary describes the request with masked values only.
func (c ChangeApprovals) Summary(ctx context.Context, tx pgx.Tx, subjectID uuid.UUID) (map[string]string, error) {
	r, err := store.New(tx).GetChangeRequestForUpdate(ctx, subjectID)
	if err != nil {
		return nil, err
	}
	out := changeRequest(r, "").Summary
	out["kind"] = r.Kind
	return out, nil
}

func approver(ctx context.Context) *uuid.UUID {
	if p, ok := authz.FromContext(ctx); ok {
		return &p.UserID
	}
	return nil
}
