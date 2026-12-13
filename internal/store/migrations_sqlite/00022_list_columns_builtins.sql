-- app: 0.1.0
-- +goose Up

-- Who made each template version and when a catalog item was last published (list columns).
-- No foreign key on created_by: a deleted user simply shows as "—" (same in the SQLite schema, whose DROP COLUMN
-- cannot remove a foreign-key column).
ALTER TABLE template_versions ADD COLUMN created_by TEXT;
ALTER TABLE skus ADD COLUMN published_at TIMESTAMP;
UPDATE skus SET published_at = updated_at WHERE published;
-- Built-in templates and catalog items (Web app, PostgreSQL, Redis): cannot be edited or deleted.
ALTER TABLE templates ADD COLUMN builtin BOOLEAN NOT NULL DEFAULT 0;
ALTER TABLE skus ADD COLUMN builtin BOOLEAN NOT NULL DEFAULT 0;

-- +goose Down
ALTER TABLE skus DROP COLUMN builtin;
ALTER TABLE templates DROP COLUMN builtin;
ALTER TABLE skus DROP COLUMN published_at;
ALTER TABLE template_versions DROP COLUMN created_by;
