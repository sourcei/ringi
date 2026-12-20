-- River job queue schema, migration version 3 (River v0.51.2), generated with:
--   go tool -modfile=tools/go.mod river migrate-get --version 3 --up|--down
-- One goose migration per River version, so each runs in its own transaction
-- as River requires. River tables are platform tables (no tenant_id, no RLS).
-- On River upgrades, add new files for
-- new versions; never edit these.

-- +goose Up
-- +goose StatementBegin
-- River main migration 003 [up]
ALTER TABLE river_job ALTER COLUMN tags SET DEFAULT '{}';
UPDATE river_job SET tags = '{}' WHERE tags IS NULL;
ALTER TABLE river_job ALTER COLUMN tags SET NOT NULL;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
-- River main migration 003 [down]
ALTER TABLE river_job
    ALTER COLUMN tags DROP NOT NULL,
    ALTER COLUMN tags DROP DEFAULT;
-- +goose StatementEnd
