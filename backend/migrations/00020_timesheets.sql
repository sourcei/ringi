-- +goose Up
-- Timesheets: clients, projects with tasks and members, weekly timesheets
-- with entries, and one row per submission for approval.

CREATE TABLE clients (
    id          uuid        PRIMARY KEY,
    tenant_id   uuid        NOT NULL REFERENCES tenants (id) ON DELETE CASCADE,
    name        text        NOT NULL CHECK (length(name) BETWEEN 1 AND 200),
    created_at  timestamptz NOT NULL,
    updated_at  timestamptz NOT NULL,
    archived_at timestamptz,
    UNIQUE (tenant_id, id)
);
CREATE UNIQUE INDEX clients_name_idx ON clients (tenant_id, lower(name)) WHERE archived_at IS NULL;
SELECT ringi_tenant_rls('clients');

CREATE TABLE projects (
    id             uuid        PRIMARY KEY,
    tenant_id      uuid        NOT NULL REFERENCES tenants (id) ON DELETE CASCADE,
    client_id      uuid,
    name           text        NOT NULL CHECK (length(name) BETWEEN 1 AND 200),
    code           text        CHECK (length(code) BETWEEN 1 AND 30),
    description    text        CHECK (length(description) <= 1000),
    -- Planned effort; NULL = no budget.
    budget_minutes integer     CHECK (budget_minutes > 0),
    created_at     timestamptz NOT NULL,
    updated_at     timestamptz NOT NULL,
    archived_at    timestamptz,
    UNIQUE (tenant_id, id),
    FOREIGN KEY (tenant_id, client_id) REFERENCES clients (tenant_id, id)
);
CREATE UNIQUE INDEX projects_name_idx ON projects (tenant_id, lower(name)) WHERE archived_at IS NULL;
SELECT ringi_tenant_rls('projects');

CREATE TABLE project_tasks (
    id          uuid        PRIMARY KEY,
    tenant_id   uuid        NOT NULL REFERENCES tenants (id) ON DELETE CASCADE,
    project_id  uuid        NOT NULL,
    name        text        NOT NULL CHECK (length(name) BETWEEN 1 AND 200),
    billable    boolean     NOT NULL,
    created_at  timestamptz NOT NULL,
    updated_at  timestamptz NOT NULL,
    archived_at timestamptz,
    UNIQUE (tenant_id, id),
    FOREIGN KEY (tenant_id, project_id) REFERENCES projects (tenant_id, id)
);
CREATE UNIQUE INDEX project_tasks_name_idx ON project_tasks (tenant_id, project_id, lower(name)) WHERE archived_at IS NULL;
SELECT ringi_tenant_rls('project_tasks');

-- Who may log time on a project.
CREATE TABLE project_members (
    tenant_id   uuid        NOT NULL REFERENCES tenants (id) ON DELETE CASCADE,
    project_id  uuid        NOT NULL,
    employee_id uuid        NOT NULL,
    added_at    timestamptz NOT NULL,
    PRIMARY KEY (tenant_id, project_id, employee_id),
    FOREIGN KEY (tenant_id, project_id) REFERENCES projects (tenant_id, id) ON DELETE CASCADE,
    FOREIGN KEY (tenant_id, employee_id) REFERENCES employees (tenant_id, id)
);
CREATE INDEX project_members_employee_idx ON project_members (tenant_id, employee_id);
SELECT ringi_tenant_rls('project_members');

-- One per person per week (Monday to Sunday).
CREATE TABLE timesheets (
    id          uuid        PRIMARY KEY,
    tenant_id   uuid        NOT NULL REFERENCES tenants (id) ON DELETE CASCADE,
    employee_id uuid        NOT NULL,
    week_start  date        NOT NULL CHECK (extract(isodow FROM week_start) = 1),
    status      text        NOT NULL CHECK (status IN ('draft', 'submitted', 'approved', 'rejected')),
    created_at  timestamptz NOT NULL,
    updated_at  timestamptz NOT NULL,
    UNIQUE (tenant_id, id),
    UNIQUE (tenant_id, employee_id, week_start),
    FOREIGN KEY (tenant_id, employee_id) REFERENCES employees (tenant_id, id)
);
CREATE INDEX timesheets_week_idx ON timesheets (tenant_id, week_start);
SELECT ringi_tenant_rls('timesheets');

CREATE TABLE timesheet_entries (
    id           uuid        PRIMARY KEY,
    tenant_id    uuid        NOT NULL REFERENCES tenants (id) ON DELETE CASCADE,
    timesheet_id uuid        NOT NULL,
    task_id      uuid        NOT NULL,
    work_date    date        NOT NULL,
    minutes      integer     NOT NULL CHECK (minutes BETWEEN 1 AND 1440),
    note         text        CHECK (length(note) <= 500),
    created_at   timestamptz NOT NULL,
    UNIQUE (tenant_id, timesheet_id, task_id, work_date),
    FOREIGN KEY (tenant_id, timesheet_id) REFERENCES timesheets (tenant_id, id) ON DELETE CASCADE,
    FOREIGN KEY (tenant_id, task_id) REFERENCES project_tasks (tenant_id, id)
);
CREATE INDEX timesheet_entries_task_idx ON timesheet_entries (tenant_id, task_id, work_date);
CREATE INDEX timesheet_entries_date_idx ON timesheet_entries (tenant_id, work_date);
SELECT ringi_tenant_rls('timesheet_entries');

-- Each time a week is sent for approval. The approval engine allows one
-- approval per subject, so a resubmitted week gets a new row; the rows are
-- the week's history.
CREATE TABLE timesheet_submissions (
    id            uuid        PRIMARY KEY,
    tenant_id     uuid        NOT NULL REFERENCES tenants (id) ON DELETE CASCADE,
    timesheet_id  uuid        NOT NULL,
    status        text        NOT NULL CHECK (status IN ('pending', 'approved', 'rejected', 'withdrawn')),
    logged_minutes integer    NOT NULL CHECK (logged_minutes >= 0),
    submitted_by  uuid        NOT NULL,
    submitted_at  timestamptz NOT NULL,
    decided_by    uuid,
    decided_at    timestamptz,
    decision_note text,
    UNIQUE (tenant_id, id),
    FOREIGN KEY (tenant_id, timesheet_id) REFERENCES timesheets (tenant_id, id),
    FOREIGN KEY (tenant_id, submitted_by) REFERENCES users (tenant_id, id)
);
CREATE INDEX timesheet_submissions_sheet_idx ON timesheet_submissions (tenant_id, timesheet_id, submitted_at DESC);
-- At most one submission waiting at a time.
CREATE UNIQUE INDEX timesheet_submissions_pending_idx ON timesheet_submissions (tenant_id, timesheet_id) WHERE status = 'pending';
SELECT ringi_tenant_rls('timesheet_submissions');
-- History: submissions are decided, never deleted.
REVOKE DELETE, TRUNCATE ON timesheet_submissions FROM ringi_app;

-- +goose Down
DROP TABLE timesheet_submissions;
DROP TABLE timesheet_entries;
DROP TABLE timesheets;
DROP TABLE project_members;
DROP TABLE project_tasks;
DROP TABLE projects;
DROP TABLE clients;
