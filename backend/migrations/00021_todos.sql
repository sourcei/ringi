-- +goose Up
-- Personal to-dos. Private to their owner; time can be logged from a to-do
-- into the owner's timesheet, and each logging is kept as a row.

CREATE TABLE todos (
    id               uuid        PRIMARY KEY,
    tenant_id        uuid        NOT NULL REFERENCES tenants (id) ON DELETE CASCADE,
    employee_id      uuid        NOT NULL,
    day              date        NOT NULL,
    position         integer     NOT NULL,
    title            text        NOT NULL CHECK (length(title) BETWEEN 1 AND 300),
    note             text        CHECK (length(note) <= 2000),
    due_date         date,
    estimate_minutes integer     CHECK (estimate_minutes BETWEEN 1 AND 1440),
    project_id       uuid,
    task_id          uuid,
    done_at          timestamptz,
    created_at       timestamptz NOT NULL,
    updated_at       timestamptz NOT NULL,
    UNIQUE (tenant_id, id),
    CHECK (task_id IS NULL OR project_id IS NOT NULL),
    FOREIGN KEY (tenant_id, employee_id) REFERENCES employees (tenant_id, id),
    FOREIGN KEY (tenant_id, project_id) REFERENCES projects (tenant_id, id),
    FOREIGN KEY (tenant_id, task_id) REFERENCES project_tasks (tenant_id, id)
);
CREATE INDEX todos_day_idx ON todos (tenant_id, employee_id, day, position);
CREATE INDEX todos_open_idx ON todos (tenant_id, employee_id, day) WHERE done_at IS NULL;
SELECT ringi_tenant_rls('todos');

-- Each time a to-do's time went into a timesheet. The timesheet entry is the
-- record of the time; these rows say which to-dos fed it. Entries are keyed
-- by week, task and date because saving a week replaces its entry rows.
CREATE TABLE todo_time_logs (
    id           uuid        PRIMARY KEY,
    tenant_id    uuid        NOT NULL REFERENCES tenants (id) ON DELETE CASCADE,
    todo_id      uuid        NOT NULL,
    timesheet_id uuid        NOT NULL,
    task_id      uuid        NOT NULL,
    work_date    date        NOT NULL,
    minutes      integer     NOT NULL CHECK (minutes BETWEEN 1 AND 1440),
    logged_at    timestamptz NOT NULL,
    FOREIGN KEY (tenant_id, todo_id) REFERENCES todos (tenant_id, id) ON DELETE CASCADE,
    FOREIGN KEY (tenant_id, timesheet_id) REFERENCES timesheets (tenant_id, id) ON DELETE CASCADE,
    FOREIGN KEY (tenant_id, task_id) REFERENCES project_tasks (tenant_id, id)
);
CREATE INDEX todo_time_logs_todo_idx ON todo_time_logs (tenant_id, todo_id);
CREATE INDEX todo_time_logs_sheet_idx ON todo_time_logs (tenant_id, timesheet_id, task_id, work_date);
SELECT ringi_tenant_rls('todo_time_logs');
REVOKE UPDATE ON todo_time_logs FROM ringi_app;

-- +goose Down
DROP TABLE todo_time_logs;
DROP TABLE todos;
