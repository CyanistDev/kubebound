-- app: 0.0.10
-- +goose Up

-- Local groups: created by admins, named "local:<name>". Members are rows in user_groups like
-- LDAP/OIDC groups; this table keeps the group itself (also while it has no members) and its description.
CREATE TABLE local_groups (
    name        TEXT PRIMARY KEY,
    description TEXT NOT NULL DEFAULT '',
    created_at  TIMESTAMP NOT NULL DEFAULT (strftime('%Y-%m-%d %H:%M:%f', 'now') || '000+00:00')
);
-- Local groups that already have members (set directly in the database before) become real groups.
INSERT INTO local_groups (name) SELECT DISTINCT group_name FROM user_groups WHERE group_name LIKE 'local:%';

-- +goose Down
DROP TABLE local_groups;
