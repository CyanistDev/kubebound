-- app: 0.0.3
-- +goose Up

-- Platform roles, assigned to a user (user id) or a group (e.g. "oidc:platform").
-- Users without any role are regular users. users.is_admin (bootstrap admin)
-- still counts as admin.
CREATE TABLE role_bindings (
    role         text NOT NULL CHECK (role IN ('admin', 'template-creator', 'sku-creator')),
    subject_kind text NOT NULL CHECK (subject_kind IN ('user', 'group')),
    subject_id   text NOT NULL,
    created_at   timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (role, subject_kind, subject_id)
);

-- Old per-user flag, replaced by role_bindings.
INSERT INTO role_bindings (role, subject_kind, subject_id)
    SELECT 'template-creator', 'user', id::text FROM users WHERE is_template_author;
ALTER TABLE users DROP COLUMN is_template_author;

-- +goose Down
ALTER TABLE users ADD COLUMN is_template_author boolean NOT NULL DEFAULT false;
DROP TABLE role_bindings;
