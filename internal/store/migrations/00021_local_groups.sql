-- app: 0.0.10
-- +goose Up

-- Local groups: created by admins, named "local:<name>". Members are rows in user_groups like
-- LDAP/OIDC groups; this table keeps the group itself (also while it has no members) and its description.
CREATE TABLE local_groups (
    name        text PRIMARY KEY,
    description text NOT NULL DEFAULT '',
    created_at  timestamptz NOT NULL DEFAULT now()
);
-- Local groups that already have members (set directly in the database before) become real groups.
INSERT INTO local_groups (name) SELECT DISTINCT group_name FROM user_groups WHERE group_name LIKE 'local:%';

-- +goose Down
DROP TABLE local_groups;
