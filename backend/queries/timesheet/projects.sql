-- name: ListClients :many
SELECT * FROM clients
WHERE (@include_archived::boolean OR archived_at IS NULL)
  AND (sqlc.narg('after_id')::uuid IS NULL OR (lower(name), id) > (@after_key::text, sqlc.narg('after_id')::uuid))
ORDER BY lower(name), id
LIMIT @row_limit;

-- name: GetClient :one
SELECT * FROM clients WHERE id = @id;

-- name: CreateClient :one
INSERT INTO clients (id, tenant_id, name, created_at, updated_at)
VALUES (@id, @tenant_id, @name, @now, @now)
RETURNING *;

-- name: UpdateClient :one
UPDATE clients SET name = @name, updated_at = @now WHERE id = @id RETURNING *;

-- name: ArchiveClient :execrows
UPDATE clients SET archived_at = sqlc.arg(now)::timestamptz, updated_at = sqlc.arg(now)::timestamptz WHERE id = @id AND archived_at IS NULL;

-- name: ListProjects :many
SELECT p.*, c.name AS client_name FROM projects p
LEFT JOIN clients c ON c.id = p.client_id
WHERE (@include_archived::boolean OR p.archived_at IS NULL)
  -- Only projects this person leads, or belongs to, when given.
  AND (sqlc.narg('lead_id')::uuid IS NULL OR EXISTS (SELECT 1 FROM project_members m WHERE m.project_id = p.id AND m.employee_id = sqlc.narg('lead_id')::uuid AND m.lead))
  AND (sqlc.narg('member_id')::uuid IS NULL OR EXISTS (SELECT 1 FROM project_members m WHERE m.project_id = p.id AND m.employee_id = sqlc.narg('member_id')::uuid))
  AND (sqlc.narg('after_id')::uuid IS NULL OR (lower(p.name), p.id) > (@after_key::text, sqlc.narg('after_id')::uuid))
ORDER BY lower(p.name), p.id
LIMIT @row_limit;

-- name: GetProject :one
SELECT p.*, c.name AS client_name FROM projects p
LEFT JOIN clients c ON c.id = p.client_id
WHERE p.id = @id;

-- name: CreateProject :one
INSERT INTO projects (id, tenant_id, client_id, name, key, track_time, code, description, budget_minutes, created_at, updated_at)
VALUES (@id, @tenant_id, sqlc.narg('client_id'), @name, @key, @track_time, sqlc.narg('code'), sqlc.narg('description'), sqlc.narg('budget_minutes'), @now, @now)
RETURNING id;

-- name: UpdateProject :execrows
UPDATE projects SET client_id = sqlc.narg('client_id'), name = @name, key = @key, track_time = @track_time, code = sqlc.narg('code'), description = sqlc.narg('description'),
    budget_minutes = sqlc.narg('budget_minutes'), updated_at = @now
WHERE id = @id;

-- name: ArchiveProject :execrows
UPDATE projects SET archived_at = sqlc.arg(now)::timestamptz, updated_at = sqlc.arg(now)::timestamptz WHERE id = @id AND archived_at IS NULL;

-- name: ListTasks :many
SELECT * FROM project_tasks WHERE project_id = ANY(@project_ids::uuid[])
ORDER BY archived_at IS NOT NULL, lower(name), id;

-- name: GetTask :one
SELECT * FROM project_tasks WHERE id = @id;

-- name: CreateTask :one
INSERT INTO project_tasks (id, tenant_id, project_id, name, billable, created_at, updated_at)
VALUES (@id, @tenant_id, @project_id, @name, @billable, @now, @now)
RETURNING *;

-- name: UpdateTask :one
UPDATE project_tasks SET name = @name, billable = @billable, updated_at = @now WHERE id = @id RETURNING *;

-- name: ArchiveTask :execrows
UPDATE project_tasks SET archived_at = sqlc.arg(now)::timestamptz, updated_at = sqlc.arg(now)::timestamptz WHERE id = @id AND archived_at IS NULL;

-- name: ListMembers :many
SELECT employee_id, lead FROM project_members WHERE project_id = @project_id;

-- name: DeleteMembersExcept :exec
DELETE FROM project_members WHERE project_id = @project_id AND NOT (employee_id = ANY(@keep::uuid[]));

-- name: AddMembers :exec
INSERT INTO project_members (tenant_id, project_id, employee_id, added_at)
SELECT @tenant_id, @project_id, unnest(@employee_ids::uuid[]), @now
ON CONFLICT DO NOTHING;

-- name: MemberProjects :many
SELECT p.*, c.name AS client_name FROM projects p
JOIN project_members m ON m.project_id = p.id
LEFT JOIN clients c ON c.id = p.client_id
WHERE m.employee_id = @employee_id AND p.archived_at IS NULL AND p.track_time
ORDER BY lower(p.name), p.id;

-- name: GetMember :one
SELECT employee_id, lead FROM project_members WHERE project_id = @project_id AND employee_id = @employee_id;

-- name: LeadsAny :one
SELECT EXISTS (SELECT 1 FROM project_members m JOIN projects p ON p.id = m.project_id
    WHERE m.employee_id = @employee_id AND m.lead AND p.archived_at IS NULL);

-- name: SetLeads :exec
UPDATE project_members SET lead = (employee_id = ANY(@leads::uuid[])) WHERE project_id = @project_id;

-- name: KeysLike :many
SELECT key FROM projects WHERE starts_with(key, @prefix::text);

-- name: EmployeesOnProjects :many
SELECT DISTINCT m.employee_id FROM project_members m
JOIN projects p ON p.id = m.project_id
WHERE p.archived_at IS NULL AND p.track_time AND m.employee_id = ANY(@employee_ids::uuid[]);
