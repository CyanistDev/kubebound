-- app: 0.0.5
-- +goose Up

-- Bundled SQLite database (KUBEBOUND_DB_TYPE=bundled): the same tables as the
-- PostgreSQL migrations 00001-00013 in one file. Later migrations keep the same
-- numbers in both folders (migrations/ for PostgreSQL, migrations_sqlite/ here).
--
-- Type mapping: uuid -> TEXT (random v4 by default), timestamptz -> TIMESTAMP
-- stored as text "YYYY-MM-DD HH:MM:SS.ffffff+00:00" (UTC, sorts correctly),
-- jsonb and text[] -> TEXT holding JSON, bytea -> BLOB, boolean -> 0/1.

CREATE TABLE users (
    id            TEXT PRIMARY KEY DEFAULT (lower(hex(randomblob(4)) || '-' || hex(randomblob(2)) || '-4' || substr(hex(randomblob(2)), 2) || '-' || substr('89ab', 1 + (abs(random()) % 4), 1) || substr(hex(randomblob(2)), 2) || '-' || hex(randomblob(6)))),
    username      TEXT NOT NULL,
    display_name  TEXT NOT NULL DEFAULT '',
    email         TEXT NOT NULL DEFAULT '',
    source        TEXT NOT NULL CHECK (source IN ('local', 'ldap', 'oidc')),
    password_hash TEXT,
    is_admin      BOOLEAN NOT NULL DEFAULT 0,
    failed_logins INTEGER NOT NULL DEFAULT 0,
    locked_until  TIMESTAMP,
    created_at    TIMESTAMP NOT NULL DEFAULT (strftime('%Y-%m-%d %H:%M:%f', 'now') || '000+00:00'),
    disabled      BOOLEAN NOT NULL DEFAULT 0,
    last_login_at TIMESTAMP
);
CREATE UNIQUE INDEX users_local_username ON users (username) WHERE source = 'local';
CREATE UNIQUE INDEX users_external_email ON users (lower(email)) WHERE source <> 'local' AND email <> '';

CREATE TABLE user_groups (
    user_id    TEXT NOT NULL REFERENCES users ON DELETE CASCADE,
    group_name TEXT NOT NULL,
    PRIMARY KEY (user_id, group_name)
);

CREATE TABLE sessions (
    id_hash      BLOB PRIMARY KEY,
    user_id      TEXT NOT NULL REFERENCES users ON DELETE CASCADE,
    created_at   TIMESTAMP NOT NULL DEFAULT (strftime('%Y-%m-%d %H:%M:%f', 'now') || '000+00:00'),
    last_seen_at TIMESTAMP NOT NULL DEFAULT (strftime('%Y-%m-%d %H:%M:%f', 'now') || '000+00:00'),
    expires_at   TIMESTAMP NOT NULL
);
CREATE INDEX sessions_user_id ON sessions (user_id);

CREATE TABLE templates (
    id           TEXT PRIMARY KEY DEFAULT (lower(hex(randomblob(4)) || '-' || hex(randomblob(2)) || '-4' || substr(hex(randomblob(2)), 2) || '-' || substr('89ab', 1 + (abs(random()) % 4), 1) || substr(hex(randomblob(2)), 2) || '-' || hex(randomblob(6)))),
    name         TEXT NOT NULL UNIQUE,
    display_name TEXT NOT NULL,
    description  TEXT NOT NULL DEFAULT '',
    created_by   TEXT REFERENCES users ON DELETE SET NULL,
    created_at   TIMESTAMP NOT NULL DEFAULT (strftime('%Y-%m-%d %H:%M:%f', 'now') || '000+00:00'),
    updated_at   TIMESTAMP NOT NULL DEFAULT (strftime('%Y-%m-%d %H:%M:%f', 'now') || '000+00:00'),
    tags         TEXT NOT NULL DEFAULT '[]'
);

CREATE TABLE template_versions (
    template_id  TEXT NOT NULL REFERENCES templates ON DELETE CASCADE,
    version      INTEGER NOT NULL,
    spec         TEXT NOT NULL,
    published_at TIMESTAMP,
    created_at   TIMESTAMP NOT NULL DEFAULT (strftime('%Y-%m-%d %H:%M:%f', 'now') || '000+00:00'),
    PRIMARY KEY (template_id, version)
);
CREATE UNIQUE INDEX template_versions_one_draft ON template_versions (template_id) WHERE published_at IS NULL;

