-- app: 0.0.8-1
-- +goose Up

-- Indexes for frequent lookups (no data change):
-- role_bindings by subject: every request loads the caller's roles;
-- audit_events by actor and action: audit filters and their drop-down lists;
-- apps by SKU: usage counts and the "used by" lists.
CREATE INDEX role_bindings_subject ON role_bindings (subject_kind, subject_id);
CREATE INDEX audit_events_actor ON audit_events (actor);
CREATE INDEX audit_events_action ON audit_events (action);
CREATE INDEX apps_sku ON apps (sku_id);

-- +goose Down
DROP INDEX apps_sku;
DROP INDEX audit_events_action;
DROP INDEX audit_events_actor;
DROP INDEX role_bindings_subject;
