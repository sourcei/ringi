-- Leave: types, policies, assignments, an append-only ledger and requests.
-- Day amounts are integers in hundredths of a day (150 = 1.5 days), so
-- half days and pro-rata accruals add up exactly.
-- Also: uploaded files (leave attachments) and weekly off days per calendar.

-- +goose Up

-- Lets exclusion constraints combine uuid equality with date-range overlap.
CREATE EXTENSION IF NOT EXISTS btree_gist;

-- Weekly off days (ISO weekdays, 1 = Monday) belong to the holiday calendar,
-- because they vary by country the same way holidays do.
ALTER TABLE holiday_calendars ADD COLUMN weekly_off_days smallint[] NOT NULL DEFAULT '{6,7}'
    CHECK (weekly_off_days <@ '{1,2,3,4,5,6,7}'::smallint[] AND cardinality(weekly_off_days) <= 6);

CREATE TABLE files (
    id            uuid        PRIMARY KEY,
    tenant_id     uuid        NOT NULL REFERENCES tenants (id) ON DELETE CASCADE,
    owner_user_id uuid        NOT NULL,
    purpose       text        NOT NULL CHECK (purpose IN ('leave_attachment')),
    file_name     text        NOT NULL CHECK (length(file_name) BETWEEN 1 AND 255),
    content_type  text        NOT NULL,
    size_bytes    bigint      NOT NULL CHECK (size_bytes > 0),
    sha256        bytea       NOT NULL,
    storage_key   text        NOT NULL,
    created_at    timestamptz NOT NULL,
    UNIQUE (tenant_id, id),
    FOREIGN KEY (tenant_id, owner_user_id) REFERENCES users (tenant_id, id)
);
SELECT ringi_tenant_rls('files');

CREATE TABLE leave_types (
    id                  uuid        PRIMARY KEY,
    tenant_id           uuid        NOT NULL REFERENCES tenants (id) ON DELETE CASCADE,
    code                text        NOT NULL CHECK (length(code) BETWEEN 1 AND 20),
    name                text        NOT NULL CHECK (length(name) BETWEEN 1 AND 100),
    paid                boolean     NOT NULL,
    allow_half_day      boolean     NOT NULL DEFAULT true,
    -- Require an attachment when a request is longer than this many days
    -- (0 = always). NULL = never required.
    attachment_after_days int       CHECK (attachment_after_days >= 0),
    eligible_gender     text        CHECK (eligible_gender IN ('female', 'male', 'non_binary')),
    min_tenure_days     int         NOT NULL DEFAULT 0 CHECK (min_tenure_days >= 0),
    -- Unpaid types (and others with no entitlement) skip the balance check.
    tracks_balance      boolean     NOT NULL DEFAULT true,
    created_at          timestamptz NOT NULL,
    updated_at          timestamptz NOT NULL,
    archived_at         timestamptz,
    UNIQUE (tenant_id, id)
);
CREATE UNIQUE INDEX leave_types_code_idx ON leave_types (tenant_id, lower(code));
SELECT ringi_tenant_rls('leave_types');

CREATE TABLE leave_policies (
    id             uuid        PRIMARY KEY,
    tenant_id      uuid        NOT NULL REFERENCES tenants (id) ON DELETE CASCADE,
    name           text        NOT NULL CHECK (length(name) BETWEEN 1 AND 100),
    created_at     timestamptz NOT NULL,
    updated_at     timestamptz NOT NULL,
    archived_at    timestamptz,
    UNIQUE (tenant_id, id)
);
CREATE UNIQUE INDEX leave_policies_name_idx ON leave_policies (tenant_id, lower(name)) WHERE archived_at IS NULL;
SELECT ringi_tenant_rls('leave_policies');

-- One entitlement rule per leave type in a policy, effective-dated (rule 6):
-- changing an entitlement adds a new rule from a date; history is kept.
CREATE TABLE leave_policy_rules (
    id                     uuid    PRIMARY KEY,
    tenant_id              uuid    NOT NULL REFERENCES tenants (id) ON DELETE CASCADE,
    policy_id              uuid    NOT NULL,
    leave_type_id          uuid    NOT NULL,
    effective_from         date    NOT NULL,
    effective_to           date,
    accrual                text    NOT NULL CHECK (accrual IN ('yearly', 'monthly', 'none')),
    annual_amount          bigint  NOT NULL CHECK (annual_amount BETWEEN 0 AND 36600),
    prorate_joiners        boolean NOT NULL DEFAULT true,
    -- Unused balance kept at year end (NULL = all of it).
    carry_forward_max      bigint  CHECK (carry_forward_max >= 0),
    -- Carried-over days expire this many months into the new year (NULL = never).
    carry_forward_expiry_months int CHECK (carry_forward_expiry_months BETWEEN 1 AND 12),
    max_consecutive_days   int     CHECK (max_consecutive_days > 0),
    allow_negative         boolean NOT NULL DEFAULT false,
    CHECK (effective_to IS NULL OR effective_to >= effective_from),
    UNIQUE (tenant_id, id),
    FOREIGN KEY (tenant_id, policy_id) REFERENCES leave_policies (tenant_id, id) ON DELETE CASCADE,
    FOREIGN KEY (tenant_id, leave_type_id) REFERENCES leave_types (tenant_id, id),
    CONSTRAINT leave_policy_rules_no_overlap EXCLUDE USING gist (tenant_id WITH =, policy_id WITH =, leave_type_id WITH =,
        daterange(effective_from, effective_to, '[]') WITH &&)
);
SELECT ringi_tenant_rls('leave_policy_rules');

