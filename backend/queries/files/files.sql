-- name: CreateFile :one
INSERT INTO files (id, tenant_id, owner_user_id, purpose, file_name, content_type, size_bytes, sha256, storage_key, created_at)
VALUES (@id, @tenant_id, @owner_user_id, @purpose, @file_name, @content_type, @size_bytes, @sha256, @storage_key, @now)
RETURNING *;

-- name: GetFile :one
SELECT * FROM files WHERE id = @id;