CREATE TABLE skus (
    id               TEXT PRIMARY KEY DEFAULT (lower(hex(randomblob(4)) || '-' || hex(randomblob(2)) || '-4' || substr(hex(randomblob(2)), 2) || '-' || substr('89ab', 1 + (abs(random()) % 4), 1) || substr(hex(randomblob(2)), 2) || '-' || hex(randomblob(6)))),
    name             TEXT NOT NULL UNIQUE,
    display_name     TEXT NOT NULL,
    description      TEXT NOT NULL DEFAULT '',
    template_id      TEXT NOT NULL,
    template_version INTEGER NOT NULL,
    form             TEXT NOT NULL DEFAULT '{"fields": []}',
    settings         TEXT NOT NULL DEFAULT '{}',
    published        BOOLEAN NOT NULL DEFAULT 0,
    created_by       TEXT REFERENCES users ON DELETE SET NULL,
    created_at       TIMESTAMP NOT NULL DEFAULT (strftime('%Y-%m-%d %H:%M:%f', 'now') || '000+00:00'),
    updated_at       TIMESTAMP NOT NULL DEFAULT (strftime('%Y-%m-%d %H:%M:%f', 'now') || '000+00:00'),
    FOREIGN KEY (template_id, template_version) REFERENCES template_versions (template_id, version)
);

CREATE TABLE grants (
    object_type  TEXT NOT NULL CHECK (object_type IN ('template', 'sku', 'app')),
    object_id    TEXT NOT NULL,
    subject_kind TEXT NOT NULL CHECK (subject_kind IN ('user', 'group')),
    subject_id   TEXT NOT NULL,
    level        TEXT NOT NULL,
    PRIMARY KEY (object_type, object_id, subject_kind, subject_id, level)
);

CREATE TABLE audit_events (
    id     INTEGER PRIMARY KEY AUTOINCREMENT,
    at     TIMESTAMP NOT NULL DEFAULT (strftime('%Y-%m-%d %H:%M:%f', 'now') || '000+00:00'),
    actor  TEXT NOT NULL,
    ip     TEXT NOT NULL DEFAULT '',
    action TEXT NOT NULL,
    object TEXT NOT NULL DEFAULT '',
    result TEXT NOT NULL,
    detail TEXT NOT NULL DEFAULT ''
);
CREATE INDEX audit_events_at ON audit_events (at);

CREATE TABLE settings (
    key   TEXT PRIMARY KEY,
    value TEXT NOT NULL
);

CREATE TABLE clusters (
    name           TEXT PRIMARY KEY,
    display_name   TEXT NOT NULL DEFAULT '',
    api_url        TEXT NOT NULL,
    ca_bundle      TEXT NOT NULL DEFAULT '',
    token_enc      TEXT NOT NULL DEFAULT '',
    created_at     TIMESTAMP NOT NULL DEFAULT (strftime('%Y-%m-%d %H:%M:%f', 'now') || '000+00:00'),
    client_cert    TEXT NOT NULL DEFAULT '',
    client_key_enc TEXT NOT NULL DEFAULT ''
);

CREATE TABLE apps (
    id                TEXT PRIMARY KEY DEFAULT (lower(hex(randomblob(4)) || '-' || hex(randomblob(2)) || '-4' || substr(hex(randomblob(2)), 2) || '-' || substr('89ab', 1 + (abs(random()) % 4), 1) || substr(hex(randomblob(2)), 2) || '-' || hex(randomblob(6)))),
    name              TEXT NOT NULL,
    sku_id            TEXT NOT NULL REFERENCES skus,
    template_version  INTEGER NOT NULL,
    cluster           TEXT NOT NULL,
    namespace         TEXT NOT NULL,
    created_namespace BOOLEAN NOT NULL DEFAULT 0,
    owner_id          TEXT NOT NULL REFERENCES users,
    answers           TEXT NOT NULL DEFAULT '{}',
    randoms_enc       TEXT NOT NULL DEFAULT '',
    outputs_enc       TEXT NOT NULL DEFAULT '',
    inventory         TEXT NOT NULL DEFAULT '[]',
    state             TEXT NOT NULL,
    message           TEXT NOT NULL DEFAULT '',
    created_at        TIMESTAMP NOT NULL DEFAULT (strftime('%Y-%m-%d %H:%M:%f', 'now') || '000+00:00'),
    updated_at        TIMESTAMP NOT NULL DEFAULT (strftime('%Y-%m-%d %H:%M:%f', 'now') || '000+00:00'),
    expires_at        TIMESTAMP,
    pinned            BOOLEAN NOT NULL DEFAULT 0,
    disabled_at       TIMESTAMP,
    paused_replicas   TEXT NOT NULL DEFAULT '{}',
    footprint         TEXT NOT NULL DEFAULT '{}',
    decided_by        TEXT NOT NULL DEFAULT '',
    decision_comment  TEXT NOT NULL DEFAULT '',
    decided_at        TIMESTAMP
);
CREATE INDEX apps_owner ON apps (owner_id);
CREATE UNIQUE INDEX apps_cluster_namespace ON apps (cluster, namespace) WHERE namespace <> '';

