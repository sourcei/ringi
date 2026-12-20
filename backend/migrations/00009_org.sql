-- Organisation structure: companies, branches, departments, designations,
-- holiday calendars and holidays. Also adds tenant_keys (field encryption) and
-- a helper that applies the standard tenant RLS policy.

-- +goose Up

-- +goose StatementBegin
-- Applies ENABLE + FORCE RLS and the tenant_isolation policy to a table with a
-- tenant_id column. Owner-only; used by migrations.
CREATE FUNCTION ringi_tenant_rls(tbl regclass) RETURNS void LANGUAGE plpgsql AS $$
BEGIN
    EXECUTE format('ALTER TABLE %s ENABLE ROW LEVEL SECURITY', tbl);
    EXECUTE format('ALTER TABLE %s FORCE ROW LEVEL SECURITY', tbl);
    EXECUTE format($p$CREATE POLICY tenant_isolation ON %s
        USING (tenant_id = nullif(current_setting('app.tenant_id', true), '')::uuid)
        WITH CHECK (tenant_id = nullif(current_setting('app.tenant_id', true), '')::uuid)$p$, tbl);
END
$$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION ringi_tenant_rls(regclass) FROM PUBLIC;

CREATE TABLE tenant_keys (
    tenant_id   uuid        PRIMARY KEY REFERENCES tenants (id) ON DELETE CASCADE,
    wrapped_key bytea       NOT NULL,
    key_version int         NOT NULL,
    created_at  timestamptz NOT NULL
);
SELECT ringi_tenant_rls('tenant_keys');
REVOKE UPDATE, DELETE ON tenant_keys FROM ringi_app;

CREATE TABLE holiday_calendars (
    id           uuid        PRIMARY KEY,
    tenant_id    uuid        NOT NULL REFERENCES tenants (id) ON DELETE CASCADE,
    name         text        NOT NULL CHECK (length(name) BETWEEN 1 AND 200),
    country_code char(2),
    created_at   timestamptz NOT NULL,
    updated_at   timestamptz NOT NULL,
    archived_at  timestamptz,
    UNIQUE (tenant_id, id)
);
CREATE UNIQUE INDEX holiday_calendars_name_idx ON holiday_calendars (tenant_id, lower(name)) WHERE archived_at IS NULL;
SELECT ringi_tenant_rls('holiday_calendars');

CREATE TABLE holidays (
    id          uuid        PRIMARY KEY,
    tenant_id   uuid        NOT NULL,
    calendar_id uuid        NOT NULL,
    date        date        NOT NULL,
    name        text        NOT NULL CHECK (length(name) BETWEEN 1 AND 200),
    optional    boolean     NOT NULL DEFAULT false,
    created_at  timestamptz NOT NULL,
    UNIQUE (calendar_id, date),
    FOREIGN KEY (tenant_id, calendar_id) REFERENCES holiday_calendars (tenant_id, id) ON DELETE CASCADE
);
SELECT ringi_tenant_rls('holidays');

CREATE TABLE companies (
    id            uuid        PRIMARY KEY,
    tenant_id     uuid        NOT NULL REFERENCES tenants (id) ON DELETE CASCADE,
    name          text        NOT NULL CHECK (length(name) BETWEEN 1 AND 200),
    legal_name    text,
    country_code  char(2)     NOT NULL,
    currency_code char(3)     NOT NULL,
    created_at    timestamptz NOT NULL,
    updated_at    timestamptz NOT NULL,
    archived_at   timestamptz,
    UNIQUE (tenant_id, id)
);
CREATE UNIQUE INDEX companies_name_idx ON companies (tenant_id, lower(name)) WHERE archived_at IS NULL;
SELECT ringi_tenant_rls('companies');

CREATE TABLE branches (
    id                  uuid             PRIMARY KEY,
    tenant_id           uuid             NOT NULL,
    company_id          uuid             NOT NULL,
    name                text             NOT NULL CHECK (length(name) BETWEEN 1 AND 200),
    address             text,
    time_zone           text             NOT NULL,
    holiday_calendar_id uuid,
    latitude            double precision CHECK (latitude BETWEEN -90 AND 90),
    longitude           double precision CHECK (longitude BETWEEN -180 AND 180),
    geofence_radius_m   integer          CHECK (geofence_radius_m BETWEEN 10 AND 100000),
    created_at          timestamptz      NOT NULL,
    updated_at          timestamptz      NOT NULL,
    archived_at         timestamptz,
    UNIQUE (tenant_id, id),
    FOREIGN KEY (tenant_id, company_id) REFERENCES companies (tenant_id, id),
    FOREIGN KEY (tenant_id, holiday_calendar_id) REFERENCES holiday_calendars (tenant_id, id),
    CHECK ((latitude IS NULL) = (longitude IS NULL))
);
CREATE UNIQUE INDEX branches_name_idx ON branches (tenant_id, company_id, lower(name)) WHERE archived_at IS NULL;
SELECT ringi_tenant_rls('branches');

CREATE TABLE departments (
    id          uuid        PRIMARY KEY,
    tenant_id   uuid        NOT NULL,
    company_id  uuid        NOT NULL,
    parent_id   uuid,
    name        text        NOT NULL CHECK (length(name) BETWEEN 1 AND 200),
    created_at  timestamptz NOT NULL,
    updated_at  timestamptz NOT NULL,
    archived_at timestamptz,
    UNIQUE (tenant_id, id),
    FOREIGN KEY (tenant_id, company_id) REFERENCES companies (tenant_id, id),
    FOREIGN KEY (tenant_id, parent_id) REFERENCES departments (tenant_id, id),
    CHECK (parent_id IS NULL OR parent_id <> id)
);
CREATE UNIQUE INDEX departments_name_idx ON departments (tenant_id, company_id, lower(name)) WHERE archived_at IS NULL;
SELECT ringi_tenant_rls('departments');

CREATE TABLE designations (
    id          uuid        PRIMARY KEY,
    tenant_id   uuid        NOT NULL REFERENCES tenants (id) ON DELETE CASCADE,
    name        text        NOT NULL CHECK (length(name) BETWEEN 1 AND 200),
    grade       text,
    created_at  timestamptz NOT NULL,
    updated_at  timestamptz NOT NULL,
    archived_at timestamptz,
    UNIQUE (tenant_id, id)
);
CREATE UNIQUE INDEX designations_name_idx ON designations (tenant_id, lower(name)) WHERE archived_at IS NULL;
SELECT ringi_tenant_rls('designations');

-- +goose Down
DROP TABLE designations;
DROP TABLE departments;
DROP TABLE branches;
DROP TABLE companies;
DROP TABLE holidays;
DROP TABLE holiday_calendars;
DROP TABLE tenant_keys;
DROP FUNCTION ringi_tenant_rls(regclass);
