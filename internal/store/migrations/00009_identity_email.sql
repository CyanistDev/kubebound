-- app: 0.0.3
-- +goose Up

-- External users (LDAP, OIDC) are identified by e-mail: one KubeBound account
-- per address, whichever of the two the user logs in with. Local users keep
-- their unique username and are never merged with external ones.
UPDATE users SET email = lower(trim(email)) WHERE source <> 'local';
ALTER TABLE users DROP CONSTRAINT users_source_username_key;
CREATE UNIQUE INDEX users_local_username ON users (username) WHERE source = 'local';
CREATE UNIQUE INDEX users_external_email ON users (lower(email)) WHERE source <> 'local' AND email <> '';

-- +goose Down
DROP INDEX users_external_email;
DROP INDEX users_local_username;
ALTER TABLE users ADD CONSTRAINT users_source_username_key UNIQUE (source, username);
