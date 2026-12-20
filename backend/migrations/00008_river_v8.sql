-- River job queue schema, migration version 8 (River v0.51.2), generated with:
--   go tool -modfile=tools/go.mod river migrate-get --version 8 --up|--down
-- One goose migration per River version, so each runs in its own transaction
-- as River requires. River tables are platform tables (no tenant_id, no RLS).
-- On River upgrades, add new files for
-- new versions; never edit these.

-- +goose Up
-- +goose StatementBegin
-- River main migration 008 [up]
-- No-op. Postgres sequences already prevent automatically generated job IDs
-- from being reused.
SELECT 1;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
-- River main migration 008 [down]
-- No-op. Postgres sequences already prevent automatically generated job IDs
-- from being reused.
SELECT 1;
-- +goose StatementEnd
