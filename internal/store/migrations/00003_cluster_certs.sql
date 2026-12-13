-- app: 0.0.3
-- +goose Up

-- Clusters can authenticate with a bearer token or a client certificate
-- (e.g. an imported RKE2/kubeadm admin kubeconfig). The key is encrypted.
ALTER TABLE clusters
    ALTER COLUMN token_enc SET DEFAULT '',
    ADD COLUMN client_cert    text NOT NULL DEFAULT '',
    ADD COLUMN client_key_enc text NOT NULL DEFAULT '';

-- +goose Down
ALTER TABLE clusters DROP COLUMN client_cert, DROP COLUMN client_key_enc;
