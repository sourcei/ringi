-- +goose Up
-- Project planner: projects get a key, a "track time" switch and leads;
-- issues live in per-project board columns.

ALTER TABLE projects
    ADD COLUMN key        text,
    ADD COLUMN track_time boolean NOT NULL DEFAULT true;
ALTER TABLE project_members ADD COLUMN lead boolean NOT NULL DEFAULT false;

-- Every project needs a key that is unique in its organisation. Row-level
-- security is forced on the owner too, so lift that while filling it in.
ALTER TABLE projects NO FORCE ROW LEVEL SECURITY;
-- +goose StatementBegin
DO $$
DECLARE
    r    record;
    base text;
    k    text;
    n    int;
BEGIN
    FOR r IN SELECT id, tenant_id, coalesce(code, name) AS label FROM projects ORDER BY created_at, id LOOP
        base := regexp_replace(upper(r.label), '[^A-Z0-9]', '', 'g');
        base := left(regexp_replace(base, '^[0-9]+', ''), 4);
        IF length(base) < 2 THEN
            base := 'PRJ';
        END IF;
        k := base;
        n := 1;
        WHILE EXISTS (SELECT 1 FROM projects p WHERE p.tenant_id = r.tenant_id AND p.key = k) LOOP
            n := n + 1;
            k := base || n;
        END LOOP;
        UPDATE projects SET key = k WHERE id = r.id;
    END LOOP;
END
$$;
-- +goose StatementEnd
ALTER TABLE projects ALTER COLUMN key SET NOT NULL;
ALTER TABLE projects ADD CONSTRAINT projects_key_check CHECK (key ~ '^[A-Z][A-Z0-9]{1,9}$');
-- Archived projects keep their key, so an issue key never changes meaning.
CREATE UNIQUE INDEX projects_key_idx ON projects (tenant_id, key);

CREATE TABLE issue_columns (
    id         uuid        PRIMARY KEY,
    tenant_id  uuid        NOT NULL REFERENCES tenants (id) ON DELETE CASCADE,
    project_id uuid        NOT NULL,
    name       text        NOT NULL CHECK (length(name) BETWEEN 1 AND 50),
    -- What the column means, whatever it is called.
    category   text        NOT NULL CHECK (category IN ('todo', 'in_progress', 'done')),
    position   integer     NOT NULL,
    created_at timestamptz NOT NULL,
    updated_at timestamptz NOT NULL,
    UNIQUE (tenant_id, project_id, id),
    FOREIGN KEY (tenant_id, project_id) REFERENCES projects (tenant_id, id) ON DELETE CASCADE
);
INSERT INTO issue_columns (id, tenant_id, project_id, name, category, position, created_at, updated_at)
SELECT gen_random_uuid(), p.tenant_id, p.id, c.name, c.category, c.position, p.created_at, p.created_at
FROM projects p
CROSS JOIN (VALUES ('To do', 'todo', 0), ('In progress', 'in_progress', 1), ('In review', 'in_progress', 2), ('Done', 'done', 3)) AS c (name, category, position);
ALTER TABLE projects FORCE ROW LEVEL SECURITY;
SELECT ringi_tenant_rls('issue_columns');

-- The last issue number given out per project; numbers are never reused.
CREATE TABLE issue_counters (
    tenant_id   uuid    NOT NULL REFERENCES tenants (id) ON DELETE CASCADE,
    project_id  uuid    NOT NULL,
    last_number integer NOT NULL,
    PRIMARY KEY (tenant_id, project_id),
    FOREIGN KEY (tenant_id, project_id) REFERENCES projects (tenant_id, id) ON DELETE CASCADE
);
SELECT ringi_tenant_rls('issue_counters');

CREATE TABLE issues (
    id               uuid        PRIMARY KEY,
    tenant_id        uuid        NOT NULL REFERENCES tenants (id) ON DELETE CASCADE,
    project_id       uuid        NOT NULL,
    number           integer     NOT NULL CHECK (number > 0),
    title            text        NOT NULL CHECK (length(title) BETWEEN 1 AND 300),
    description      text        CHECK (length(description) <= 20000),
    type             text        NOT NULL CHECK (type IN ('task', 'bug', 'story')),
    priority         text        NOT NULL CHECK (priority IN ('low', 'medium', 'high', 'urgent')),
    column_id        uuid        NOT NULL,
    -- Order within the column; gaps leave room to drop an issue in between.
    position         bigint      NOT NULL,
    assignee_id      uuid,
    -- NULL when someone without an employee record (an admin) created it.
    reporter_id      uuid,
    created_by       uuid        NOT NULL,
    due_date         date,
    estimate_minutes integer     CHECK (estimate_minutes BETWEEN 1 AND 600000),
    labels           text[]      NOT NULL DEFAULT '{}' CHECK (cardinality(labels) <= 10),
    created_at       timestamptz NOT NULL,
    updated_at       timestamptz NOT NULL,
    -- When it reached a done column.
    closed_at        timestamptz,
    UNIQUE (tenant_id, id),
    UNIQUE (tenant_id, project_id, number),
    FOREIGN KEY (tenant_id, project_id) REFERENCES projects (tenant_id, id),
    FOREIGN KEY (tenant_id, project_id, column_id) REFERENCES issue_columns (tenant_id, project_id, id),
    FOREIGN KEY (tenant_id, assignee_id) REFERENCES employees (tenant_id, id),
    FOREIGN KEY (tenant_id, reporter_id) REFERENCES employees (tenant_id, id),
    FOREIGN KEY (tenant_id, created_by) REFERENCES users (tenant_id, id)
);
CREATE INDEX issues_board_idx ON issues (tenant_id, column_id, position);
CREATE INDEX issues_assignee_idx ON issues (tenant_id, assignee_id) WHERE closed_at IS NULL;
SELECT ringi_tenant_rls('issues');

-- +goose Down
DROP TABLE issues;
DROP TABLE issue_counters;
DROP TABLE issue_columns;
ALTER TABLE project_members DROP COLUMN lead;
ALTER TABLE projects DROP COLUMN track_time, DROP COLUMN key;
