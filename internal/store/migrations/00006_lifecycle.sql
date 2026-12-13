-- app: 0.0.3
-- +goose Up

-- App lifecycle: expiry (per-SKU TTL), pin (never expires), disable/enable.
ALTER TABLE apps
    ADD COLUMN expires_at      timestamptz,                    -- NULL = no expiry
    ADD COLUMN pinned          boolean NOT NULL DEFAULT false, -- admin: never expires, skipped by policies
    ADD COLUMN disabled_at     timestamptz,                    -- set while Disabled
    ADD COLUMN paused_replicas jsonb NOT NULL DEFAULT '{}';    -- "Kind/name" -> replicas before disable

-- +goose Down
ALTER TABLE apps DROP COLUMN expires_at, DROP COLUMN pinned, DROP COLUMN disabled_at, DROP COLUMN paused_replicas;
