-- name: CreateUser :one
INSERT INTO users (id, tenant_id, email, password_hash, full_name, status, created_at, updated_at)
VALUES (@id, @tenant_id, @email, @password_hash, @full_name, 'active', @created_at, @created_at)
RETURNING *;

-- name: GetUserByEmail :one
SELECT * FROM users WHERE email = @email;

-- name: GetUser :one
SELECT * FROM users WHERE id = @id;

-- name: GrantRole :exec
INSERT INTO user_roles (tenant_id, user_id, role, granted_at, granted_by)
VALUES (@tenant_id, @user_id, @role, @granted_at, @granted_by)
ON CONFLICT DO NOTHING;

-- name: ListUserRoles :many
SELECT role FROM user_roles WHERE user_id = @user_id ORDER BY role;

-- name: RevokeAllRoles :exec
DELETE FROM user_roles WHERE user_id = @user_id;

-- name: RevokeRole :exec
DELETE FROM user_roles WHERE user_id = @user_id AND role = @role;

-- name: ListAccounts :many
SELECT u.id, u.email, u.status, (u.password_hash IS NOT NULL)::boolean AS has_password, coalesce(array_agg(r.role ORDER BY r.role) FILTER (WHERE r.role IS NOT NULL), '{}')::text[] AS roles
FROM users u LEFT JOIN user_roles r ON r.user_id = u.id
WHERE u.id = ANY(@ids::uuid[])
GROUP BY u.id;

-- name: UsersWithRole :many
SELECT u.id FROM users u JOIN user_roles r ON r.user_id = u.id
WHERE r.role = @role AND u.status = 'active';

-- name: UserNames :many
SELECT id, full_name FROM users WHERE id = ANY(@ids::uuid[]);

-- name: SetUserStatus :exec
UPDATE users SET status = @status, updated_at = @updated_at WHERE id = @id;
