-- name: ListColumns :many
SELECT * FROM issue_columns WHERE project_id = @project_id ORDER BY position, id;

-- name: LockColumns :many
SELECT * FROM issue_columns WHERE project_id = @project_id ORDER BY id FOR UPDATE;

-- name: LockColumn :one
SELECT * FROM issue_columns WHERE project_id = @project_id AND id = @id FOR UPDATE;

-- name: CreateColumn :exec
INSERT INTO issue_columns (id, tenant_id, project_id, name, category, position, created_at, updated_at)
VALUES (@id, @tenant_id, @project_id, @name, @category, @position, @now, @now);

-- name: UpdateColumn :exec
UPDATE issue_columns SET name = @name, category = @category, position = @position, updated_at = @now WHERE id = @id;

-- name: DeleteColumn :exec
DELETE FROM issue_columns WHERE id = @id;

-- name: CountColumnIssues :one
SELECT count(*) FROM issues WHERE column_id = @column_id;

-- name: CloseColumnIssues :exec
UPDATE issues SET closed_at = sqlc.arg(now)::timestamptz WHERE column_id = @column_id AND closed_at IS NULL;

-- name: ReopenColumnIssues :exec
UPDATE issues SET closed_at = NULL WHERE column_id = @column_id AND closed_at IS NOT NULL;

-- name: NextIssueNumber :one
INSERT INTO issue_counters (tenant_id, project_id, last_number) VALUES (@tenant_id, @project_id, 1)
ON CONFLICT (tenant_id, project_id) DO UPDATE SET last_number = issue_counters.last_number + 1
RETURNING last_number;

-- name: CreateIssue :one
INSERT INTO issues (id, tenant_id, project_id, number, title, description, type, priority, column_id, position, assignee_id, reporter_id,
    created_by, due_date, estimate_minutes, labels, created_at, updated_at, closed_at)
VALUES (@id, @tenant_id, @project_id, @number, @title, sqlc.narg('description'), @type, @priority, @column_id, @position, sqlc.narg('assignee_id'),
    sqlc.narg('reporter_id'), @created_by, sqlc.narg('due_date'), sqlc.narg('estimate_minutes'), @labels, @now, @now, sqlc.narg('closed_at'))
RETURNING *;

-- name: GetIssue :one
SELECT * FROM issues WHERE id = @id;

-- name: LockIssue :one
SELECT * FROM issues WHERE id = @id FOR UPDATE;

-- name: UpdateIssue :one
UPDATE issues SET title = @title, description = sqlc.narg('description'), type = @type, priority = @priority, assignee_id = sqlc.narg('assignee_id'),
    due_date = sqlc.narg('due_date'), estimate_minutes = sqlc.narg('estimate_minutes'), labels = @labels, updated_at = @now
WHERE id = @id
RETURNING *;

-- name: MoveIssue :one
UPDATE issues SET column_id = @column_id, position = @position, closed_at = sqlc.narg('closed_at'), updated_at = @now
WHERE id = @id
RETURNING *;

-- name: DeleteIssue :exec
DELETE FROM issues WHERE id = @id;

-- name: LastPosition :one
SELECT coalesce(max(position), 0)::bigint FROM issues WHERE column_id = @column_id AND id <> @except_id;

-- name: PositionBefore :one
-- The position just above another one in the column, 0 when it is the first.
SELECT coalesce(max(position), 0)::bigint FROM issues WHERE column_id = @column_id AND id <> @except_id AND position < @position;

-- name: SpreadColumn :exec
-- Renumbers a column with even gaps, keeping its order.
UPDATE issues i SET position = o.n * @gap::bigint
FROM (SELECT id, row_number() OVER (ORDER BY position, id) AS n FROM issues s WHERE s.column_id = @column_id) o
WHERE o.id = i.id;

-- name: BoardIssues :many
-- Everything open, plus what was finished recently.
SELECT * FROM issues
WHERE project_id = @project_id AND (closed_at IS NULL OR closed_at >= sqlc.arg(closed_since)::timestamptz)
ORDER BY position, id;

-- name: ListIssues :many
SELECT * FROM issues
WHERE project_id = @project_id
  AND (sqlc.narg('after_number')::integer IS NULL OR number < sqlc.narg('after_number')::integer)
  AND (sqlc.narg('column_id')::uuid IS NULL OR column_id = sqlc.narg('column_id')::uuid)
  AND (sqlc.narg('assignee_id')::uuid IS NULL OR assignee_id = sqlc.narg('assignee_id')::uuid)
  AND (sqlc.narg('type')::text IS NULL OR type = sqlc.narg('type')::text)
  AND (sqlc.narg('priority')::text IS NULL OR priority = sqlc.narg('priority')::text)
  AND (sqlc.narg('label')::text IS NULL OR sqlc.narg('label')::text = ANY(labels))
  AND (NOT @open_only::boolean OR closed_at IS NULL)
  AND (@q::text = '' OR strpos(lower(title), lower(@q::text)) > 0 OR number = sqlc.narg('q_number')::integer)
ORDER BY number DESC
LIMIT @row_limit;
