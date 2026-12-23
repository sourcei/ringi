-- +goose Up
-- The organisation's default colour palette for the web app. People can pick
-- another one on their own device; this is what everyone sees by default.
ALTER TABLE tenants
    ADD COLUMN palette text NOT NULL DEFAULT 'slate' CHECK (palette IN ('slate', 'paper'));

-- +goose Down
ALTER TABLE tenants DROP COLUMN palette;
