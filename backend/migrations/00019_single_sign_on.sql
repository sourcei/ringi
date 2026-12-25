-- +goose Up
-- Single sign-on with OpenID Connect, set up per organisation by its admins.

-- One row per organisation. The client secret is sealed with the
-- organisation's data key (rule 12) and never returned by the API.
CREATE TABLE sso_settings (
    tenant_id         uuid        PRIMARY KEY REFERENCES tenants (id) ON DELETE CASCADE,
    mode              text        NOT NULL CHECK (mode IN ('off', 'optional', 'required')),
    label             text        NOT NULL CHECK (length(label) <= 40),
    issuer            text        NOT NULL CHECK (length(issuer) <= 500),
    client_id         text        NOT NULL CHECK (length(client_id) <= 500),
    client_secret_enc bytea,
    allowed_domains   text[]      NOT NULL DEFAULT '{}' CHECK (cardinality(allowed_domains) <= 20),
    created_at        timestamptz NOT NULL,
    updated_at        timestamptz NOT NULL,
    updated_by        uuid
);
SELECT ringi_tenant_rls('sso_settings');

-- Which identity-provider account belongs to which person. The first sign-in
-- matches by verified email; later ones by the provider's subject, so a
-- changed or reused email address can't move an account to someone else.
CREATE TABLE user_identities (
    id            uuid        PRIMARY KEY,
    tenant_id     uuid        NOT NULL,
    user_id       uuid        NOT NULL,
    issuer        text        NOT NULL,
    subject       text        NOT NULL CHECK (length(subject) BETWEEN 1 AND 255),
    created_at    timestamptz NOT NULL,
    last_login_at timestamptz NOT NULL,
    UNIQUE (tenant_id, issuer, subject),
    UNIQUE (tenant_id, user_id, issuer),
    FOREIGN KEY (tenant_id, user_id) REFERENCES users (tenant_id, id) ON DELETE CASCADE
);
SELECT ringi_tenant_rls('user_identities');

-- A sign-in in progress: the state, nonce and PKCE verifier sent to the
-- provider, the browser it belongs to, and then the one-time code the web app
-- exchanges for a session. Rows live for minutes.
CREATE TABLE sso_logins (
    id              uuid        PRIMARY KEY,
    tenant_id       uuid        NOT NULL REFERENCES tenants (id) ON DELETE CASCADE,
    state_hash      bytea       NOT NULL UNIQUE,
    browser_hash    bytea       NOT NULL,
    nonce           text        NOT NULL,
    code_verifier   text        NOT NULL,
    created_at      timestamptz NOT NULL,
    expires_at      timestamptz NOT NULL,
    user_id         uuid,
    code_hash       bytea       UNIQUE,
    code_expires_at timestamptz,
    used_at         timestamptz
);
CREATE INDEX sso_logins_expiry ON sso_logins (tenant_id, expires_at);
SELECT ringi_tenant_rls('sso_logins');

-- +goose Down
DROP TABLE sso_logins;
DROP TABLE user_identities;
DROP TABLE sso_settings;
