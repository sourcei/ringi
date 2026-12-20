-- Platform foundations: tenants, users, roles, sessions, audit events.
--
-- Tenant isolation:
--   * Every tenant-owned table has tenant_id uuid NOT NULL and an RLS policy
--     comparing it with current_setting('app.tenant_id').
--   * The application connects as ringi_app, which has no BYPASSRLS and does
--     not own any table. Tenant-owned tables also use FORCE ROW LEVEL SECURITY so
--     that even the owner role is filtered (superusers still bypass RLS).
--   * The setting is applied per transaction with set_config(..., true), the
--     function form of SET LOCAL.

-- +goose Up

-- +goose StatementBegin
DO $$
BEGIN
    IF NOT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'ringi_app') THEN
        -- Login and password are granted by the deployment (deploy/postgres/init).
        CREATE ROLE ringi_app NOLOGIN NOBYPASSRLS;
    END IF;
END
$$;
-- +goose StatementEnd

GRANT USAGE ON SCHEMA public TO ringi_app;
ALTER DEFAULT PRIVILEGES IN SCHEMA public GRANT SELECT, INSERT, UPDATE, DELETE ON TABLES TO ringi_app;
ALTER DEFAULT PRIVILEGES IN SCHEMA public GRANT USAGE, SELECT ON SEQUENCES TO ringi_app;

-- tenants ---------------------------------------------------------------------

CREATE TABLE tenants (
    id         uuid        PRIMARY KEY,
    name       text        NOT NULL CHECK (length(name) BETWEEN 1 AND 200),
    slug       text        NOT NULL UNIQUE CHECK (slug ~ '^[a-z0-9][a-z0-9-]{1,61}[a-z0-9]$'),
    time_zone  text        NOT NULL DEFAULT 'UTC',
    locale     text        NOT NULL DEFAULT 'en',
    status     text        NOT NULL DEFAULT 'active' CHECK (status IN ('active', 'suspended')),
    created_at timestamptz NOT NULL,
    updated_at timestamptz NOT NULL
);

-- The tenants row is visible only to its own tenant context. RLS is enabled but
-- not forced here so that resolve_tenant_slug (SECURITY DEFINER, owned by the
-- migration role) can look a tenant up before any tenant context exists.
ALTER TABLE tenants ENABLE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON tenants
    USING (id = nullif(current_setting('app.tenant_id', true), '')::uuid)
    WITH CHECK (id = nullif(current_setting('app.tenant_id', true), '')::uuid);

-- Pre-authentication lookup (login by tenant slug / subdomain). Returns only the
-- id of an active tenant, nothing else.
CREATE FUNCTION resolve_tenant_slug(p_slug text) RETURNS uuid
    LANGUAGE sql STABLE SECURITY DEFINER
    SET search_path = pg_catalog, public
AS $$
    SELECT id FROM public.tenants WHERE slug = p_slug AND status = 'active'
$$;
REVOKE ALL ON FUNCTION resolve_tenant_slug(text) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION resolve_tenant_slug(text) TO ringi_app;

-- users -----------------------------------------------------------------------

CREATE TABLE users (
    id            uuid        PRIMARY KEY,
    tenant_id     uuid        NOT NULL REFERENCES tenants (id) ON DELETE CASCADE,
    email         text        NOT NULL CHECK (email = lower(email) AND length(email) BETWEEN 3 AND 320),
    password_hash text,
    full_name     text        NOT NULL CHECK (length(full_name) BETWEEN 1 AND 200),
    status        text        NOT NULL DEFAULT 'active' CHECK (status IN ('active', 'disabled')),
    created_at    timestamptz NOT NULL,
    updated_at    timestamptz NOT NULL,
    UNIQUE (tenant_id, email),
    UNIQUE (tenant_id, id)
);

ALTER TABLE users ENABLE ROW LEVEL SECURITY;
ALTER TABLE users FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON users
    USING (tenant_id = nullif(current_setting('app.tenant_id', true), '')::uuid)
    WITH CHECK (tenant_id = nullif(current_setting('app.tenant_id', true), '')::uuid);

