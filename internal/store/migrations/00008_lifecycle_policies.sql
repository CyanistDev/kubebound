-- app: 0.0.3
-- +goose Up

-- Admin lifecycle policies, e.g. "apps older than 30 days → disable".
-- scope: {"sku","template","cluster","owner","group"} (empty = all apps).
CREATE TABLE lifecycle_policies (
    id         uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    name       text NOT NULL UNIQUE,
    enabled    boolean NOT NULL DEFAULT false,
    scope      jsonb NOT NULL DEFAULT '{}',
    age_basis  text NOT NULL CHECK (age_basis IN ('created', 'updated', 'disabled')),
    age_days   integer NOT NULL CHECK (age_days BETWEEN 1 AND 3650),
    action     text NOT NULL CHECK (action IN ('disable', 'delete')),
    grace_days integer NOT NULL DEFAULT 0,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);

-- +goose Down
DROP TABLE lifecycle_policies;
