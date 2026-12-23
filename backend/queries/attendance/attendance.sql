-- name: InsertCheckin :one
INSERT INTO checkins (id, tenant_id, employee_id, kind, at, source, latitude, longitude, accuracy_m, distance_m, within_geofence, branch_id, regularization_id, created_at)
VALUES (@id, @tenant_id, @employee_id, @kind, @at, @source, sqlc.narg('latitude'), sqlc.narg('longitude'), sqlc.narg('accuracy_m'),
        sqlc.narg('distance_m'), sqlc.narg('within_geofence'), sqlc.narg('branch_id'), sqlc.narg('regularization_id'), @now)
RETURNING *;

-- name: CheckinsBetween :many
SELECT * FROM checkins
WHERE employee_id = ANY(@employee_ids::uuid[]) AND at >= sqlc.arg(from_at)::timestamptz AND at < sqlc.arg(to_at)::timestamptz
ORDER BY employee_id, at, id;

-- name: UpsertAttendanceDay :exec
INSERT INTO attendance_days (tenant_id, employee_id, work_date, status, shift_type_id, first_in, last_out, worked_minutes, late_minutes,
    half_day_leave, holiday_name, regularized, computed_at)
VALUES (@tenant_id, @employee_id, @work_date, @status, sqlc.narg('shift_type_id'), sqlc.narg('first_in'), sqlc.narg('last_out'),
    @worked_minutes, @late_minutes, @half_day_leave, sqlc.narg('holiday_name'), @regularized, @now)
ON CONFLICT (tenant_id, employee_id, work_date) DO UPDATE SET
    status = EXCLUDED.status, shift_type_id = EXCLUDED.shift_type_id, first_in = EXCLUDED.first_in, last_out = EXCLUDED.last_out,
    worked_minutes = EXCLUDED.worked_minutes, late_minutes = EXCLUDED.late_minutes, half_day_leave = EXCLUDED.half_day_leave,
    holiday_name = EXCLUDED.holiday_name, regularized = EXCLUDED.regularized, computed_at = EXCLUDED.computed_at;

-- name: AttendanceDays :many
SELECT * FROM attendance_days
WHERE employee_id = ANY(@employee_ids::uuid[]) AND work_date BETWEEN sqlc.arg(from_date)::date AND sqlc.arg(to_date)::date
ORDER BY employee_id, work_date;

-- name: CreateRegularization :one
INSERT INTO regularization_requests (id, tenant_id, employee_id, work_date, check_in_at, check_out_at, reason, status, created_at, updated_at)
VALUES (@id, @tenant_id, @employee_id, @work_date, sqlc.narg('check_in_at'), sqlc.narg('check_out_at'), @reason, 'pending', @now, @now)
RETURNING *;

-- name: GetRegularization :one
SELECT * FROM regularization_requests WHERE id = @id;

-- name: GetRegularizationForUpdate :one
SELECT * FROM regularization_requests WHERE id = @id FOR UPDATE;

-- name: SetRegularizationStatus :one
UPDATE regularization_requests SET status = @status, decision_note = sqlc.narg('decision_note'), decided_by = sqlc.narg('decided_by'),
    decided_at = sqlc.narg('decided_at'), updated_at = @now
WHERE id = @id
RETURNING *;

-- name: ListRegularizations :many
SELECT * FROM regularization_requests
WHERE (sqlc.narg('employee_ids')::uuid[] IS NULL OR employee_id = ANY(sqlc.narg('employee_ids')::uuid[]))
  AND (sqlc.narg('status')::text IS NULL OR status = sqlc.narg('status'))
  AND (sqlc.narg('after_date')::date IS NULL OR (work_date, id) < (sqlc.narg('after_date')::date, sqlc.narg('after_id')::uuid))
ORDER BY work_date DESC, id DESC
LIMIT @row_limit;

-- name: RegularizedDays :many
SELECT DISTINCT employee_id, work_date FROM regularization_requests
WHERE status = 'approved' AND employee_id = ANY(@employee_ids::uuid[])
  AND work_date BETWEEN sqlc.arg(from_date)::date AND sqlc.arg(to_date)::date;

-- name: RegularizationsOn :many
SELECT * FROM regularization_requests
WHERE employee_id = @employee_id AND work_date = @work_date
ORDER BY created_at DESC, id DESC;
