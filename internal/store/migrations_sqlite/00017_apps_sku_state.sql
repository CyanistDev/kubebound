-- app: 0.0.10
-- +goose Up

-- The catalog counts each item's apps by state on every visit: an index on both columns answers that from the
-- index alone. It also serves every lookup by sku_id, so it replaces apps_sku.
CREATE INDEX apps_sku_state ON apps (sku_id, state);
DROP INDEX apps_sku;

-- +goose Down
CREATE INDEX apps_sku ON apps (sku_id);
DROP INDEX apps_sku_state;
