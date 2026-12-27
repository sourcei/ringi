-- name: GetTimesheetByWeek :one
SELECT * FROM timesheets WHERE employee_id = @employee_id AND week_start = @week_start;

-- name: GetTimesheetByWeekForUpdate :one
SELECT * FROM timesheets WHERE employee_id = @employee_id AND week_start = @week_start FOR UPDATE;

-- name: GetTimesheet :one
SELECT * FROM timesheets WHERE id = @id;

-- name: GetTimesheetForUpdate :one
SELECT * FROM timesheets WHERE id = @id FOR UPDATE;

-- name: CreateTimesheet :one
INSERT INTO timesheets (id, tenant_id, employee_id, week_start, status, created_at, updated_at)
VALUES (@id, @tenant_id, @employee_id, @week_start, 'draft', @now, @now)
RETURNING *;

-- name: SetTimesheetStatus :one
UPDATE timesheets SET status = @status, updated_at = @now WHERE id = @id RETURNING *;

-- name: TimesheetsForWeek :many
SELECT * FROM timesheets WHERE week_start = @week_start AND employee_id = ANY(@employee_ids::uuid[]);

-- name: ListEmployeeTimesheets :many
SELECT * FROM timesheets
WHERE employee_id = @employee_id
  AND (sqlc.narg('after_week')::date IS NULL OR (week_start, id) < (sqlc.narg('after_week')::date, sqlc.narg('after_id')::uuid))
ORDER BY week_start DESC, id DESC
LIMIT @row_limit;

-- name: DeleteEntries :exec
DELETE FROM timesheet_entries WHERE timesheet_id = @timesheet_id;

-- name: InsertEntry :exec
INSERT INTO timesheet_entries (id, tenant_id, timesheet_id, task_id, work_date, minutes, note, created_at)
VALUES (@id, @tenant_id, @timesheet_id, @task_id, @work_date, @minutes, sqlc.narg('note'), @now);

-- name: ListEntries :many
SELECT e.*, t.name AS task_name, t.billable, t.project_id, p.name AS project_name, c.name AS client_name
FROM timesheet_entries e
JOIN project_tasks t ON t.id = e.task_id
JOIN projects p ON p.id = t.project_id
LEFT JOIN clients c ON c.id = p.client_id
WHERE e.timesheet_id = ANY(@timesheet_ids::uuid[])
ORDER BY lower(p.name), lower(t.name), e.work_date;

-- name: CreateSubmission :one
INSERT INTO timesheet_submissions (id, tenant_id, timesheet_id, status, logged_minutes, submitted_by, submitted_at)
VALUES (@id, @tenant_id, @timesheet_id, 'pending', @logged_minutes, @submitted_by, @now)
RETURNING *;

-- name: GetSubmissionForUpdate :one
SELECT * FROM timesheet_submissions WHERE id = @id FOR UPDATE;

-- name: GetSubmission :one
SELECT * FROM timesheet_submissions WHERE id = @id;

-- name: PendingSubmission :one
SELECT * FROM timesheet_submissions WHERE timesheet_id = @timesheet_id AND status = 'pending' FOR UPDATE;

-- name: LatestSubmissions :many
SELECT DISTINCT ON (timesheet_id) * FROM timesheet_submissions
WHERE timesheet_id = ANY(@timesheet_ids::uuid[])
ORDER BY timesheet_id, submitted_at DESC, id DESC;

-- name: DecideSubmission :one
UPDATE timesheet_submissions SET status = @status, decided_by = sqlc.narg('decided_by'), decided_at = sqlc.arg(now)::timestamptz, decision_note = sqlc.narg('decision_note')
WHERE id = @id RETURNING *;

-- name: ApprovedTotalsByEmployee :many
SELECT s.employee_id,
       coalesce(sum(e.minutes), 0)::bigint AS logged_minutes,
       coalesce(sum(e.minutes) FILTER (WHERE t.billable), 0)::bigint AS billable_minutes
FROM timesheet_entries e
JOIN timesheets s ON s.id = e.timesheet_id
JOIN project_tasks t ON t.id = e.task_id
WHERE s.status = 'approved' AND s.employee_id = ANY(@employee_ids::uuid[])
  AND e.work_date BETWEEN sqlc.arg(from_date)::date AND sqlc.arg(to_date)::date
GROUP BY s.employee_id;

-- name: ApprovedTotalsByProject :many
SELECT p.id AS project_id, p.name AS project_name, p.code AS project_code, c.name AS client_name,
       (p.archived_at IS NOT NULL)::boolean AS archived, p.budget_minutes,
       coalesce(sum(e.minutes) FILTER (WHERE e.work_date BETWEEN sqlc.arg(from_date)::date AND sqlc.arg(to_date)::date), 0)::bigint AS logged_minutes,
       coalesce(sum(e.minutes) FILTER (WHERE t.billable AND e.work_date BETWEEN sqlc.arg(from_date)::date AND sqlc.arg(to_date)::date), 0)::bigint AS billable_minutes,
       coalesce(sum(e.minutes), 0)::bigint AS total_logged_minutes
FROM projects p
LEFT JOIN clients c ON c.id = p.client_id
LEFT JOIN project_tasks t ON t.project_id = p.id
LEFT JOIN timesheet_entries e ON e.task_id = t.id
    AND EXISTS (SELECT 1 FROM timesheets s WHERE s.id = e.timesheet_id AND s.status = 'approved')
GROUP BY p.id, c.name
HAVING p.archived_at IS NULL
    OR coalesce(sum(e.minutes) FILTER (WHERE e.work_date BETWEEN sqlc.arg(from_date)::date AND sqlc.arg(to_date)::date), 0) > 0
ORDER BY lower(p.name), p.id;
