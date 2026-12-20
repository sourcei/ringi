-- name: ListShiftTypes :many
SELECT * FROM shift_types WHERE (@include_archived::boolean OR active) ORDER BY lower(name);

-- name: GetShiftType :one
SELECT * FROM shift_types WHERE id = @id;

-- name: CreateShiftType :one
INSERT INTO shift_types (id, tenant_id, name, start_minute, end_minute, grace_minutes, half_day_minutes, absent_minutes, is_default, created_at, updated_at)
VALUES (@id, @tenant_id, @name, @start_minute, @end_minute, @grace_minutes, @half_day_minutes, @absent_minutes, @is_default, @now, @now)
RETURNING *;

-- name: UpdateShiftType :one
UPDATE shift_types SET name = @name, start_minute = @start_minute, end_minute = @end_minute, grace_minutes = @grace_minutes,
    half_day_minutes = @half_day_minutes, absent_minutes = @absent_minutes, is_default = @is_default, updated_at = @now
WHERE id = @id
RETURNING *;

-- name: ClearDefaultShift :exec
UPDATE shift_types SET is_default = false, updated_at = @now WHERE is_default AND id <> @keep_id;

-- name: ArchiveShiftType :one
UPDATE shift_types SET active = false, is_default = false, updated_at = @now WHERE id = @id RETURNING *;

-- name: DefaultShift :one
SELECT * FROM shift_types WHERE is_default AND active LIMIT 1;

-- name: InsertShiftAssignment :one
INSERT INTO shift_assignments (id, tenant_id, employee_id, shift_type_id, effective_from, effective_to, created_by, created_at)
VALUES (@id, @tenant_id, @employee_id, @shift_type_id, @effective_from, sqlc.narg('effective_to'), sqlc.narg('created_by'), @now)
RETURNING *;

-- name: OpenAssignmentBefore :one
-- The open-ended assignment that a new one starting on @from_date would cut short.
SELECT * FROM shift_assignments
WHERE employee_id = @employee_id AND effective_to IS NULL AND effective_from < sqlc.arg(from_date)::date
FOR UPDATE;

-- name: EndShiftAssignment :one
UPDATE shift_assignments SET effective_to = sqlc.arg(effective_to)::date WHERE id = @id RETURNING *;

-- name: GetShiftAssignment :one
SELECT * FROM shift_assignments WHERE id = @id;

-- name: DeleteShiftAssignment :exec
DELETE FROM shift_assignments WHERE id = @id;

-- name: ListShiftAssignments :many
SELECT * FROM shift_assignments
WHERE (effective_to IS NULL OR effective_to >= sqlc.arg(on_or_after)::date)
  AND (sqlc.narg('employee_id')::uuid IS NULL OR employee_id = sqlc.narg('employee_id'))
  AND (sqlc.narg('shift_type_id')::uuid IS NULL OR shift_type_id = sqlc.narg('shift_type_id'))
  AND (sqlc.narg('after_from')::date IS NULL OR (effective_from, id) < (sqlc.narg('after_from')::date, sqlc.narg('after_id')::uuid))
ORDER BY effective_from DESC, id DESC
LIMIT @row_limit;

-- name: AssignmentsBetween :many
-- Assignments overlapping a date range for some employees.
SELECT * FROM shift_assignments
WHERE employee_id = ANY(@employee_ids::uuid[])
  AND effective_from <= sqlc.arg(to_date)::date
  AND (effective_to IS NULL OR effective_to >= sqlc.arg(from_date)::date);
