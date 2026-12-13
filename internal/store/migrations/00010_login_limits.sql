-- app: 0.0.3
-- +goose Up

-- Failed logins per client address (local and LDAP), for login limits:
-- 5 per username + address, 20 per address, within 15 minutes.
-- Replaces the old per-account lockout (users.failed_logins/locked_until, now unused),
-- which let anyone lock out any account, including the admin.
CREATE TABLE login_failures (
    ip       text NOT NULL,
    username text NOT NULL,
    at       timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX login_failures_ip_at ON login_failures (ip, at);

-- +goose Down
DROP TABLE login_failures;
