-- name: GetDefinitionByType :one
SELECT * FROM workflow_definitions WHERE request_type = @request_type;

-- name: ListDefinitions :many
SELECT * FROM workflow_definitions ORDER BY request_type;

-- name: UpsertDefinition :one
INSERT INTO workflow_definitions (id, tenant_id, request_type, name, escalate_after_hours, created_at, updated_at)
VALUES (@id, @tenant_id, @request_type, @name, sqlc.narg('escalate_after_hours'), @now, @now)
ON CONFLICT (tenant_id, request_type) DO UPDATE
SET name = EXCLUDED.name, escalate_after_hours = EXCLUDED.escalate_after_hours, updated_at = EXCLUDED.updated_at
RETURNING *;

-- name: DeleteSteps :exec
DELETE FROM workflow_steps WHERE definition_id = @definition_id;

-- name: InsertStep :exec
INSERT INTO workflow_steps (id, tenant_id, definition_id, position, resolver, manager_level, role, user_id)
VALUES (@id, @tenant_id, @definition_id, @position, @resolver, sqlc.narg('manager_level'), sqlc.narg('role'), sqlc.narg('user_id'));

-- name: ListSteps :many
SELECT * FROM workflow_steps WHERE definition_id = @definition_id ORDER BY position;

-- name: CreateInstance :one
INSERT INTO approval_instances (id, tenant_id, request_type, subject_id, employee_id, requester_user_id, steps, escalate_after_hours, current_step, status, created_at)
VALUES (@id, @tenant_id, @request_type, @subject_id, @employee_id, @requester_user_id, @steps, sqlc.narg('escalate_after_hours'), 1, 'pending', @now)
RETURNING *;

-- name: GetInstance :one
SELECT * FROM approval_instances WHERE id = @id;

-- name: GetInstanceForUpdate :one
SELECT * FROM approval_instances WHERE id = @id FOR UPDATE;

-- name: GetInstanceBySubjectForUpdate :one
SELECT * FROM approval_instances WHERE request_type = @request_type AND subject_id = @subject_id FOR UPDATE;

-- name: AdvanceInstance :exec
UPDATE approval_instances SET current_step = @current_step WHERE id = @id;

-- name: FinishInstance :exec
UPDATE approval_instances SET status = @status, decided_at = sqlc.arg(now)::timestamptz WHERE id = @id;

-- name: CreateTask :one
INSERT INTO approval_tasks (id, tenant_id, instance_id, step, assignee_user_id, status, origin, origin_task_id, due_at, created_at)
VALUES (@id, @tenant_id, @instance_id, @step, @assignee_user_id, 'pending', @origin, sqlc.narg('origin_task_id'), sqlc.narg('due_at'), @now)
RETURNING *;

-- name: GetTaskForUpdate :one
SELECT * FROM approval_tasks WHERE id = @id FOR UPDATE;

-- name: DecideTask :exec
UPDATE approval_tasks SET status = @status, comment = sqlc.narg('comment'), decided_by = sqlc.narg('decided_by'), decided_at = sqlc.arg(now)::timestamptz
WHERE id = @id;

-- name: CloseOpenTasks :exec
-- Closes the remaining pending tasks of an instance (another approver acted).
UPDATE approval_tasks SET status = 'closed', decided_at = sqlc.arg(now)::timestamptz WHERE instance_id = @instance_id AND status = 'pending';

-- name: ListTasksForInstance :many
SELECT * FROM approval_tasks WHERE instance_id = @instance_id ORDER BY created_at, id;

-- name: ListInbox :many
SELECT t.*, i.request_type, i.subject_id, i.employee_id, i.steps
FROM approval_tasks t JOIN approval_instances i ON i.id = t.instance_id
WHERE t.assignee_user_id = @user_id AND t.status = 'pending'
ORDER BY t.created_at, t.id
LIMIT 500;

-- name: IsInvolved :one
SELECT EXISTS (SELECT 1 FROM approval_tasks WHERE instance_id = @instance_id AND assignee_user_id = @user_id)::boolean;

-- name: OverdueTasks :many
SELECT * FROM approval_tasks WHERE status = 'pending' AND due_at IS NOT NULL AND due_at <= @now ORDER BY due_at LIMIT 500;
