-- app: 0.0.3
-- +goose Up

-- Resource quotas. A rule sets maximum totals for the
-- apps a user owns: cpu, memory, storage, apps, or any extended resource such
-- as nvidia.com/gpu. Rules apply to one user (subject_id = user id), a group
-- (subject_id = group name, e.g. "oidc:devs") or everyone (kind "default",
-- subject_id = ''). limits: {"cpu": "4", "memory": "8Gi", "nvidia.com/gpu": "1"}.
CREATE TABLE quotas (
    subject_kind text NOT NULL CHECK (subject_kind IN ('default', 'user', 'group')),
    subject_id   text NOT NULL DEFAULT '',
    limits       jsonb NOT NULL DEFAULT '{}',
    note         text NOT NULL DEFAULT '',
    updated_at   timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (subject_kind, subject_id)
);

-- What one app needs (sum of its pods' resources and volume sizes), computed
-- from the rendered objects at deploy and upgrade. Same keys as quotas.limits.
ALTER TABLE apps ADD COLUMN footprint jsonb NOT NULL DEFAULT '{}';

-- +goose Down
ALTER TABLE apps DROP COLUMN footprint;
DROP TABLE quotas;
