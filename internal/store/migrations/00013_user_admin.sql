-- app: 0.0.4
-- +goose Up

-- Admin user management: disabled users cannot log in (sessions are dropped);
-- last login is shown in Users & roles.
ALTER TABLE users
    ADD COLUMN disabled      boolean NOT NULL DEFAULT false,
    ADD COLUMN last_login_at timestamptz;

-- +goose Down
ALTER TABLE users DROP COLUMN disabled, DROP COLUMN last_login_at;
