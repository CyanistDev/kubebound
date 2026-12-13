-- app: 0.0.5
-- +goose Up

-- API keys: a key acts as its user (never more), optionally
-- read-only. Only a SHA-256 hash of the key is stored; the prefix is shown in
-- the UI so users can tell keys apart. New role "api-user" may create keys.
CREATE TABLE api_keys (
    id           uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id      uuid NOT NULL REFERENCES users ON DELETE CASCADE,
    name         text NOT NULL,
    prefix       text NOT NULL,
    key_hash     bytea NOT NULL UNIQUE,
    read_only    boolean NOT NULL DEFAULT false,
    expires_at   timestamptz,
    last_used_at timestamptz,
    created_at   timestamptz NOT NULL DEFAULT now(),
    UNIQUE (user_id, name)
);

ALTER TABLE role_bindings DROP CONSTRAINT role_bindings_role_check;
ALTER TABLE role_bindings ADD CONSTRAINT role_bindings_role_check
    CHECK (role IN ('admin', 'template-creator', 'sku-creator', 'api-user'));

-- +goose Down
ALTER TABLE role_bindings DROP CONSTRAINT role_bindings_role_check;
DELETE FROM role_bindings WHERE role = 'api-user';
ALTER TABLE role_bindings ADD CONSTRAINT role_bindings_role_check
    CHECK (role IN ('admin', 'template-creator', 'sku-creator'));
DROP TABLE api_keys;
