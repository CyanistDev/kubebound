-- app: 0.0.3
-- +goose Up

-- Helm chart archives (.tgz), stored once and reused for every render:
-- fetched from a repository on first use, or uploaded by hand (repo 'uploaded').
-- Admins can delete them; a deleted fetched chart is downloaded again on next use.
CREATE TABLE helm_charts (
    id         uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    repo       text NOT NULL,             -- https://…, oci://… or 'uploaded'
    name       text NOT NULL,
    version    text NOT NULL,
    digest     text NOT NULL,             -- sha256 of the archive
    size       integer NOT NULL,
    archive    bytea NOT NULL,
    source     text NOT NULL CHECK (source IN ('fetched', 'uploaded')),
    created_by text NOT NULL DEFAULT '',
    created_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (repo, name, version)
);

-- +goose Down
DROP TABLE helm_charts;
