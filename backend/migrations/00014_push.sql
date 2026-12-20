-- Web push: one row per browser subscription, plus a push switch per
-- notification kind next to the email one.

-- +goose Up
CREATE TABLE push_subscriptions (
    id          uuid        PRIMARY KEY,
    tenant_id   uuid        NOT NULL REFERENCES tenants (id) ON DELETE CASCADE,
    user_id     uuid        NOT NULL,
    endpoint    text        NOT NULL CHECK (endpoint LIKE 'https://%' AND length(endpoint) <= 2048),
    p256dh      text        NOT NULL CHECK (length(p256dh) BETWEEN 1 AND 255),
    auth        text        NOT NULL CHECK (length(auth) BETWEEN 1 AND 255),
    user_agent  text        CHECK (length(user_agent) <= 500),
    created_at  timestamptz NOT NULL,
    last_used_at timestamptz,
    FOREIGN KEY (tenant_id, user_id) REFERENCES users (tenant_id, id) ON DELETE CASCADE
);
CREATE UNIQUE INDEX push_subscriptions_endpoint_idx ON push_subscriptions (tenant_id, endpoint);
CREATE INDEX push_subscriptions_user_idx ON push_subscriptions (tenant_id, user_id);
SELECT ringi_tenant_rls('push_subscriptions');

ALTER TABLE notification_preferences ADD COLUMN push boolean NOT NULL DEFAULT true;

-- +goose Down
ALTER TABLE notification_preferences DROP COLUMN push;
DROP TABLE push_subscriptions;