CREATE TABLE role_bindings (
    role         TEXT NOT NULL CHECK (role IN ('admin', 'template-creator', 'sku-creator')),
    subject_kind TEXT NOT NULL CHECK (subject_kind IN ('user', 'group')),
    subject_id   TEXT NOT NULL,
    created_at   TIMESTAMP NOT NULL DEFAULT (strftime('%Y-%m-%d %H:%M:%f', 'now') || '000+00:00'),
    PRIMARY KEY (role, subject_kind, subject_id)
);

CREATE TABLE quotas (
    subject_kind TEXT NOT NULL CHECK (subject_kind IN ('default', 'user', 'group')),
    subject_id   TEXT NOT NULL DEFAULT '',
    limits       TEXT NOT NULL DEFAULT '{}',
    note         TEXT NOT NULL DEFAULT '',
    updated_at   TIMESTAMP NOT NULL DEFAULT (strftime('%Y-%m-%d %H:%M:%f', 'now') || '000+00:00'),
    PRIMARY KEY (subject_kind, subject_id)
);

CREATE TABLE lifecycle_policies (
    id         TEXT PRIMARY KEY DEFAULT (lower(hex(randomblob(4)) || '-' || hex(randomblob(2)) || '-4' || substr(hex(randomblob(2)), 2) || '-' || substr('89ab', 1 + (abs(random()) % 4), 1) || substr(hex(randomblob(2)), 2) || '-' || hex(randomblob(6)))),
    name       TEXT NOT NULL UNIQUE,
    enabled    BOOLEAN NOT NULL DEFAULT 0,
    scope      TEXT NOT NULL DEFAULT '{}',
    age_basis  TEXT NOT NULL CHECK (age_basis IN ('created', 'updated', 'disabled')),
    age_days   INTEGER NOT NULL CHECK (age_days BETWEEN 1 AND 3650),
    action     TEXT NOT NULL CHECK (action IN ('disable', 'delete')),
    grace_days INTEGER NOT NULL DEFAULT 0,
    created_at TIMESTAMP NOT NULL DEFAULT (strftime('%Y-%m-%d %H:%M:%f', 'now') || '000+00:00'),
    updated_at TIMESTAMP NOT NULL DEFAULT (strftime('%Y-%m-%d %H:%M:%f', 'now') || '000+00:00')
);

CREATE TABLE login_failures (
    ip       TEXT NOT NULL,
    username TEXT NOT NULL,
    at       TIMESTAMP NOT NULL DEFAULT (strftime('%Y-%m-%d %H:%M:%f', 'now') || '000+00:00')
);
CREATE INDEX login_failures_ip_at ON login_failures (ip, at);

CREATE TABLE helm_charts (
    id         TEXT PRIMARY KEY DEFAULT (lower(hex(randomblob(4)) || '-' || hex(randomblob(2)) || '-4' || substr(hex(randomblob(2)), 2) || '-' || substr('89ab', 1 + (abs(random()) % 4), 1) || substr(hex(randomblob(2)), 2) || '-' || hex(randomblob(6)))),
    repo       TEXT NOT NULL,
    name       TEXT NOT NULL,
    version    TEXT NOT NULL,
    digest     TEXT NOT NULL,
    size       INTEGER NOT NULL,
    archive    BLOB NOT NULL,
    source     TEXT NOT NULL CHECK (source IN ('fetched', 'uploaded')),
    created_by TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMP NOT NULL DEFAULT (strftime('%Y-%m-%d %H:%M:%f', 'now') || '000+00:00'),
    UNIQUE (repo, name, version)
);

-- +goose Down
DROP TABLE helm_charts;
DROP TABLE login_failures;
DROP TABLE lifecycle_policies;
DROP TABLE quotas;
DROP TABLE role_bindings;
DROP TABLE apps;
DROP TABLE clusters;
DROP TABLE settings;
DROP TABLE audit_events;
DROP TABLE grants;
DROP TABLE skus;
DROP TABLE template_versions;
DROP TABLE templates;
DROP TABLE sessions;
DROP TABLE user_groups;
DROP TABLE users;
