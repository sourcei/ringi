-- name: CreateOrganisationInvite :one
INSERT INTO organisation_invites (id, email, token_hash, created_at, expires_at, created_by)
VALUES (@id, @email, @token_hash, @created_at, @expires_at, @created_by)
RETURNING *;

-- name: ListOrganisationInvites :many
SELECT * FROM organisation_invites
WHERE sqlc.narg('after_id')::uuid IS NULL OR (created_at, id) < (sqlc.narg('after_at')::timestamptz, sqlc.narg('after_id')::uuid)
ORDER BY created_at DESC, id DESC
LIMIT @row_limit;

-- name: RevokeOrganisationInvite :one
UPDATE organisation_invites SET revoked_at = @revoked_at
WHERE id = @id AND used_at IS NULL AND revoked_at IS NULL
RETURNING *;

-- name: GetOrganisationInvite :one
SELECT * FROM organisation_invites WHERE id = @id;

-- name: GetOrganisationInviteForUpdate :one
SELECT * FROM organisation_invites WHERE token_hash = @token_hash FOR UPDATE;

-- name: UseOrganisationInvite :exec
UPDATE organisation_invites SET used_at = @used_at, tenant_id = @tenant_id WHERE id = @id;

-- name: CreateAuthToken :exec
INSERT INTO auth_tokens (id, tenant_id, user_id, purpose, created_at, expires_at, created_by)
VALUES (@id, @tenant_id, @user_id, @purpose, @created_at, @expires_at, @created_by);

-- name: GetAuthToken :one
SELECT * FROM auth_tokens WHERE id = @id;

-- name: SetAuthTokenHash :exec
UPDATE auth_tokens SET token_hash = @token_hash WHERE id = @id AND used_at IS NULL;

-- name: GetAuthTokenByHashForUpdate :one
SELECT * FROM auth_tokens WHERE token_hash = @token_hash FOR UPDATE;

-- name: UseAuthToken :exec
UPDATE auth_tokens SET used_at = @used_at WHERE id = @id;

-- name: ExpireUserTokens :exec
-- Earlier unused links of the same purpose stop working when a new one is sent.
UPDATE auth_tokens SET used_at = @used_at
WHERE user_id = @user_id AND purpose = @purpose AND used_at IS NULL;

-- name: SetUserPassword :exec
UPDATE users SET password_hash = @password_hash, updated_at = @updated_at WHERE id = @id;
