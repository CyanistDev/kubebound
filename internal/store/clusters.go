package store

import (
	"context"
	"time"
)

// Cluster is an admin-added cluster. TokenEnc and ClientKeyEnc are encrypted (internal/crypto).
type Cluster struct {
	Name         string    `json:"name"`
	DisplayName  string    `json:"displayName"`
	APIURL       string    `json:"apiUrl"`
	CABundle     string    `json:"caBundle"`
	TokenEnc     string    `json:"-"`
	ClientCert   string    `json:"-"`
	ClientKeyEnc string    `json:"-"`
	CreatedAt    time.Time `json:"createdAt"`
}

const clusterColumns = `name, display_name, api_url, ca_bundle, token_enc, client_cert, client_key_enc, created_at`

func scanCluster(row Row) (Cluster, error) {
	var c Cluster
	err := row.Scan(&c.Name, &c.DisplayName, &c.APIURL, &c.CABundle, &c.TokenEnc, &c.ClientCert, &c.ClientKeyEnc, &c.CreatedAt)
	return c, err
}

// ListClusters returns stored clusters by name.
func (s *Store) ListClusters(ctx context.Context) ([]Cluster, error) {
	return queryList(ctx, s.pool, scanCluster, `SELECT `+clusterColumns+` FROM clusters ORDER BY name`)
}

// GetCluster loads one stored cluster.
func (s *Store) GetCluster(ctx context.Context, name string) (Cluster, error) {
	c, err := scanCluster(s.pool.QueryRow(ctx, `SELECT `+clusterColumns+` FROM clusters WHERE name = $1`, name))
	return c, notFound(err)
}

// SaveCluster creates or replaces a stored cluster.
func (s *Store) SaveCluster(ctx context.Context, c Cluster) error {
	_, err := s.pool.Exec(ctx, `
		INSERT INTO clusters (name, display_name, api_url, ca_bundle, token_enc, client_cert, client_key_enc)
		VALUES ($1, $2, $3, $4, $5, $6, $7)
		ON CONFLICT (name) DO UPDATE SET display_name = excluded.display_name, api_url = excluded.api_url,
		    ca_bundle = excluded.ca_bundle, token_enc = excluded.token_enc,
		    client_cert = excluded.client_cert, client_key_enc = excluded.client_key_enc`,
		c.Name, c.DisplayName, c.APIURL, c.CABundle, c.TokenEnc, c.ClientCert, c.ClientKeyEnc)
	return err
}

// DeleteCluster removes a stored cluster.
func (s *Store) DeleteCluster(ctx context.Context, name string) error {
	_, err := s.pool.Exec(ctx, `DELETE FROM clusters WHERE name = $1`, name)
	return err
}

// CountAppsOnCluster says how many apps (incl. retained ones) still live on a cluster.
func (s *Store) CountAppsOnCluster(ctx context.Context, name string) (int, error) {
	var n int
	err := s.pool.QueryRow(ctx, `SELECT count(*) FROM apps WHERE cluster = $1`, name).Scan(&n)
	return n, err
}
