-- app: 0.0.4
-- +goose Up

-- Approval: a request waits in state PendingApproval without a
-- namespace (nothing rendered yet), so the namespace must be unique only once set.
ALTER TABLE apps DROP CONSTRAINT apps_cluster_namespace_key;
CREATE UNIQUE INDEX apps_cluster_namespace ON apps (cluster, namespace) WHERE namespace <> '';
ALTER TABLE apps
    ADD COLUMN decided_by       text NOT NULL DEFAULT '', -- approver's username
    ADD COLUMN decision_comment text NOT NULL DEFAULT '',
    ADD COLUMN decided_at       timestamptz;

-- +goose Down
ALTER TABLE apps DROP COLUMN decided_by, DROP COLUMN decision_comment, DROP COLUMN decided_at;
DROP INDEX apps_cluster_namespace;
ALTER TABLE apps ADD CONSTRAINT apps_cluster_namespace_key UNIQUE (cluster, namespace);
