-- app: 0.0.5
-- +goose Up

-- API keys (same as migrations/00014_api_keys.sql). SQLite cannot change a
-- CHECK constraint, so role_bindings is rebuilt with the new role "api-user".
CREATE TABLE api_keys (
    id           TEXT PRIMARY KEY DEFAULT (lower(hex(randomblob(4)) || '-' || hex(randomblob(2)) || '-4' || substr(hex(randomblob(2)), 2) || '-' || substr('89ab', 1 + (abs(random()) % 4), 1) || substr(hex(randomblob(2)), 2) || '-' || hex(randomblob(6)))),
    user_id      TEXT NOT NULL REFERENCES users ON DELETE CASCADE,
    name         TEXT NOT NULL,
    prefix       TEXT NOT NULL,
    key_hash     BLOB NOT NULL UNIQUE,
    read_only    BOOLEAN NOT NULL DEFAULT 0,
    expires_at   TIMESTAMP,
    last_used_at TIMESTAMP,
    created_at   TIMESTAMP NOT NULL DEFAULT (strftime('%Y-%m-%d %H:%M:%f', 'now') || '000+00:00'),
    UNIQUE (user_id, name)
);

CREATE TABLE role_bindings_new (
    role         TEXT NOT NULL CHECK (role IN ('admin', 'template-creator', 'sku-creator', 'api-user')),
    subject_kind TEXT NOT NULL CHECK (subject_kind IN ('user', 'group')),
    subject_id   TEXT NOT NULL,
    created_at   TIMESTAMP NOT NULL DEFAULT (strftime('%Y-%m-%d %H:%M:%f', 'now') || '000+00:00'),
    PRIMARY KEY (role, subject_kind, subject_id)
);
INSERT INTO role_bindings_new SELECT role, subject_kind, subject_id, created_at FROM role_bindings;
DROP TABLE role_bindings;
ALTER TABLE role_bindings_new RENAME TO role_bindings;

-- +goose Down
DROP TABLE api_keys;
DELETE FROM role_bindings WHERE role = 'api-user';
