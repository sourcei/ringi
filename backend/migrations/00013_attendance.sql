-- Attendance: shift types, shift assignments (rosters), check-ins,
-- computed attendance days and regularization requests.
-- Shift times are minutes after local midnight (0-1439) in the employee's
-- branch time zone; a shift whose end is not after its start runs past
-- midnight and belongs to the date it starts on.

-- +goose Up

CREATE TABLE shift_types (
    id                 uuid        PRIMARY KEY,
    tenant_id          uuid        NOT NULL REFERENCES tenants (id) ON DELETE CASCADE,
    name               text        NOT NULL CHECK (length(name) BETWEEN 1 AND 100),
    start_minute       smallint    NOT NULL CHECK (start_minute BETWEEN 0 AND 1439),
    end_minute         smallint    NOT NULL CHECK (end_minute BETWEEN 0 AND 1439),
    -- Arriving more than this many minutes after the start counts as late.
    grace_minutes      smallint    NOT NULL DEFAULT 15 CHECK (grace_minutes BETWEEN 0 AND 240),
    -- Working fewer minutes than this (but some) counts as a half day.
    half_day_minutes   smallint    NOT NULL CHECK (half_day_minutes BETWEEN 0 AND 1440),
    -- Working fewer minutes than this counts as absent even with a check-in.
    absent_minutes     smallint    NOT NULL DEFAULT 0 CHECK (absent_minutes BETWEEN 0 AND 1440),
    -- The tenant's default shift, used for anyone without an assignment.
    is_default         boolean     NOT NULL DEFAULT false,
    active             boolean     NOT NULL DEFAULT true,
    created_at         timestamptz NOT NULL,
    updated_at         timestamptz NOT NULL,
    CHECK (start_minute <> end_minute),
    CHECK (absent_minutes <= half_day_minutes),
    UNIQUE (tenant_id, id)
);
CREATE UNIQUE INDEX shift_types_name_idx ON shift_types (tenant_id, lower(name));
CREATE UNIQUE INDEX shift_types_default_idx ON shift_types (tenant_id) WHERE is_default;
SELECT ringi_tenant_rls('shift_types');

CREATE TABLE shift_assignments (
    id             uuid        PRIMARY KEY,
    tenant_id      uuid        NOT NULL REFERENCES tenants (id) ON DELETE CASCADE,
    employee_id    uuid        NOT NULL,
    shift_type_id  uuid        NOT NULL,
    effective_from date        NOT NULL,
    effective_to   date,
    created_by     uuid,
    created_at     timestamptz NOT NULL,
    CHECK (effective_to IS NULL OR effective_to >= effective_from),
    FOREIGN KEY (tenant_id, employee_id) REFERENCES employees (tenant_id, id),
    FOREIGN KEY (tenant_id, shift_type_id) REFERENCES shift_types (tenant_id, id),
    CONSTRAINT shift_assignments_no_overlap EXCLUDE USING gist (
        tenant_id WITH =, employee_id WITH =,
        daterange(effective_from, effective_to, '[]') WITH &&)
);
CREATE INDEX shift_assignments_employee_idx ON shift_assignments (tenant_id, employee_id, effective_from);
SELECT ringi_tenant_rls('shift_assignments');

-- Check-ins are facts: never updated or deleted (corrections arrive as
-- regularizations, which add new rows with source 'regularization').
CREATE TABLE checkins (
    id               uuid             PRIMARY KEY,
    tenant_id        uuid             NOT NULL REFERENCES tenants (id) ON DELETE CASCADE,
    employee_id      uuid             NOT NULL,
    kind             text             NOT NULL CHECK (kind IN ('in', 'out')),
    at               timestamptz      NOT NULL,
    source           text             NOT NULL CHECK (source IN ('web', 'regularization')),
    latitude         double precision CHECK (latitude BETWEEN -90 AND 90),
    longitude        double precision CHECK (longitude BETWEEN -180 AND 180),
    accuracy_m       real             CHECK (accuracy_m >= 0),
    -- Distance from the branch and whether that was inside its geofence,
    -- when the branch has one and a location was given.
    distance_m       integer,
    within_geofence  boolean,
    branch_id        uuid,
    regularization_id uuid,
    created_at       timestamptz      NOT NULL,
    CHECK ((latitude IS NULL) = (longitude IS NULL)),
    FOREIGN KEY (tenant_id, employee_id) REFERENCES employees (tenant_id, id)
);
CREATE INDEX checkins_employee_at_idx ON checkins (tenant_id, employee_id, at);
SELECT ringi_tenant_rls('checkins');
REVOKE UPDATE, DELETE, TRUNCATE ON checkins FROM ringi_app;

