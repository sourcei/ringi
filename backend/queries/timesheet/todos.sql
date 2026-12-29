-- name: ListTodosForDay :many
SELECT td.*, p.name AS project_name, t.name AS task_name
FROM todos td
LEFT JOIN projects p ON p.id = td.project_id
LEFT JOIN project_tasks t ON t.id = td.task_id
WHERE td.employee_id = @employee_id AND td.day = @day
ORDER BY td.position, td.created_at;

-- name: CarriedTodos :many
SELECT td.*, p.name AS project_name, t.name AS task_name
FROM todos td
LEFT JOIN projects p ON p.id = td.project_id
LEFT JOIN project_tasks t ON t.id = td.task_id
WHERE td.employee_id = @employee_id AND td.day < @before AND td.done_at IS NULL
ORDER BY td.day, td.position
LIMIT 200;

-- name: GetTodo :one
SELECT td.*, p.name AS project_name, t.name AS task_name
FROM todos td
LEFT JOIN projects p ON p.id = td.project_id
LEFT JOIN project_tasks t ON t.id = td.task_id
WHERE td.id = @id;

-- name: LockTodo :one
SELECT * FROM todos WHERE id = @id FOR UPDATE;

-- name: NextTodoPosition :one
SELECT (coalesce(max(position), 0) + 1)::integer FROM todos WHERE employee_id = @employee_id AND day = @day;

-- name: CreateTodo :exec
INSERT INTO todos (id, tenant_id, employee_id, day, position, title, note, due_date, estimate_minutes, project_id, task_id, created_at, updated_at)
VALUES (@id, @tenant_id, @employee_id, @day, @position, @title, sqlc.narg('note'), sqlc.narg('due_date'), sqlc.narg('estimate_minutes'),
        sqlc.narg('project_id'), sqlc.narg('task_id'), @now, @now);

-- name: UpdateTodo :exec
UPDATE todos SET day = @day, position = @position, title = @title, note = sqlc.narg('note'), due_date = sqlc.narg('due_date'),
    estimate_minutes = sqlc.narg('estimate_minutes'), project_id = sqlc.narg('project_id'), task_id = sqlc.narg('task_id'),
    done_at = sqlc.narg('done_at'), updated_at = @now
WHERE id = @id;

-- name: SetTodoTask :exec
UPDATE todos SET project_id = @project_id, task_id = @task_id, updated_at = @now WHERE id = @id;

-- name: SetTodoPosition :exec
UPDATE todos SET position = @position, updated_at = @now WHERE id = @id;

-- name: DayTodoIDs :many
SELECT id FROM todos WHERE employee_id = @employee_id AND day = @day FOR UPDATE;

-- name: DeleteTodo :execrows
DELETE FROM todos WHERE id = @id;

-- name: TodoLogs :many
SELECT l.*, ts.week_start
FROM todo_time_logs l
JOIN timesheets ts ON ts.id = l.timesheet_id
WHERE l.todo_id = ANY(@todo_ids::uuid[])
ORDER BY l.logged_at;

-- name: InsertTodoLog :exec
INSERT INTO todo_time_logs (id, tenant_id, todo_id, timesheet_id, task_id, work_date, minutes, logged_at)
VALUES (@id, @tenant_id, @todo_id, @timesheet_id, @task_id, @work_date, @minutes, @now);

-- name: TodoTitlesForSheets :many
SELECT DISTINCT l.timesheet_id, l.task_id, l.work_date, td.title
FROM todo_time_logs l
JOIN todos td ON td.id = l.todo_id
WHERE l.timesheet_id = ANY(@timesheet_ids::uuid[])
ORDER BY td.title;

-- name: GetEntryForUpdate :one
SELECT * FROM timesheet_entries WHERE timesheet_id = @timesheet_id AND task_id = @task_id AND work_date = @work_date FOR UPDATE;

-- name: UpdateEntryMinutes :exec
UPDATE timesheet_entries SET minutes = @minutes, note = sqlc.narg('note') WHERE id = @id;

-- name: DayMinutes :one
SELECT coalesce(sum(minutes), 0)::integer FROM timesheet_entries WHERE timesheet_id = @timesheet_id AND work_date = @work_date;
