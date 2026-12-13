-- app: 0.1.0
-- +goose Up

-- Who made each template version and when a catalog item was last published (list columns).
-- No foreign key on created_by: a deleted user simply shows as "—" (same in the SQLite schema, whose DROP COLUMN
-- cannot remove a foreign-key column).
ALTER TABLE template_versions ADD COLUMN created_by uuid;
ALTER TABLE skus ADD COLUMN published_at timestamptz;
UPDATE skus SET published_at = updated_at WHERE published;
-- Built-in templates and catalog items (Web app, PostgreSQL, Redis): cannot be edited or deleted.
ALTER TABLE templates ADD COLUMN builtin boolean NOT NULL DEFAULT false;
ALTER TABLE skus ADD COLUMN builtin boolean NOT NULL DEFAULT false;

-- +goose Down
ALTER TABLE skus DROP COLUMN builtin;
ALTER TABLE templates DROP COLUMN builtin;
ALTER TABLE skus DROP COLUMN published_at;
ALTER TABLE template_versions DROP COLUMN created_by;
