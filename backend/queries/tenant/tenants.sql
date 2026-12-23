-- name: CreateTenant :one
INSERT INTO tenants (id, name, slug, time_zone, locale, created_at, updated_at)
VALUES (@id, @name, @slug, @time_zone, @locale, @created_at, @created_at)
RETURNING *;

-- name: GetTenant :one
SELECT * FROM tenants WHERE id = @id;

-- name: ResolveTenantSlug :one
-- Runs without a tenant context; returns no rows for unknown or inactive slugs.
SELECT r.id::uuid AS id
FROM (SELECT resolve_tenant_slug(@slug::text) AS id) AS r
WHERE r.id IS NOT NULL;

-- name: UpdateTenantPalette :one
UPDATE tenants SET palette = @palette, updated_at = @now
WHERE id = @id
RETURNING *;