-- Who a policy applies to. The most specific scope wins:
-- employee > designation > department > company.
CREATE TABLE leave_policy_assignments (
    id             uuid    PRIMARY KEY,
    tenant_id      uuid    NOT NULL REFERENCES tenants (id) ON DELETE CASCADE,
    policy_id      uuid    NOT NULL,
    scope          text    NOT NULL CHECK (scope IN ('company', 'department', 'designation', 'employee')),
    scope_id       uuid    NOT NULL,
    effective_from date    NOT NULL,
    effective_to   date,
    CHECK (effective_to IS NULL OR effective_to >= effective_from),
    UNIQUE (tenant_id, id),
    FOREIGN KEY (tenant_id, policy_id) REFERENCES leave_policies (tenant_id, id) ON DELETE CASCADE,
    CONSTRAINT leave_policy_assignments_no_overlap EXCLUDE USING gist (tenant_id WITH =, scope WITH =, scope_id WITH =,
        daterange(effective_from, effective_to, '[]') WITH &&)
);
SELECT ringi_tenant_rls('leave_policy_assignments');

CREATE TABLE leave_requests (
    id              uuid        PRIMARY KEY,
    tenant_id       uuid        NOT NULL REFERENCES tenants (id) ON DELETE CASCADE,
    employee_id     uuid        NOT NULL,
    leave_type_id   uuid        NOT NULL,
    start_date      date        NOT NULL,
    end_date        date        NOT NULL,
    -- Half days: start in the afternoon and/or end at midday.
    start_half      boolean     NOT NULL DEFAULT false,
    end_half        boolean     NOT NULL DEFAULT false,
    amount          bigint      NOT NULL CHECK (amount > 0),
    reason          text        CHECK (length(reason) <= 2000),
    attachment_id   uuid,
    status          text        NOT NULL CHECK (status IN ('pending', 'approved', 'rejected', 'cancelled')),
    decision_note   text,
    decided_by      uuid,
    decided_at      timestamptz,
    cancelled_by    uuid,
    created_at      timestamptz NOT NULL,
    updated_at      timestamptz NOT NULL,
    CHECK (end_date >= start_date),
    CHECK (NOT (start_date = end_date AND start_half AND end_half)),
    UNIQUE (tenant_id, id),
    FOREIGN KEY (tenant_id, employee_id) REFERENCES employees (tenant_id, id),
    FOREIGN KEY (tenant_id, leave_type_id) REFERENCES leave_types (tenant_id, id),
    FOREIGN KEY (tenant_id, attachment_id) REFERENCES files (tenant_id, id)
);
CREATE INDEX leave_requests_employee_idx ON leave_requests (tenant_id, employee_id, start_date);
CREATE INDEX leave_requests_dates_idx ON leave_requests (tenant_id, start_date, end_date) WHERE status IN ('pending', 'approved');
SELECT ringi_tenant_rls('leave_requests');

-- The ledger (rule 4): every change to a balance is a new row; balances are
-- sums. Rows are never updated or deleted, enforced below for the app role.
CREATE TABLE leave_ledger (
    id               uuid        PRIMARY KEY,
    tenant_id        uuid        NOT NULL REFERENCES tenants (id) ON DELETE CASCADE,
    employee_id      uuid        NOT NULL,
    leave_type_id    uuid        NOT NULL,
    entry_date       date        NOT NULL,
    kind             text        NOT NULL CHECK (kind IN ('accrual', 'carry_forward_lapse', 'carry_forward_expiry', 'taken', 'taken_reversal', 'adjustment')),
    amount           bigint      NOT NULL CHECK (amount <> 0),
    -- Idempotency for job-posted entries, e.g. 'accrual:2026-03' or 'lapse:2026'.
    period           text,
    leave_request_id uuid,
    note             text        CHECK (length(note) <= 500),
    created_by       uuid,
    created_at       timestamptz NOT NULL,
    FOREIGN KEY (tenant_id, employee_id) REFERENCES employees (tenant_id, id),
    FOREIGN KEY (tenant_id, leave_type_id) REFERENCES leave_types (tenant_id, id),
    FOREIGN KEY (tenant_id, leave_request_id) REFERENCES leave_requests (tenant_id, id)
);
CREATE UNIQUE INDEX leave_ledger_period_idx ON leave_ledger (tenant_id, employee_id, leave_type_id, period) WHERE period IS NOT NULL;
CREATE INDEX leave_ledger_balance_idx ON leave_ledger (tenant_id, employee_id, leave_type_id, entry_date);
SELECT ringi_tenant_rls('leave_ledger');
REVOKE UPDATE, DELETE, TRUNCATE ON leave_ledger FROM ringi_app;

-- +goose Down
DROP TABLE leave_ledger;
DROP TABLE leave_requests;
DROP TABLE leave_policy_assignments;
DROP TABLE leave_policy_rules;
DROP TABLE leave_policies;
DROP TABLE leave_types;
DROP TABLE files;
ALTER TABLE holiday_calendars DROP COLUMN weekly_off_days;
DROP EXTENSION IF EXISTS btree_gist;
