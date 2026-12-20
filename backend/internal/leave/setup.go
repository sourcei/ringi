package leave

import (
	"context"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/sourcei/ringi/backend/internal/audit"
	"github.com/sourcei/ringi/backend/internal/leave/store"
	"github.com/sourcei/ringi/backend/internal/platform/authz"
	"github.com/sourcei/ringi/backend/internal/platform/civil"
	"github.com/sourcei/ringi/backend/internal/platform/db"
	"github.com/sourcei/ringi/backend/internal/platform/ids"
	"github.com/sourcei/ringi/backend/internal/platform/problem"
)

// TypeInput creates or updates a leave type.
type TypeInput struct {
	Code, Name          string
	Paid                bool
	AllowHalfDay        bool
	TracksBalance       bool
	AttachmentAfterDays *int32
	EligibleGender      *string
	MinTenureDays       int32
}

// ListTypes lists leave types; everyone signed in may read them.
func (s *Service) ListTypes(ctx context.Context, includeArchived bool) (out []store.LeaveType, err error) {
	err = s.tx(ctx, func(ctx context.Context, _ pgx.Tx, q *store.Queries, _ authz.Principal) error {
		out, err = q.ListLeaveTypes(ctx, includeArchived)
		return err
	})
	return out, err
}

// CreateType adds a leave type.
func (s *Service) CreateType(ctx context.Context, in TypeInput) (out store.LeaveType, err error) {
	err = s.tx(ctx, func(ctx context.Context, tx pgx.Tx, q *store.Queries, p authz.Principal) error {
		if err := s.policy.CanManageSetup(p); err != nil {
			return err
		}
		out, err = q.CreateLeaveType(ctx, store.CreateLeaveTypeParams{ID: ids.New(), TenantID: p.TenantID, Code: strings.TrimSpace(in.Code),
			Name: strings.TrimSpace(in.Name), Paid: in.Paid, AllowHalfDay: in.AllowHalfDay, AttachmentAfterDays: in.AttachmentAfterDays,
			EligibleGender: in.EligibleGender, MinTenureDays: in.MinTenureDays, TracksBalance: in.TracksBalance, Now: s.clock.Now()})
		if err != nil {
			return mapErr(err)
		}
		return s.audit.Record(ctx, tx, audit.Event{Action: "leave_type.created", EntityType: "leave_type", EntityID: out.ID, Data: map[string]any{"code": out.Code}})
	})
	return out, err
}

// UpdateType changes a leave type.
func (s *Service) UpdateType(ctx context.Context, id uuid.UUID, in TypeInput) (out store.LeaveType, err error) {
	err = s.tx(ctx, func(ctx context.Context, tx pgx.Tx, q *store.Queries, p authz.Principal) error {
		if err := s.policy.CanManageSetup(p); err != nil {
			return err
		}
		out, err = q.UpdateLeaveType(ctx, store.UpdateLeaveTypeParams{ID: id, Code: strings.TrimSpace(in.Code), Name: strings.TrimSpace(in.Name),
			Paid: in.Paid, AllowHalfDay: in.AllowHalfDay, AttachmentAfterDays: in.AttachmentAfterDays, EligibleGender: in.EligibleGender,
			MinTenureDays: in.MinTenureDays, TracksBalance: in.TracksBalance, Now: s.clock.Now()})
		if err != nil {
			return mapErr(err)
		}
		return s.audit.Record(ctx, tx, audit.Event{Action: "leave_type.updated", EntityType: "leave_type", EntityID: id})
	})
	return out, err
}

// ArchiveType hides a leave type from new requests.
func (s *Service) ArchiveType(ctx context.Context, id uuid.UUID) error {
	return s.tx(ctx, func(ctx context.Context, tx pgx.Tx, q *store.Queries, p authz.Principal) error {
		if err := s.policy.CanManageSetup(p); err != nil {
			return err
		}
		n, err := q.ArchiveLeaveType(ctx, store.ArchiveLeaveTypeParams{ID: id, Now: s.clock.Now()})
		if err != nil {
			return err
		}
		if n == 0 {
			return ErrNotFound
		}
		return s.audit.Record(ctx, tx, audit.Event{Action: "leave_type.archived", EntityType: "leave_type", EntityID: id})
	})
}

// RuleInput is one entitlement rule.
type RuleInput struct {
	LeaveTypeID        uuid.UUID
	From               civil.Date
	To                 *civil.Date
	Accrual            string
	Annual             int64
	ProrateJoiners     bool
	CarryForwardMax    *int64
	CarryExpiryMonths  *int32
	MaxConsecutiveDays *int32
	AllowNegative      bool
}

// AssignmentInput says who a policy applies to.
type AssignmentInput struct {
	Scope   string
	ScopeID uuid.UUID
	From    civil.Date
	To      *civil.Date
}

// PolicyInput replaces a policy.
type PolicyInput struct {
	Name        string
	Rules       []RuleInput
	Assignments []AssignmentInput
}

