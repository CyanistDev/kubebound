package store

import (
	"context"
	"time"
)

// HelmChart is one stored chart archive (without the bytes).
type HelmChart struct {
	ID        string    `json:"id"`
	Repo      string    `json:"repo"`
	Name      string    `json:"name"`
	Version   string    `json:"version"`
	Digest    string    `json:"digest"`
	Size      int       `json:"size"`
	Source    string    `json:"source"` // fetched | uploaded
	CreatedBy string    `json:"createdBy"`
	CreatedAt time.Time `json:"createdAt"`
	UsedBy    []string  `json:"usedBy"` // templates (name vN) that reference it
}

// UploadedRepo is the repo value of hand-uploaded charts.
const UploadedRepo = "uploaded"

// HelmChartArchive returns the stored archive for repo/name/version.
func (s *Store) HelmChartArchive(ctx context.Context, repo, name, version string) ([]byte, error) {
	var data []byte
	err := s.pool.QueryRow(ctx, `SELECT archive FROM helm_charts WHERE repo = $1 AND name = $2 AND version = $3`,
		repo, name, version).Scan(&data)
	return data, notFound(err)
}

// SaveHelmChart stores an archive. A chart that is already stored is kept
// (first one wins), so the stored bytes never change under a version.
func (s *Store) SaveHelmChart(ctx context.Context, c HelmChart, archive []byte) (bool, error) {
	tag, err := s.pool.Exec(ctx, `
		INSERT INTO helm_charts (repo, name, version, digest, size, archive, source, created_by)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8) ON CONFLICT (repo, name, version) DO NOTHING`,
		c.Repo, c.Name, c.Version, c.Digest, len(archive), archive, c.Source, c.CreatedBy)
	return err == nil && tag.RowsAffected() == 1, err
}

// ListHelmCharts lists stored charts with the template versions using them.
func (s *Store) ListHelmCharts(ctx context.Context) ([]HelmChart, error) {
	usedBy := `coalesce(array_agg(DISTINCT t.name || ' v' || v.version) FILTER (WHERE v.version IS NOT NULL), '{}')`
	if s.lite != nil {
		usedBy = `json_group_array(DISTINCT t.name || ' v' || v.version) FILTER (WHERE v.version IS NOT NULL)`
	}
	return queryList(ctx, s.pool, func(r Row) (HelmChart, error) {
		var c HelmChart
		err := r.Scan(&c.ID, &c.Repo, &c.Name, &c.Version, &c.Digest, &c.Size, &c.Source, &c.CreatedBy, &c.CreatedAt, &c.UsedBy)
		return c, err
	}, `
		SELECT c.id, c.repo, c.name, c.version, c.digest, c.size, c.source, c.created_by, c.created_at, `+usedBy+`
		FROM helm_charts c
		LEFT JOIN template_versions v ON v.spec->>'engine' = 'helm'
		     AND v.spec->'helm'->>'repo' = c.repo AND v.spec->'helm'->>'chart' = c.name AND v.spec->'helm'->>'version' = c.version
		LEFT JOIN templates t ON t.id = v.template_id
		GROUP BY c.id ORDER BY c.repo, c.name, c.version`)
}

// DeleteHelmChart removes a stored chart.
func (s *Store) DeleteHelmChart(ctx context.Context, id string) error {
	_, err := s.pool.Exec(ctx, `DELETE FROM helm_charts WHERE id = $1`, id)
	return err
}