CREATE TABLE regularization_requests (
    id             uuid        PRIMARY KEY,
    tenant_id      uuid        NOT NULL REFERENCES tenants (id) ON DELETE CASCADE,
    employee_id    uuid        NOT NULL,
    work_date      date        NOT NULL,
    check_in_at    timestamptz,
    check_out_at   timestamptz,
    reason         text        NOT NULL CHECK (length(reason) BETWEEN 3 AND 1000),
    status         text        NOT NULL CHECK (status IN ('pending', 'approved', 'rejected', 'cancelled')),
    decision_note  text,
    decided_by     uuid,
    decided_at     timestamptz,
    created_at     timestamptz NOT NULL,
    updated_at     timestamptz NOT NULL,
    CHECK (check_in_at IS NOT NULL OR check_out_at IS NOT NULL),
    CHECK (check_in_at IS NULL OR check_out_at IS NULL OR check_out_at > check_in_at),
    UNIQUE (tenant_id, id),
    FOREIGN KEY (tenant_id, employee_id) REFERENCES employees (tenant_id, id)
);
CREATE INDEX regularization_requests_employee_idx ON regularization_requests (tenant_id, employee_id, work_date);
-- One open request per person and day.
CREATE UNIQUE INDEX regularization_requests_pending_idx ON regularization_requests (tenant_id, employee_id, work_date) WHERE status = 'pending';
SELECT ringi_tenant_rls('regularization_requests');

ALTER TABLE checkins ADD FOREIGN KEY (tenant_id, regularization_id) REFERENCES regularization_requests (tenant_id, id);

-- Attendance days are derived from check-ins, shifts, leave and holidays by
-- the attendance job, which recomputes (upserts) recent days. They are a
-- read model, not a ledger: the check-ins are the source of truth.
CREATE TABLE attendance_days (
    tenant_id        uuid        NOT NULL REFERENCES tenants (id) ON DELETE CASCADE,
    employee_id      uuid        NOT NULL,
    work_date        date        NOT NULL,
    status           text        NOT NULL CHECK (status IN ('present', 'late', 'half_day', 'absent', 'on_leave', 'holiday', 'weekly_off')),
    shift_type_id    uuid,
    first_in         timestamptz,
    last_out         timestamptz,
    worked_minutes   integer     NOT NULL DEFAULT 0 CHECK (worked_minutes >= 0),
    late_minutes     integer     NOT NULL DEFAULT 0 CHECK (late_minutes >= 0),
    -- Half-day leave on a day that was otherwise worked.
    half_day_leave   boolean     NOT NULL DEFAULT false,
    holiday_name     text,
    regularized      boolean     NOT NULL DEFAULT false,
    computed_at      timestamptz NOT NULL,
    PRIMARY KEY (tenant_id, employee_id, work_date),
    FOREIGN KEY (tenant_id, employee_id) REFERENCES employees (tenant_id, id),
    FOREIGN KEY (tenant_id, shift_type_id) REFERENCES shift_types (tenant_id, id)
);
CREATE INDEX attendance_days_date_idx ON attendance_days (tenant_id, work_date);
SELECT ringi_tenant_rls('attendance_days');

-- +goose Down
DROP TABLE attendance_days;
ALTER TABLE checkins DROP CONSTRAINT checkins_tenant_id_regularization_id_fkey;
DROP TABLE regularization_requests;
DROP TABLE checkins;
DROP TABLE shift_assignments;
DROP TABLE shift_types;