// PolicyView is a policy with rules, assignments and scope names.
type PolicyView struct {
	Policy      store.LeavePolicy
	Rules       []store.LeavePolicyRule
	Assignments []store.LeavePolicyAssignment
	ScopeNames  map[uuid.UUID]string
}

// ListPolicies returns policies with their rules and assignments (HR).
func (s *Service) ListPolicies(ctx context.Context, includeArchived bool) (out []PolicyView, err error) {
	err = s.tx(ctx, func(ctx context.Context, tx pgx.Tx, q *store.Queries, p authz.Principal) error {
		if err := s.policy.CanManageSetup(p); err != nil {
			return err
		}
		rows, err := q.ListLeavePolicies(ctx, includeArchived)
		if err != nil {
			return err
		}
		out, err = s.policyViews(ctx, tx, q, rows)
		return err
	})
	return out, err
}

// GetPolicy returns one policy (HR).
func (s *Service) GetPolicy(ctx context.Context, id uuid.UUID) (out PolicyView, err error) {
	err = s.tx(ctx, func(ctx context.Context, tx pgx.Tx, q *store.Queries, p authz.Principal) error {
		if err := s.policy.CanManageSetup(p); err != nil {
			return err
		}
		out, err = s.loadPolicy(ctx, tx, q, id)
		return err
	})
	return out, err
}

func (s *Service) loadPolicy(ctx context.Context, tx pgx.Tx, q *store.Queries, id uuid.UUID) (PolicyView, error) {
	row, err := q.GetLeavePolicy(ctx, id)
	if err != nil {
		return PolicyView{}, mapErr(err)
	}
	views, err := s.policyViews(ctx, tx, q, []store.LeavePolicy{row})
	if err != nil {
		return PolicyView{}, err
	}
	return views[0], nil
}

func (s *Service) policyViews(ctx context.Context, tx pgx.Tx, q *store.Queries, rows []store.LeavePolicy) ([]PolicyView, error) {
	idList := make([]uuid.UUID, 0, len(rows))
	for _, r := range rows {
		idList = append(idList, r.ID)
	}
	rules, err := q.ListRules(ctx, idList)
	if err != nil {
		return nil, err
	}
	assigns, err := q.ListAssignments(ctx, idList)
	if err != nil {
		return nil, err
	}
	names, err := s.org.Names(ctx, tx)
	if err != nil {
		return nil, err
	}
	var empIDs []uuid.UUID
	for _, a := range assigns {
		if a.Scope == "employee" {
			empIDs = append(empIDs, a.ScopeID)
		}
	}
	people, err := s.people.People(ctx, tx, empIDs)
	if err != nil {
		return nil, err
	}
	for id, p := range people {
		names[id] = p.Name
	}
	out := make([]PolicyView, 0, len(rows))
	for _, r := range rows {
		v := PolicyView{Policy: r, ScopeNames: names, Rules: []store.LeavePolicyRule{}, Assignments: []store.LeavePolicyAssignment{}}
		for _, rule := range rules {
			if rule.PolicyID == r.ID {
				v.Rules = append(v.Rules, rule)
			}
		}
		for _, a := range assigns {
			if a.PolicyID == r.ID {
				v.Assignments = append(v.Assignments, a)
			}
		}
		out = append(out, v)
	}
	return out, nil
}

// CreatePolicy adds a policy.
func (s *Service) CreatePolicy(ctx context.Context, in PolicyInput) (out PolicyView, err error) {
	err = s.tx(ctx, func(ctx context.Context, tx pgx.Tx, q *store.Queries, p authz.Principal) error {
		if err := s.policy.CanManageSetup(p); err != nil {
			return err
		}
		row, err := q.CreateLeavePolicy(ctx, store.CreateLeavePolicyParams{ID: ids.New(), TenantID: p.TenantID, Name: strings.TrimSpace(in.Name), Now: s.clock.Now()})
		if err != nil {
			return mapErr(err)
		}
		if err := s.writePolicy(ctx, tx, q, p, row.ID, in); err != nil {
			return err
		}
		if err := s.audit.Record(ctx, tx, audit.Event{Action: "leave_policy.created", EntityType: "leave_policy", EntityID: row.ID,
			Data: map[string]any{"rules": len(in.Rules), "assignments": len(in.Assignments)}}); err != nil {
			return err
		}
		out, err = s.loadPolicy(ctx, tx, q, row.ID)
		return err
	})
	return out, err
}

