-- name: InsertAuditEvent :exec
INSERT INTO audit_events (id, tenant_id, occurred_at, actor_type, actor_id, action, entity_type, entity_id, request_id, data)
VALUES (@id, @tenant_id, @occurred_at, @actor_type, @actor_id, @action, @entity_type, @entity_id, @request_id, @data);

-- name: ListAuditEvents :many
SELECT * FROM audit_events ORDER BY occurred_at DESC, id DESC LIMIT @row_limit;
