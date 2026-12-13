-- app: 0.0.10
-- +goose Up

-- The role "sku-creator" is now called "catalog-creator" (catalog items were called SKUs before 0.0.10).
-- SQLite cannot change a CHECK constraint: the table is copied.
CREATE TABLE role_bindings_new (
    role         TEXT NOT NULL CHECK (role IN ('admin', 'template-creator', 'catalog-creator', 'api-user')),
    subject_kind TEXT NOT NULL CHECK (subject_kind IN ('user', 'group')),
    subject_id   TEXT NOT NULL,
    created_at   TIMESTAMP NOT NULL DEFAULT (strftime('%Y-%m-%d %H:%M:%f', 'now') || '000+00:00'),
    PRIMARY KEY (role, subject_kind, subject_id)
);
INSERT INTO role_bindings_new
    SELECT CASE role WHEN 'sku-creator' THEN 'catalog-creator' ELSE role END, subject_kind, subject_id, created_at FROM role_bindings;
DROP TABLE role_bindings;
ALTER TABLE role_bindings_new RENAME TO role_bindings;

-- +goose Down
CREATE TABLE role_bindings_new (
    role         TEXT NOT NULL CHECK (role IN ('admin', 'template-creator', 'sku-creator', 'api-user')),
    subject_kind TEXT NOT NULL CHECK (subject_kind IN ('user', 'group')),
    subject_id   TEXT NOT NULL,
    created_at   TIMESTAMP NOT NULL DEFAULT (strftime('%Y-%m-%d %H:%M:%f', 'now') || '000+00:00'),
    PRIMARY KEY (role, subject_kind, subject_id)
);
INSERT INTO role_bindings_new
    SELECT CASE role WHEN 'catalog-creator' THEN 'sku-creator' ELSE role END, subject_kind, subject_id, created_at FROM role_bindings;
DROP TABLE role_bindings;
ALTER TABLE role_bindings_new RENAME TO role_bindings;
