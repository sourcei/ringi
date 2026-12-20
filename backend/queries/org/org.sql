-- name: ListCompanies :many
SELECT * FROM companies
WHERE (@include_archived::boolean OR archived_at IS NULL)
  AND (sqlc.narg('after_id')::uuid IS NULL OR (lower(name), id) > (@after_key::text, sqlc.narg('after_id')::uuid))
ORDER BY lower(name), id
LIMIT @row_limit;

-- name: GetCompany :one
SELECT * FROM companies WHERE id = @id;

-- name: CreateCompany :one
INSERT INTO companies (id, tenant_id, name, legal_name, country_code, currency_code, created_at, updated_at)
VALUES (@id, @tenant_id, @name, sqlc.narg('legal_name'), @country_code, @currency_code, @now, @now)
RETURNING *;

-- name: UpdateCompany :one
UPDATE companies SET name = @name, legal_name = sqlc.narg('legal_name'), country_code = @country_code, currency_code = @currency_code, updated_at = @now
WHERE id = @id AND archived_at IS NULL
RETURNING *;

-- name: ArchiveCompany :execrows
UPDATE companies SET archived_at = sqlc.arg(now)::timestamptz, updated_at = sqlc.arg(now)::timestamptz WHERE id = @id AND archived_at IS NULL;

-- name: ListBranches :many
SELECT * FROM branches
WHERE (@include_archived::boolean OR archived_at IS NULL)
  AND (sqlc.narg('company_id')::uuid IS NULL OR company_id = sqlc.narg('company_id'))
  AND (sqlc.narg('after_id')::uuid IS NULL OR (lower(name), id) > (@after_key::text, sqlc.narg('after_id')::uuid))
ORDER BY lower(name), id
LIMIT @row_limit;

-- name: GetBranch :one
SELECT * FROM branches WHERE id = @id;

-- name: CreateBranch :one
INSERT INTO branches (id, tenant_id, company_id, name, address, time_zone, holiday_calendar_id, latitude, longitude, geofence_radius_m, region, created_at, updated_at)
VALUES (@id, @tenant_id, @company_id, @name, sqlc.narg('address'), @time_zone, sqlc.narg('holiday_calendar_id'), sqlc.narg('latitude'), sqlc.narg('longitude'), sqlc.narg('geofence_radius_m'), sqlc.narg('region'), @now, @now)
RETURNING *;

-- name: UpdateBranch :one
UPDATE branches SET company_id = @company_id, name = @name, address = sqlc.narg('address'), time_zone = @time_zone, holiday_calendar_id = sqlc.narg('holiday_calendar_id'), latitude = sqlc.narg('latitude'), longitude = sqlc.narg('longitude'), geofence_radius_m = sqlc.narg('geofence_radius_m'), region = sqlc.narg('region'), updated_at = @now
WHERE id = @id AND archived_at IS NULL
RETURNING *;

-- name: ArchiveBranch :execrows
UPDATE branches SET archived_at = sqlc.arg(now)::timestamptz, updated_at = sqlc.arg(now)::timestamptz WHERE id = @id AND archived_at IS NULL;

-- name: ListDepartments :many
SELECT * FROM departments
WHERE (@include_archived::boolean OR archived_at IS NULL)
  AND (sqlc.narg('company_id')::uuid IS NULL OR company_id = sqlc.narg('company_id'))
  AND (sqlc.narg('after_id')::uuid IS NULL OR (lower(name), id) > (@after_key::text, sqlc.narg('after_id')::uuid))
ORDER BY lower(name), id
LIMIT @row_limit;

-- name: GetDepartment :one
SELECT * FROM departments WHERE id = @id;

-- name: CreateDepartment :one
INSERT INTO departments (id, tenant_id, company_id, parent_id, name, created_at, updated_at)
VALUES (@id, @tenant_id, @company_id, sqlc.narg('parent_id'), @name, @now, @now)
RETURNING *;

-- name: UpdateDepartment :one
UPDATE departments SET company_id = @company_id, parent_id = sqlc.narg('parent_id'), name = @name, updated_at = @now
WHERE id = @id AND archived_at IS NULL
RETURNING *;

