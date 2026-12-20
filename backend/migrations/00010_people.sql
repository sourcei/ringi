-- People: employees with a reporting hierarchy, addresses, emergency contacts,
-- encrypted bank accounts and government ids, and profile change requests.

-- +goose Up

CREATE TABLE employees (
    id                  uuid        PRIMARY KEY,
    tenant_id           uuid        NOT NULL REFERENCES tenants (id) ON DELETE CASCADE,
    employee_code       text        NOT NULL CHECK (length(employee_code) BETWEEN 1 AND 50),
    first_name          text        NOT NULL CHECK (length(first_name) BETWEEN 1 AND 100),
    last_name           text        NOT NULL DEFAULT '' CHECK (length(last_name) <= 100),
    legal_name          text,
    work_email          text        CHECK (work_email = lower(work_email)),
    personal_email      text,
    phone               text,
    date_of_birth       date,
    gender              text        CHECK (gender IN ('female', 'male', 'non_binary', 'undisclosed')),
    date_of_joining     date        NOT NULL,
    date_of_leaving     date,
    employment_type     text        NOT NULL DEFAULT 'full_time' CHECK (employment_type IN ('full_time', 'part_time', 'contract', 'intern')),
    status              text        NOT NULL DEFAULT 'active' CHECK (status IN ('active', 'exited')),
    company_id          uuid        NOT NULL,
    branch_id           uuid,
    department_id       uuid,
    designation_id      uuid,
    manager_id          uuid,
    user_id             uuid,
    created_at          timestamptz NOT NULL,
    updated_at          timestamptz NOT NULL,
    UNIQUE (tenant_id, id),
    UNIQUE (tenant_id, user_id),
    FOREIGN KEY (tenant_id, company_id) REFERENCES companies (tenant_id, id),
    FOREIGN KEY (tenant_id, branch_id) REFERENCES branches (tenant_id, id),
    FOREIGN KEY (tenant_id, department_id) REFERENCES departments (tenant_id, id),
    FOREIGN KEY (tenant_id, designation_id) REFERENCES designations (tenant_id, id),
    FOREIGN KEY (tenant_id, manager_id) REFERENCES employees (tenant_id, id),
    FOREIGN KEY (tenant_id, user_id) REFERENCES users (tenant_id, id),
    CHECK (manager_id IS NULL OR manager_id <> id),
    CHECK (date_of_leaving IS NULL OR date_of_leaving >= date_of_joining)
);
CREATE UNIQUE INDEX employees_code_idx ON employees (tenant_id, lower(employee_code));
CREATE UNIQUE INDEX employees_work_email_idx ON employees (tenant_id, work_email) WHERE work_email IS NOT NULL;
CREATE INDEX employees_manager_idx ON employees (tenant_id, manager_id);
CREATE INDEX employees_name_idx ON employees (tenant_id, lower(first_name || ' ' || last_name), id);
SELECT ringi_tenant_rls('employees');

-- +goose StatementBegin
-- Rejects reporting cycles. A per-tenant advisory lock serialises hierarchy
-- changes so two concurrent updates cannot create a cycle together.
CREATE FUNCTION employees_prevent_cycle() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF NEW.manager_id IS NULL THEN
        RETURN NEW;
    END IF;
    PERFORM pg_advisory_xact_lock(hashtextextended('employees_hierarchy:' || NEW.tenant_id::text, 0));
    IF EXISTS (
        WITH RECURSIVE chain(id) AS (
            SELECT NEW.manager_id
            UNION
            SELECT e.manager_id FROM employees e JOIN chain c ON e.id = c.id
            WHERE e.tenant_id = NEW.tenant_id AND e.manager_id IS NOT NULL
        )
        SELECT 1 FROM chain WHERE id = NEW.id
    ) THEN
        RAISE EXCEPTION 'reporting cycle: employee % cannot report to %', NEW.id, NEW.manager_id
            USING ERRCODE = 'check_violation', CONSTRAINT = 'employees_no_cycle';
    END IF;
    RETURN NEW;
END
$$;
-- +goose StatementEnd
CREATE TRIGGER employees_prevent_cycle
    BEFORE INSERT OR UPDATE OF manager_id ON employees
    FOR EACH ROW EXECUTE FUNCTION employees_prevent_cycle();