// UpdatePolicy replaces a policy's name, rules and assignments. Ledger
// entries already posted stay as they are.
func (s *Service) UpdatePolicy(ctx context.Context, id uuid.UUID, in PolicyInput) (out PolicyView, err error) {
	err = s.tx(ctx, func(ctx context.Context, tx pgx.Tx, q *store.Queries, p authz.Principal) error {
		if err := s.policy.CanManageSetup(p); err != nil {
			return err
		}
		if _, err := q.RenameLeavePolicy(ctx, store.RenameLeavePolicyParams{ID: id, Name: strings.TrimSpace(in.Name), Now: s.clock.Now()}); err != nil {
			return mapErr(err)
		}
		if err := q.DeleteRules(ctx, id); err != nil {
			return err
		}
		if err := q.DeleteAssignments(ctx, id); err != nil {
			return err
		}
		if err := s.writePolicy(ctx, tx, q, p, id, in); err != nil {
			return err
		}
		if err := s.audit.Record(ctx, tx, audit.Event{Action: "leave_policy.updated", EntityType: "leave_policy", EntityID: id,
			Data: map[string]any{"rules": len(in.Rules), "assignments": len(in.Assignments)}}); err != nil {
			return err
		}
		out, err = s.loadPolicy(ctx, tx, q, id)
		return err
	})
	return out, err
}

func (s *Service) writePolicy(ctx context.Context, tx pgx.Tx, q *store.Queries, p authz.Principal, policyID uuid.UUID, in PolicyInput) error {
	for i, r := range in.Rules {
		if r.To != nil && r.To.Before(r.From) {
			return problem.Validation(problem.FieldError{Field: "rules." + itoa(i) + ".effective_to", Code: "before_start"})
		}
		if err := q.InsertRule(ctx, store.InsertRuleParams{ID: ids.New(), TenantID: p.TenantID, PolicyID: policyID, LeaveTypeID: r.LeaveTypeID,
			EffectiveFrom: r.From, EffectiveTo: r.To, Accrual: r.Accrual, AnnualAmount: r.Annual, ProrateJoiners: r.ProrateJoiners,
			CarryForwardMax: r.CarryForwardMax, CarryForwardExpiryMonths: r.CarryExpiryMonths, MaxConsecutiveDays: r.MaxConsecutiveDays,
			AllowNegative: r.AllowNegative}); err != nil {
			return mapErr(err)
		}
	}
	names, err := s.org.Names(ctx, tx)
	if err != nil {
		return err
	}
	for i, a := range in.Assignments {
		field := "assignments." + itoa(i)
		if a.To != nil && a.To.Before(a.From) {
			return problem.Validation(problem.FieldError{Field: field + ".effective_to", Code: "before_start"})
		}
		// The scope must exist in this tenant (RLS hides other tenants' ids).
		if a.Scope == "employee" {
			if _, err := s.people.Person(ctx, tx, a.ScopeID); err != nil {
				return problem.Validation(problem.FieldError{Field: field + ".scope_id", Code: "invalid"})
			}
		} else if _, ok := names[a.ScopeID]; !ok {
			return problem.Validation(problem.FieldError{Field: field + ".scope_id", Code: "invalid"})
		}
		if err := q.InsertAssignment(ctx, store.InsertAssignmentParams{ID: ids.New(), TenantID: p.TenantID, PolicyID: policyID, Scope: a.Scope,
			ScopeID: a.ScopeID, EffectiveFrom: a.From, EffectiveTo: a.To}); err != nil {
			return mapErr(err)
		}
	}
	return nil
}

// ArchivePolicy stops a policy (no further accruals).
func (s *Service) ArchivePolicy(ctx context.Context, id uuid.UUID) error {
	return s.tx(ctx, func(ctx context.Context, tx pgx.Tx, q *store.Queries, p authz.Principal) error {
		if err := s.policy.CanManageSetup(p); err != nil {
			return err
		}
		n, err := q.ArchiveLeavePolicy(ctx, store.ArchiveLeavePolicyParams{ID: id, Now: s.clock.Now()})
		if err != nil {
			return err
		}
		if n == 0 {
			return ErrNotFound
		}
		return s.audit.Record(ctx, tx, audit.Event{Action: "leave_policy.archived", EntityType: "leave_policy", EntityID: id})
	})
}

// ruleFor returns the rule covering an employee and leave type on a date.
func (s *Service) ruleFor(ctx context.Context, q *store.Queries, p Person, typeID uuid.UUID, on civil.Date) (*store.LeavePolicyRule, error) {
	rules, err := s.rulesFor(ctx, q, p, on)
	if err != nil {
		return nil, err
	}
	for i := range rules {
		if rules[i].LeaveTypeID == typeID {
			return &rules[i], nil
		}
	}
	return nil, nil
}

// rulesFor returns all rules of the employee's effective policy on a date.
func (s *Service) rulesFor(ctx context.Context, q *store.Queries, p Person, on civil.Date) ([]store.LeavePolicyRule, error) {
	policyID, err := q.EffectivePolicy(ctx, store.EffectivePolicyParams{OnDate: on, EmployeeID: p.ID, DesignationID: p.DesigID,
		DepartmentID: p.DeptID, CompanyID: p.CompanyID})
	if db.IsNoRows(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return q.RulesOn(ctx, store.RulesOnParams{PolicyID: policyID, OnDate: on})
}

func itoa(i int) string {
	const digits = "0123456789"
	if i < 10 {
		return digits[i : i+1]
	}
	return itoa(i/10) + digits[i%10:i%10+1]
}