-- name: ArchiveDepartment :execrows
UPDATE departments SET archived_at = sqlc.arg(now)::timestamptz, updated_at = sqlc.arg(now)::timestamptz WHERE id = @id AND archived_at IS NULL;

-- name: ListDesignations :many
SELECT * FROM designations
WHERE (@include_archived::boolean OR archived_at IS NULL)
  AND (sqlc.narg('after_id')::uuid IS NULL OR (lower(name), id) > (@after_key::text, sqlc.narg('after_id')::uuid))
ORDER BY lower(name), id
LIMIT @row_limit;

-- name: GetDesignation :one
SELECT * FROM designations WHERE id = @id;

-- name: CreateDesignation :one
INSERT INTO designations (id, tenant_id, name, grade, created_at, updated_at)
VALUES (@id, @tenant_id, @name, sqlc.narg('grade'), @now, @now)
RETURNING *;

-- name: UpdateDesignation :one
UPDATE designations SET name = @name, grade = sqlc.narg('grade'), updated_at = @now
WHERE id = @id AND archived_at IS NULL
RETURNING *;

-- name: ArchiveDesignation :execrows
UPDATE designations SET archived_at = sqlc.arg(now)::timestamptz, updated_at = sqlc.arg(now)::timestamptz WHERE id = @id AND archived_at IS NULL;

-- name: ListHolidayCalendars :many
SELECT * FROM holiday_calendars
WHERE (@include_archived::boolean OR archived_at IS NULL)
  AND (sqlc.narg('after_id')::uuid IS NULL OR (lower(name), id) > (@after_key::text, sqlc.narg('after_id')::uuid))
ORDER BY lower(name), id
LIMIT @row_limit;

-- name: GetHolidayCalendar :one
SELECT * FROM holiday_calendars WHERE id = @id;

-- name: CreateHolidayCalendar :one
INSERT INTO holiday_calendars (id, tenant_id, name, country_code, weekly_off_days, created_at, updated_at)
VALUES (@id, @tenant_id, @name, sqlc.narg('country_code'), @weekly_off_days::smallint[], @now, @now)
RETURNING *;

-- name: UpdateHolidayCalendar :one
UPDATE holiday_calendars SET name = @name, country_code = sqlc.narg('country_code'), weekly_off_days = @weekly_off_days::smallint[], updated_at = @now
WHERE id = @id AND archived_at IS NULL
RETURNING *;

-- name: ArchiveHolidayCalendar :execrows
UPDATE holiday_calendars SET archived_at = sqlc.arg(now)::timestamptz, updated_at = sqlc.arg(now)::timestamptz WHERE id = @id AND archived_at IS NULL;

-- name: ListHolidays :many
SELECT * FROM holidays
WHERE calendar_id = @calendar_id
  AND (sqlc.narg('year')::int IS NULL OR extract(year FROM date)::int = sqlc.narg('year')::int
       OR (recurring AND extract(year FROM date)::int <= sqlc.narg('year')::int))
ORDER BY date;

-- name: CreateHoliday :one
INSERT INTO holidays (id, tenant_id, calendar_id, date, name, optional, recurring, regions, created_at, updated_at)
VALUES (@id, @tenant_id, @calendar_id, @date, @name, @optional, @recurring, @regions, @now, @now)
RETURNING *;

-- name: UpdateHoliday :one
UPDATE holidays SET date = @date, name = @name, optional = @optional, recurring = @recurring, regions = @regions, updated_at = @now
WHERE id = @id AND calendar_id = @calendar_id
RETURNING *;

-- name: DeleteHoliday :execrows
DELETE FROM holidays WHERE id = @id AND calendar_id = @calendar_id;

-- name: HolidaysBetween :many
-- Holidays of a calendar that may fall within [from, to]: one-off holidays in
-- the range, and yearly ones that started on or before its end. The caller
-- expands yearly holidays to their dates.
SELECT * FROM holidays
WHERE calendar_id = @calendar_id
  AND ((NOT recurring AND date BETWEEN @from_date AND @to_date) OR (recurring AND date <= @to_date))
ORDER BY date;