CREATE TABLE employee_contacts (
    id           uuid        PRIMARY KEY,
    tenant_id    uuid        NOT NULL,
    employee_id  uuid        NOT NULL,
    kind         text        NOT NULL CHECK (kind IN ('current_address', 'permanent_address')),
    line1        text        NOT NULL,
    line2        text,
    city         text        NOT NULL,
    state        text,
    postal_code  text,
    country_code char(2)     NOT NULL,
    updated_at   timestamptz NOT NULL,
    UNIQUE (employee_id, kind),
    FOREIGN KEY (tenant_id, employee_id) REFERENCES employees (tenant_id, id) ON DELETE CASCADE
);
SELECT ringi_tenant_rls('employee_contacts');

CREATE TABLE emergency_contacts (
    id           uuid        PRIMARY KEY,
    tenant_id    uuid        NOT NULL,
    employee_id  uuid        NOT NULL,
    name         text        NOT NULL CHECK (length(name) BETWEEN 1 AND 200),
    relationship text        NOT NULL,
    phone        text        NOT NULL,
    email        text,
    created_at   timestamptz NOT NULL,
    FOREIGN KEY (tenant_id, employee_id) REFERENCES employees (tenant_id, id) ON DELETE CASCADE
);
CREATE INDEX emergency_contacts_employee_idx ON emergency_contacts (tenant_id, employee_id);
SELECT ringi_tenant_rls('emergency_contacts');

-- Sensitive data: *_enc columns are AES-256-GCM ciphertexts sealed with the
-- tenant's data key (platform/crypto). Only last4 is stored in clear.
CREATE TABLE employee_bank_accounts (
    id                   uuid        PRIMARY KEY,
    tenant_id            uuid        NOT NULL,
    employee_id          uuid        NOT NULL UNIQUE,
    account_holder_name  text        NOT NULL,
    bank_name            text        NOT NULL,
    account_number_enc   bytea       NOT NULL,
    account_number_last4 text        NOT NULL,
    routing_type         text        NOT NULL CHECK (routing_type IN ('ifsc', 'iban', 'swift', 'other')),
    routing_code_enc     bytea       NOT NULL,
    updated_at           timestamptz NOT NULL,
    FOREIGN KEY (tenant_id, employee_id) REFERENCES employees (tenant_id, id) ON DELETE CASCADE
);
SELECT ringi_tenant_rls('employee_bank_accounts');

CREATE TABLE employee_government_ids (
    id          uuid        PRIMARY KEY,
    tenant_id   uuid        NOT NULL,
    employee_id uuid        NOT NULL,
    id_type     text        NOT NULL CHECK (id_type IN ('pan', 'aadhaar', 'passport', 'emirates_id', 'uae_visa', 'other')),
    number_enc  bytea       NOT NULL,
    last4       text        NOT NULL,
    expires_on  date,
    updated_at  timestamptz NOT NULL,
    UNIQUE (employee_id, id_type),
    FOREIGN KEY (tenant_id, employee_id) REFERENCES employees (tenant_id, id) ON DELETE CASCADE
);
SELECT ringi_tenant_rls('employee_government_ids');

-- Changes to sensitive fields need HR approval. payload_enc holds the
-- requested values (encrypted); summary holds a non-sensitive description.
CREATE TABLE profile_change_requests (
    id            uuid        PRIMARY KEY,
    tenant_id     uuid        NOT NULL,
    employee_id   uuid        NOT NULL,
    requested_by  uuid        NOT NULL,
    kind          text        NOT NULL CHECK (kind IN ('legal_name', 'bank_account', 'government_id')),
    payload_enc   bytea       NOT NULL,
    summary       jsonb       NOT NULL DEFAULT '{}'::jsonb,
    status        text        NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'approved', 'rejected', 'cancelled')),
    decided_by    uuid,
    decided_at    timestamptz,
    decision_note text,
    created_at    timestamptz NOT NULL,
    FOREIGN KEY (tenant_id, employee_id) REFERENCES employees (tenant_id, id) ON DELETE CASCADE
);
CREATE INDEX profile_change_requests_status_idx ON profile_change_requests (tenant_id, status, created_at);
SELECT ringi_tenant_rls('profile_change_requests');

-- +goose Down
DROP TABLE profile_change_requests;
DROP TABLE employee_government_ids;
DROP TABLE employee_bank_accounts;
DROP TABLE emergency_contacts;
DROP TABLE employee_contacts;
DROP TRIGGER employees_prevent_cycle ON employees;
DROP FUNCTION employees_prevent_cycle();
DROP TABLE employees;
