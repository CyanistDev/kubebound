-- app: 0.0.3
-- +goose Up

-- Extra clusters added by admins. The cluster KubeBound runs in ("local") is
-- not stored here; it comes from the mounted service account.
CREATE TABLE clusters (
    name         text PRIMARY KEY,
    display_name text NOT NULL DEFAULT '',
    api_url      text NOT NULL,
    ca_bundle    text NOT NULL DEFAULT '',
    token_enc    text NOT NULL, -- encrypted bearer token (internal/crypto)
    created_at   timestamptz NOT NULL DEFAULT now()
);

-- One deployed SKU. Random values and outputs are encrypted because they may hold secrets.
CREATE TABLE apps (
    id                uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    name              text NOT NULL,
    sku_id            uuid NOT NULL REFERENCES skus,
    template_version  integer NOT NULL,
    cluster           text NOT NULL,
    namespace         text NOT NULL,
    created_namespace boolean NOT NULL DEFAULT false,
    owner_id          uuid NOT NULL REFERENCES users,
    answers           jsonb NOT NULL DEFAULT '{}',
    randoms_enc       text NOT NULL DEFAULT '',
    outputs_enc       text NOT NULL DEFAULT '',
    inventory         jsonb NOT NULL DEFAULT '[]', -- [{apiVersion, kind, namespace, name}]
    state             text NOT NULL,
    message           text NOT NULL DEFAULT '',
    created_at        timestamptz NOT NULL DEFAULT now(),
    updated_at        timestamptz NOT NULL DEFAULT now(),
    UNIQUE (cluster, namespace)
);
CREATE INDEX apps_owner ON apps (owner_id);

-- +goose Down
DROP TABLE apps, clusters;
