-- +goose Up
-- Invite-only sign-up and password reset.
--
-- organisation_invites is a platform table: it exists before any tenant, so it
-- has no tenant_id and no RLS. It holds only an email address and a hash of
-- the one-time token; operators create rows with `api invite-organisation`.
CREATE TABLE organisation_invites (
    id          uuid        PRIMARY KEY,
    email       text        NOT NULL CHECK (email = lower(email) AND length(email) BETWEEN 3 AND 320),
    token_hash  bytea       NOT NULL UNIQUE,
    created_at  timestamptz NOT NULL,
    expires_at  timestamptz NOT NULL,
    used_at     timestamptz,
    tenant_id   uuid        REFERENCES tenants (id) ON DELETE SET NULL
);
GRANT SELECT, UPDATE ON organisation_invites TO ringi_app;
REVOKE INSERT, DELETE ON organisation_invites FROM ringi_app;

-- One-time links for a user: accepting an invite (setting a first password)
-- and resetting a password. The token hash is written by the job that emails
-- the link, so the secret itself is never stored.
CREATE TABLE auth_tokens (
    id          uuid        PRIMARY KEY,
    tenant_id   uuid        NOT NULL REFERENCES tenants (id) ON DELETE CASCADE,
    user_id     uuid        NOT NULL,
    purpose     text        NOT NULL CHECK (purpose IN ('invite', 'password_reset')),
    token_hash  bytea       UNIQUE,
    created_at  timestamptz NOT NULL,
    expires_at  timestamptz NOT NULL,
    used_at     timestamptz,
    created_by  uuid,
    FOREIGN KEY (tenant_id, user_id) REFERENCES users (tenant_id, id) ON DELETE CASCADE
);
CREATE INDEX auth_tokens_user ON auth_tokens (tenant_id, user_id) WHERE used_at IS NULL;
SELECT ringi_tenant_rls('auth_tokens');

-- +goose Down
DROP TABLE auth_tokens;
DROP TABLE organisation_invites;
