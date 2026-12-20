-- Approval engine (definitions, steps, instances, tasks) and notifications.

-- +goose Up

CREATE TABLE workflow_definitions (
    id                   uuid        PRIMARY KEY,
    tenant_id            uuid        NOT NULL REFERENCES tenants (id) ON DELETE CASCADE,
    request_type         text        NOT NULL CHECK (request_type ~ '^[a-z][a-z_]{1,49}$'),
    name                 text        NOT NULL CHECK (length(name) BETWEEN 1 AND 200),
    escalate_after_hours int         CHECK (escalate_after_hours BETWEEN 1 AND 720),
    created_at           timestamptz NOT NULL,
    updated_at           timestamptz NOT NULL,
    UNIQUE (tenant_id, id),
    UNIQUE (tenant_id, request_type)
);
SELECT ringi_tenant_rls('workflow_definitions');

CREATE TABLE workflow_steps (
    id            uuid NOT NULL PRIMARY KEY,
    tenant_id     uuid NOT NULL,
    definition_id uuid NOT NULL,
    position      int  NOT NULL CHECK (position BETWEEN 1 AND 10),
    resolver      text NOT NULL CHECK (resolver IN ('direct_manager', 'nth_manager', 'role', 'user')),
    manager_level int  CHECK (manager_level BETWEEN 1 AND 10),
    role          text CHECK (role IN ('manager', 'hr_admin', 'tenant_admin')),
    user_id       uuid,
    UNIQUE (definition_id, position),
    FOREIGN KEY (tenant_id, definition_id) REFERENCES workflow_definitions (tenant_id, id) ON DELETE CASCADE,
    FOREIGN KEY (tenant_id, user_id) REFERENCES users (tenant_id, id),
    CHECK (resolver <> 'nth_manager' OR manager_level IS NOT NULL),
    CHECK (resolver <> 'role' OR role IS NOT NULL),
    CHECK (resolver <> 'user' OR user_id IS NOT NULL)
);
SELECT ringi_tenant_rls('workflow_steps');

-- An instance is one request moving through its steps. The steps are copied
-- into the instance when it starts, so editing a definition never changes
-- requests already in flight.
CREATE TABLE approval_instances (
    id                uuid        PRIMARY KEY,
    tenant_id         uuid        NOT NULL REFERENCES tenants (id) ON DELETE CASCADE,
    request_type      text        NOT NULL,
    subject_id        uuid        NOT NULL,
    employee_id       uuid        NOT NULL,
    requester_user_id uuid        NOT NULL,
    steps             jsonb       NOT NULL,
    escalate_after_hours int,
    current_step      int         NOT NULL DEFAULT 1,
    status            text        NOT NULL CHECK (status IN ('pending', 'approved', 'rejected', 'cancelled')),
    created_at        timestamptz NOT NULL,
    decided_at        timestamptz,
    UNIQUE (tenant_id, id),
    UNIQUE (tenant_id, request_type, subject_id),
    FOREIGN KEY (tenant_id, employee_id) REFERENCES employees (tenant_id, id),
    FOREIGN KEY (tenant_id, requester_user_id) REFERENCES users (tenant_id, id)
);
CREATE INDEX approval_instances_employee_idx ON approval_instances (tenant_id, employee_id, created_at DESC);
SELECT ringi_tenant_rls('approval_instances');

CREATE TABLE approval_tasks (
    id               uuid        PRIMARY KEY,
    tenant_id        uuid        NOT NULL,
    instance_id      uuid        NOT NULL,
    step             int         NOT NULL,
    assignee_user_id uuid        NOT NULL,
    status           text        NOT NULL CHECK (status IN ('pending', 'approved', 'rejected', 'delegated', 'escalated', 'closed')),
    comment          text        CHECK (length(comment) <= 2000),
    origin           text        NOT NULL DEFAULT 'assigned' CHECK (origin IN ('assigned', 'delegated', 'escalated')),
    origin_task_id   uuid,
    due_at           timestamptz,
    decided_by       uuid,
    decided_at       timestamptz,
    created_at       timestamptz NOT NULL,
    FOREIGN KEY (tenant_id, instance_id) REFERENCES approval_instances (tenant_id, id) ON DELETE CASCADE,
    FOREIGN KEY (tenant_id, assignee_user_id) REFERENCES users (tenant_id, id)
);
CREATE INDEX approval_tasks_inbox_idx ON approval_tasks (tenant_id, assignee_user_id, created_at) WHERE status = 'pending';
CREATE INDEX approval_tasks_due_idx ON approval_tasks (due_at) WHERE status = 'pending' AND due_at IS NOT NULL;
CREATE INDEX approval_tasks_instance_idx ON approval_tasks (tenant_id, instance_id);
SELECT ringi_tenant_rls('approval_tasks');

CREATE TABLE notifications (
    id         uuid        PRIMARY KEY,
    tenant_id  uuid        NOT NULL,
    user_id    uuid        NOT NULL,
    kind       text        NOT NULL,
    data       jsonb       NOT NULL DEFAULT '{}',
    link       text,
    read_at    timestamptz,
    created_at timestamptz NOT NULL,
    FOREIGN KEY (tenant_id, user_id) REFERENCES users (tenant_id, id) ON DELETE CASCADE
);
CREATE INDEX notifications_user_idx ON notifications (tenant_id, user_id, created_at DESC, id DESC);
SELECT ringi_tenant_rls('notifications');

CREATE TABLE notification_preferences (
    tenant_id uuid    NOT NULL,
    user_id   uuid    NOT NULL,
    kind      text    NOT NULL,
    email     boolean NOT NULL,
    PRIMARY KEY (tenant_id, user_id, kind),
    FOREIGN KEY (tenant_id, user_id) REFERENCES users (tenant_id, id) ON DELETE CASCADE
);
SELECT ringi_tenant_rls('notification_preferences');

-- Lets platform jobs fan out per tenant (escalations, accruals, attendance)
-- before any tenant context exists. Returns ids of active tenants only.
CREATE FUNCTION active_tenant_ids() RETURNS SETOF uuid
    LANGUAGE sql STABLE SECURITY DEFINER
    SET search_path = pg_catalog, public
AS $$
    SELECT id FROM public.tenants WHERE status = 'active' ORDER BY id
$$;
REVOKE ALL ON FUNCTION active_tenant_ids() FROM PUBLIC;
GRANT EXECUTE ON FUNCTION active_tenant_ids() TO ringi_app;

-- +goose Down
DROP FUNCTION active_tenant_ids();
DROP TABLE notification_preferences;
DROP TABLE notifications;
DROP TABLE approval_tasks;
DROP TABLE approval_instances;
DROP TABLE workflow_steps;
DROP TABLE workflow_definitions;
