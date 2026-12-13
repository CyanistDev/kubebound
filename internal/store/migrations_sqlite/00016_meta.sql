-- app: 0.0.10
-- +goose Up

-- Facts about the database itself: last_app_version = the KubeBound version that
-- last started on this database.
CREATE TABLE kubebound_meta (
    key   TEXT PRIMARY KEY,
    value TEXT NOT NULL
);

-- +goose Down
DROP TABLE kubebound_meta;
