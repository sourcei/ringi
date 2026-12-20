-- name: CreateSession :one
INSERT INTO sessions (id, tenant_id, user_id, family_id, token_hash, created_at, expires_at)
VALUES (@id, @tenant_id, @user_id, @family_id, @token_hash, @created_at, @expires_at)
RETURNING *;

-- name: GetSessionByTokenHashForUpdate :one
SELECT * FROM sessions WHERE token_hash = @token_hash FOR UPDATE;

-- name: MarkSessionRotated :exec
UPDATE sessions SET rotated_at = @rotated_at WHERE id = @id;

-- name: RevokeSessionFamily :execrows
UPDATE sessions SET revoked_at = @revoked_at
WHERE family_id = @family_id AND revoked_at IS NULL;

-- name: RevokeUserSessions :execrows
UPDATE sessions SET revoked_at = @revoked_at
WHERE user_id = @user_id AND revoked_at IS NULL;

-- name: FamilyStartedAt :one
SELECT min(created_at)::timestamptz FROM sessions WHERE family_id = @family_id;
