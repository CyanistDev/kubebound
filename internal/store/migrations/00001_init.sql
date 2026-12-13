-- app: 0.0.3
-- +goose Up

-- Users from every login source. Local users have a password hash.
CREATE TABLE users (
    id                 uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    username           text NOT NULL,
    display_name       text NOT NULL DEFAULT '',
    email              text NOT NULL DEFAULT '',
    source             text NOT NULL CHECK (source IN ('local', 'ldap', 'oidc')),
    password_hash      text,
    is_admin           boolean NOT NULL DEFAULT false,
    is_template_author boolean NOT NULL DEFAULT false,
    failed_logins      integer NOT NULL DEFAULT 0,
    locked_until       timestamptz,
    created_at         timestamptz NOT NULL DEFAULT now(),
    UNIQUE (source, username)
);

-- Group memberships, e.g. "local:ops", "ldap:GPU-Users" (synced at login for external users).
CREATE TABLE user_groups (
    user_id    uuid NOT NULL REFERENCES users ON DELETE CASCADE,
    group_name text NOT NULL,
    PRIMARY KEY (user_id, group_name)
);

-- Sessions: only a SHA-256 hash of the cookie value is stored.
CREATE TABLE sessions (
    id_hash      bytea PRIMARY KEY,
    user_id      uuid NOT NULL REFERENCES users ON DELETE CASCADE,
    created_at   timestamptz NOT NULL DEFAULT now(),
    last_seen_at timestamptz NOT NULL DEFAULT now(),
    expires_at   timestamptz NOT NULL
);
CREATE INDEX sessions_user_id ON sessions (user_id);

CREATE TABLE templates (
    id           uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    name         text NOT NULL UNIQUE,
    display_name text NOT NULL,
    description  text NOT NULL DEFAULT '',
    created_by   uuid REFERENCES users ON DELETE SET NULL,
    created_at   timestamptz NOT NULL DEFAULT now(),
    updated_at   timestamptz NOT NULL DEFAULT now()
);

-- Versions: published ones are immutable; at most one draft (published_at IS NULL) per template.
CREATE TABLE template_versions (
    template_id  uuid NOT NULL REFERENCES templates ON DELETE CASCADE,
    version      integer NOT NULL,
    spec         jsonb NOT NULL,
    published_at timestamptz,
    created_at   timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (template_id, version)
);
CREATE UNIQUE INDEX template_versions_one_draft ON template_versions (template_id) WHERE published_at IS NULL;

CREATE TABLE skus (
    id               uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    name             text NOT NULL UNIQUE,
    display_name     text NOT NULL,
    description      text NOT NULL DEFAULT '',
    template_id      uuid NOT NULL,
    template_version integer NOT NULL,
    form             jsonb NOT NULL DEFAULT '{"fields": []}',
    settings         jsonb NOT NULL DEFAULT '{}',
    published        boolean NOT NULL DEFAULT false,
    created_by       uuid REFERENCES users ON DELETE SET NULL,
    created_at       timestamptz NOT NULL DEFAULT now(),
    updated_at       timestamptz NOT NULL DEFAULT now(),
    FOREIGN KEY (template_id, template_version) REFERENCES template_versions (template_id, version)
);

-- Permission grants: subject (user id or group name) → object → level (internal/authz).
CREATE TABLE grants (
    object_type  text NOT NULL CHECK (object_type IN ('template', 'sku', 'app')),
    object_id    uuid NOT NULL,
    subject_kind text NOT NULL CHECK (subject_kind IN ('user', 'group')),
    subject_id   text NOT NULL,
    level        text NOT NULL,
    PRIMARY KEY (object_type, object_id, subject_kind, subject_id, level)
);

-- Append-only audit log. Never store secret values in detail.
CREATE TABLE audit_events (
    id        bigserial PRIMARY KEY,
    at        timestamptz NOT NULL DEFAULT now(),
    actor     text NOT NULL,
    ip        text NOT NULL DEFAULT '',
    action    text NOT NULL,
    object    text NOT NULL DEFAULT '',
    result    text NOT NULL,
    detail    text NOT NULL DEFAULT ''
);
CREATE INDEX audit_events_at ON audit_events (at);

-- Small admin settings, e.g. "charsets" (map name → characters) and "branding".
CREATE TABLE settings (
    key   text PRIMARY KEY,
    value jsonb NOT NULL
);

-- +goose Down
DROP TABLE settings, audit_events, grants, skus, template_versions, templates, sessions, user_groups, users;
