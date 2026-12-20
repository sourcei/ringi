-- name: CreateLeaveRequest :one
INSERT INTO leave_requests (id, tenant_id, employee_id, leave_type_id, start_date, end_date, start_half, end_half, amount, reason, attachment_id, status, created_at, updated_at)
VALUES (@id, @tenant_id, @employee_id, @leave_type_id, @start_date, @end_date, @start_half, @end_half, @amount, sqlc.narg('reason'), sqlc.narg('attachment_id'), 'pending', @now, @now)
RETURNING *;

-- name: GetLeaveRequest :one
SELECT * FROM leave_requests WHERE id = @id;

-- name: GetLeaveRequestForUpdate :one
SELECT * FROM leave_requests WHERE id = @id FOR UPDATE;

-- name: SetLeaveStatus :one
UPDATE leave_requests SET status = @status, decision_note = sqlc.narg('decision_note'), decided_by = sqlc.narg('decided_by'),
    decided_at = sqlc.narg('decided_at'), cancelled_by = sqlc.narg('cancelled_by'), updated_at = @now
WHERE id = @id
RETURNING *;

-- name: OverlappingRequests :one
SELECT count(*) FROM leave_requests
WHERE employee_id = @employee_id AND status IN ('pending', 'approved')
  AND start_date <= sqlc.arg(to_date)::date AND end_date >= sqlc.arg(from_date)::date;

-- name: PendingAmount :one
SELECT coalesce(sum(amount), 0)::bigint FROM leave_requests
WHERE employee_id = @employee_id AND leave_type_id = @leave_type_id AND status = 'pending';

-- name: PendingAmounts :many
SELECT leave_type_id, sum(amount)::bigint AS total FROM leave_requests
WHERE employee_id = @employee_id AND status = 'pending'
GROUP BY leave_type_id;

-- name: ListLeaveRequests :many
SELECT * FROM leave_requests
WHERE (sqlc.narg('employee_ids')::uuid[] IS NULL OR employee_id = ANY(sqlc.narg('employee_ids')::uuid[]))
  AND (sqlc.narg('status')::text IS NULL OR status = sqlc.narg('status'))
  AND (sqlc.narg('after_date')::date IS NULL OR (start_date, id) < (sqlc.narg('after_date')::date, sqlc.narg('after_id')::uuid))
ORDER BY start_date DESC, id DESC
LIMIT @row_limit;

-- name: LeaveInRange :many
SELECT * FROM leave_requests
WHERE status IN ('pending', 'approved')
  AND (sqlc.narg('employee_ids')::uuid[] IS NULL OR employee_id = ANY(sqlc.narg('employee_ids')::uuid[]))
  AND start_date <= sqlc.arg(to_date)::date AND end_date >= sqlc.arg(from_date)::date
ORDER BY start_date, id;