-- user_roles ------------------------------------------------------------------

CREATE TABLE user_roles (
    tenant_id  uuid        NOT NULL,
    user_id    uuid        NOT NULL,
    role       text        NOT NULL CHECK (role IN ('employee', 'manager', 'hr_admin', 'tenant_admin', 'platform_admin')),
    granted_at timestamptz NOT NULL,
    granted_by uuid,
    PRIMARY KEY (tenant_id, user_id, role),
    FOREIGN KEY (tenant_id, user_id) REFERENCES users (tenant_id, id) ON DELETE CASCADE
);

ALTER TABLE user_roles ENABLE ROW LEVEL SECURITY;
ALTER TABLE user_roles FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON user_roles
    USING (tenant_id = nullif(current_setting('app.tenant_id', true), '')::uuid)
    WITH CHECK (tenant_id = nullif(current_setting('app.tenant_id', true), '')::uuid);

-- sessions (rotating refresh tokens) -------------------------------------------

CREATE TABLE sessions (
    id         uuid        PRIMARY KEY,
    tenant_id  uuid        NOT NULL,
    user_id    uuid        NOT NULL,
    family_id  uuid        NOT NULL,
    token_hash bytea       NOT NULL UNIQUE,
    created_at timestamptz NOT NULL,
    expires_at timestamptz NOT NULL,
    rotated_at timestamptz,
    revoked_at timestamptz,
    FOREIGN KEY (tenant_id, user_id) REFERENCES users (tenant_id, id) ON DELETE CASCADE
);

CREATE INDEX sessions_family_idx ON sessions (tenant_id, family_id);

ALTER TABLE sessions ENABLE ROW LEVEL SECURITY;
ALTER TABLE sessions FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON sessions
    USING (tenant_id = nullif(current_setting('app.tenant_id', true), '')::uuid)
    WITH CHECK (tenant_id = nullif(current_setting('app.tenant_id', true), '')::uuid);

-- audit_events (append-only) ------------------------------------------------------

CREATE TABLE audit_events (
    id          uuid        PRIMARY KEY,
    tenant_id   uuid        NOT NULL REFERENCES tenants (id) ON DELETE CASCADE,
    occurred_at timestamptz NOT NULL,
    actor_type  text        NOT NULL CHECK (actor_type IN ('user', 'system', 'anonymous')),
    actor_id    uuid,
    action      text        NOT NULL,
    entity_type text        NOT NULL,
    entity_id   uuid,
    request_id  text,
    data        jsonb       NOT NULL DEFAULT '{}'::jsonb
);

CREATE INDEX audit_events_tenant_time_idx ON audit_events (tenant_id, occurred_at DESC, id DESC);

ALTER TABLE audit_events ENABLE ROW LEVEL SECURITY;
ALTER TABLE audit_events FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON audit_events
    USING (tenant_id = nullif(current_setting('app.tenant_id', true), '')::uuid)
    WITH CHECK (tenant_id = nullif(current_setting('app.tenant_id', true), '')::uuid);

-- The application may only append to and read the audit log.
REVOKE UPDATE, DELETE, TRUNCATE ON audit_events FROM ringi_app;

-- +goose Down

DROP TABLE audit_events;
DROP TABLE sessions;
DROP TABLE user_roles;
DROP TABLE users;
DROP FUNCTION resolve_tenant_slug(text);
DROP TABLE tenants;

ALTER DEFAULT PRIVILEGES IN SCHEMA public REVOKE USAGE, SELECT ON SEQUENCES FROM ringi_app;
ALTER DEFAULT PRIVILEGES IN SCHEMA public REVOKE SELECT, INSERT, UPDATE, DELETE ON TABLES FROM ringi_app;
REVOKE USAGE ON SCHEMA public FROM ringi_app;
-- The ringi_app role is cluster-wide and may be shared with other databases, so
-- it is intentionally not dropped.
