-- +goose Up
-- Holidays can repeat every year and apply only to some regions; branches
-- say which region they are in.
ALTER TABLE branches ADD COLUMN region text CHECK (region IS NULL OR length(region) BETWEEN 1 AND 100);
ALTER TABLE holidays
    ADD COLUMN recurring boolean NOT NULL DEFAULT false,
    ADD COLUMN regions text[] NOT NULL DEFAULT '{}' CHECK (cardinality(regions) <= 50),
    ADD COLUMN updated_at timestamptz;
UPDATE holidays SET updated_at = created_at;
ALTER TABLE holidays ALTER COLUMN updated_at SET NOT NULL;
CREATE INDEX holidays_recurring ON holidays (calendar_id) WHERE recurring;

-- +goose Down
DROP INDEX holidays_recurring;
ALTER TABLE holidays DROP COLUMN updated_at, DROP COLUMN regions, DROP COLUMN recurring;
ALTER TABLE branches DROP COLUMN region;
