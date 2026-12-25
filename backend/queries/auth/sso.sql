-- name: GetSsoSettings :one
SELECT * FROM sso_settings WHERE tenant_id = @tenant_id;

-- name: UpsertSsoSettings :one
INSERT INTO sso_settings (tenant_id, mode, label, issuer, client_id, client_secret_enc, allowed_domains, created_at, updated_at, updated_by)
VALUES (@tenant_id, @mode, @label, @issuer, @client_id, @client_secret_enc, @allowed_domains, @now, @now, @updated_by)
ON CONFLICT (tenant_id) DO UPDATE SET
    mode = EXCLUDED.mode,
    label = EXCLUDED.label,
    issuer = EXCLUDED.issuer,
    client_id = EXCLUDED.client_id,
    client_secret_enc = EXCLUDED.client_secret_enc,
    allowed_domains = EXCLUDED.allowed_domains,
    updated_at = EXCLUDED.updated_at,
    updated_by = EXCLUDED.updated_by
RETURNING *;

-- name: DeleteExpiredSsoLogins :exec
DELETE FROM sso_logins WHERE expires_at < @now;

-- name: CreateSsoLogin :exec
INSERT INTO sso_logins (id, tenant_id, state_hash, browser_hash, nonce, code_verifier, created_at, expires_at)
VALUES (@id, @tenant_id, @state_hash, @browser_hash, @nonce, @code_verifier, @created_at, @expires_at);

-- name: GetSsoLoginByStateForUpdate :one
SELECT * FROM sso_logins WHERE state_hash = @state_hash FOR UPDATE;

-- name: CompleteSsoLogin :exec
UPDATE sso_logins SET user_id = @user_id, code_hash = @code_hash, code_expires_at = @code_expires_at
WHERE id = @id AND user_id IS NULL;

-- name: FailSsoLogin :exec
UPDATE sso_logins SET used_at = @used_at WHERE id = @id;

-- name: GetSsoLoginByCodeForUpdate :one
SELECT * FROM sso_logins WHERE code_hash = @code_hash FOR UPDATE;

-- name: GetIdentity :one
SELECT * FROM user_identities WHERE issuer = @issuer AND subject = @subject;

-- name: GetUserIdentityForIssuer :one
SELECT * FROM user_identities WHERE user_id = @user_id AND issuer = @issuer;

-- name: CreateIdentity :exec
INSERT INTO user_identities (id, tenant_id, user_id, issuer, subject, created_at, last_login_at)
VALUES (@id, @tenant_id, @user_id, @issuer, @subject, @now, @now);

-- name: TouchIdentity :exec
UPDATE user_identities SET last_login_at = @now WHERE id = @id;
