-- name: CreateNotification :one
INSERT INTO notifications (id, tenant_id, user_id, kind, data, link, created_at)
VALUES (@id, @tenant_id, @user_id, @kind, @data, sqlc.narg('link'), @now)
RETURNING *;

-- name: GetNotification :one
SELECT * FROM notifications WHERE id = @id;

-- name: ListNotifications :many
SELECT * FROM notifications
WHERE user_id = @user_id
  AND (NOT @unread_only::boolean OR read_at IS NULL)
  AND (sqlc.narg('after_id')::uuid IS NULL OR (created_at, id) < (sqlc.narg('after_at')::timestamptz, sqlc.narg('after_id')::uuid))
ORDER BY created_at DESC, id DESC
LIMIT @row_limit;

-- name: CountUnread :one
SELECT count(*) FROM notifications WHERE user_id = @user_id AND read_at IS NULL;

-- name: MarkRead :execrows
UPDATE notifications SET read_at = sqlc.arg(now)::timestamptz WHERE id = @id AND user_id = @user_id AND read_at IS NULL;

-- name: MarkAllRead :exec
UPDATE notifications SET read_at = sqlc.arg(now)::timestamptz WHERE user_id = @user_id AND read_at IS NULL;

-- name: ListPreferences :many
SELECT * FROM notification_preferences WHERE user_id = @user_id;

-- name: UpsertPreference :exec
INSERT INTO notification_preferences (tenant_id, user_id, kind, email, push)
VALUES (@tenant_id, @user_id, @kind, @email, coalesce(sqlc.narg('push')::boolean, true))
ON CONFLICT (tenant_id, user_id, kind) DO UPDATE SET email = EXCLUDED.email,
    push = coalesce(sqlc.narg('push')::boolean, notification_preferences.push);

-- name: GetPreference :one
SELECT email, push FROM notification_preferences WHERE user_id = @user_id AND kind = @kind;

-- name: UpsertPushSubscription :one
INSERT INTO push_subscriptions (id, tenant_id, user_id, endpoint, p256dh, auth, user_agent, created_at)
VALUES (@id, @tenant_id, @user_id, @endpoint, @p256dh, @auth, sqlc.narg('user_agent'), @now)
ON CONFLICT (tenant_id, endpoint) DO UPDATE SET user_id = EXCLUDED.user_id, p256dh = EXCLUDED.p256dh, auth = EXCLUDED.auth,
    user_agent = EXCLUDED.user_agent
RETURNING *;

-- name: DeleteMyPushSubscription :execrows
DELETE FROM push_subscriptions WHERE user_id = @user_id AND endpoint = @endpoint;

-- name: ListPushSubscriptions :many
SELECT * FROM push_subscriptions WHERE user_id = @user_id ORDER BY created_at;

-- name: GetPushSubscription :one
SELECT * FROM push_subscriptions WHERE id = @id;

-- name: DeletePushSubscription :exec
DELETE FROM push_subscriptions WHERE id = @id;

-- name: TouchPushSubscription :exec
UPDATE push_subscriptions SET last_used_at = @now WHERE id = @id;
