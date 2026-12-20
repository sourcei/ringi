-- +goose Up
-- Platform admins invite organisations from the web app: invitations can be
-- revoked, record who made them, and the app role may create them.
ALTER TABLE organisation_invites
    ADD COLUMN revoked_at timestamptz,
    ADD COLUMN created_by uuid;
GRANT INSERT ON organisation_invites TO ringi_app;
CREATE INDEX organisation_invites_created ON organisation_invites (created_at DESC, id DESC);

-- +goose Down
DROP INDEX organisation_invites_created;
REVOKE INSERT ON organisation_invites FROM ringi_app;
ALTER TABLE organisation_invites DROP COLUMN created_by, DROP COLUMN revoked_at;
