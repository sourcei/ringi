-- name: ListLeaveTypes :many
SELECT * FROM leave_types WHERE (@include_archived::boolean OR archived_at IS NULL) ORDER BY lower(name), id;

-- name: GetLeaveType :one
SELECT * FROM leave_types WHERE id = @id;

-- name: CreateLeaveType :one
INSERT INTO leave_types (id, tenant_id, code, name, paid, allow_half_day, attachment_after_days, eligible_gender, min_tenure_days, tracks_balance, created_at, updated_at)
VALUES (@id, @tenant_id, @code, @name, @paid, @allow_half_day, sqlc.narg('attachment_after_days'), sqlc.narg('eligible_gender'), @min_tenure_days, @tracks_balance, @now, @now)
RETURNING *;

-- name: UpdateLeaveType :one
UPDATE leave_types SET code = @code, name = @name, paid = @paid, allow_half_day = @allow_half_day,
    attachment_after_days = sqlc.narg('attachment_after_days'), eligible_gender = sqlc.narg('eligible_gender'),
    min_tenure_days = @min_tenure_days, tracks_balance = @tracks_balance, updated_at = @now
WHERE id = @id AND archived_at IS NULL
RETURNING *;

-- name: ArchiveLeaveType :execrows
UPDATE leave_types SET archived_at = sqlc.arg(now)::timestamptz, updated_at = sqlc.arg(now)::timestamptz WHERE id = @id AND archived_at IS NULL;

-- name: ListLeavePolicies :many
SELECT * FROM leave_policies WHERE (@include_archived::boolean OR archived_at IS NULL) ORDER BY lower(name), id;

-- name: GetLeavePolicy :one
SELECT * FROM leave_policies WHERE id = @id;

-- name: CreateLeavePolicy :one
INSERT INTO leave_policies (id, tenant_id, name, created_at, updated_at) VALUES (@id, @tenant_id, @name, @now, @now) RETURNING *;

-- name: RenameLeavePolicy :one
UPDATE leave_policies SET name = @name, updated_at = @now WHERE id = @id AND archived_at IS NULL RETURNING *;

-- name: ArchiveLeavePolicy :execrows
UPDATE leave_policies SET archived_at = sqlc.arg(now)::timestamptz, updated_at = sqlc.arg(now)::timestamptz WHERE id = @id AND archived_at IS NULL;

-- name: ListRules :many
SELECT * FROM leave_policy_rules WHERE policy_id = ANY(@policy_ids::uuid[]) ORDER BY policy_id, leave_type_id, effective_from;

-- name: DeleteRules :exec
DELETE FROM leave_policy_rules WHERE policy_id = @policy_id;

-- name: InsertRule :exec
INSERT INTO leave_policy_rules (id, tenant_id, policy_id, leave_type_id, effective_from, effective_to, accrual, annual_amount, prorate_joiners,
    carry_forward_max, carry_forward_expiry_months, max_consecutive_days, allow_negative)
VALUES (@id, @tenant_id, @policy_id, @leave_type_id, @effective_from, sqlc.narg('effective_to'), @accrual, @annual_amount, @prorate_joiners,
    sqlc.narg('carry_forward_max'), sqlc.narg('carry_forward_expiry_months'), sqlc.narg('max_consecutive_days'), @allow_negative);

-- name: ListAssignments :many
SELECT * FROM leave_policy_assignments WHERE policy_id = ANY(@policy_ids::uuid[]) ORDER BY policy_id, scope, effective_from;

-- name: DeleteAssignments :exec
DELETE FROM leave_policy_assignments WHERE policy_id = @policy_id;

-- name: InsertAssignment :exec
INSERT INTO leave_policy_assignments (id, tenant_id, policy_id, scope, scope_id, effective_from, effective_to)
VALUES (@id, @tenant_id, @policy_id, @scope, @scope_id, @effective_from, sqlc.narg('effective_to'));

-- name: EffectivePolicy :one
-- The most specific active assignment covering an employee on a date.
SELECT a.policy_id FROM leave_policy_assignments a
JOIN leave_policies p ON p.id = a.policy_id AND p.archived_at IS NULL
WHERE sqlc.arg(on_date)::date BETWEEN a.effective_from AND coalesce(a.effective_to, 'infinity'::date)
  AND ((a.scope = 'employee' AND a.scope_id = @employee_id)
    OR (a.scope = 'designation' AND a.scope_id = sqlc.narg('designation_id'))
    OR (a.scope = 'department' AND a.scope_id = sqlc.narg('department_id'))
    OR (a.scope = 'company' AND a.scope_id = @company_id))
ORDER BY CASE a.scope WHEN 'employee' THEN 1 WHEN 'designation' THEN 2 WHEN 'department' THEN 3 ELSE 4 END
LIMIT 1;

-- name: RulesOn :many
SELECT * FROM leave_policy_rules
WHERE policy_id = @policy_id AND sqlc.arg(on_date)::date BETWEEN effective_from AND coalesce(effective_to, 'infinity'::date);
