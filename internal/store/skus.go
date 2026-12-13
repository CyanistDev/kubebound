package store

import (
	"context"
	"encoding/json"
	"time"
)

// SKU is a catalog item. Form is a template.Form, Settings holds clusters,
// TTL, approval and quotas (JSON).
type SKU struct {
	ID              string          `json:"id"`
	Name            string          `json:"name"`
	DisplayName     string          `json:"displayName"`
	Description     string          `json:"description"`
	TemplateID      string          `json:"templateId"`
	TemplateName    string          `json:"templateName"`
	TemplateVersion int             `json:"templateVersion"`
	Form            json.RawMessage `json:"form"`
	Settings        json.RawMessage `json:"settings"`
	Published       bool            `json:"published"`
	CreatedBy       string          `json:"createdBy"`
	CreatedAt       time.Time       `json:"createdAt"`
	UpdatedAt       time.Time       `json:"updatedAt"`
	Builtin         bool            `json:"builtin"`       // shipped with KubeBound: no edits, no delete
	CreatedByName   string          `json:"createdByName"` // display name or username; empty for a deleted user
	PublishedAt     *time.Time      `json:"publishedAt"`   // last time it was published; nil before 0.1.0 if unpublished
}

// SKUInput is what an admin edits.
type SKUInput struct {
	Name            string
	DisplayName     string
	Description     string
	TemplateID      string
	TemplateVersion int
	Form            json.RawMessage
	Settings        json.RawMessage
}

const skuSelect = `
	SELECT s.id, s.name, s.display_name, s.description, s.template_id, t.name, s.template_version,
	       s.form, s.settings, s.published, coalesce(s.created_by::text, ''), s.created_at, s.updated_at,
	       s.builtin, coalesce((SELECT coalesce(nullif(u.display_name, ''), u.username) FROM users u WHERE u.id = s.created_by), ''),
	       s.published_at
	FROM skus s JOIN templates t ON t.id = s.template_id`

func scanSKU(row Row) (SKU, error) {
	var s SKU
	err := row.Scan(&s.ID, &s.Name, &s.DisplayName, &s.Description, &s.TemplateID, &s.TemplateName, &s.TemplateVersion,
		&s.Form, &s.Settings, &s.Published, &s.CreatedBy, &s.CreatedAt, &s.UpdatedAt, &s.Builtin, &s.CreatedByName, &s.PublishedAt)
	return s, notFound(err)
}

// CreateSKU adds an unpublished SKU.
func (s *Store) CreateSKU(ctx context.Context, in SKUInput, createdBy string) (SKU, error) {
	var id string
	err := s.pool.QueryRow(ctx, `
		INSERT INTO skus (name, display_name, description, template_id, template_version, form, settings, created_by)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8) RETURNING id`,
		in.Name, in.DisplayName, in.Description, in.TemplateID, in.TemplateVersion, in.Form, in.Settings, nullID(createdBy),
	).Scan(&id)
	if err != nil {
		return SKU{}, conflict(err)
	}
	return s.GetSKU(ctx, id)
}

// UpdateSKU saves an admin's changes. Any change unpublishes the SKU so it
// must pass the publish checks again.
func (s *Store) UpdateSKU(ctx context.Context, id string, in SKUInput) (SKU, error) {
	tag, err := s.pool.Exec(ctx, `
		UPDATE skus SET display_name = $2, description = $3, template_version = $4, form = $5, settings = $6,
		                published = false, updated_at = now()
		WHERE id = $1`, id, in.DisplayName, in.Description, in.TemplateVersion, in.Form, in.Settings)
	if err != nil {
		return SKU{}, err
	}
	if tag.RowsAffected() == 0 {
		return SKU{}, ErrNotFound
	}
	return s.GetSKU(ctx, id)
}

// SetSKUPublished publishes or unpublishes a SKU.
func (s *Store) SetSKUPublished(ctx context.Context, id string, published bool) error {
	tag, err := s.pool.Exec(ctx, `
		UPDATE skus SET published = $2, updated_at = now(), published_at = CASE WHEN $2 THEN now() ELSE published_at END
		WHERE id = $1`, id, published)
	if err == nil && tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return err
}

// GetSKU loads one SKU.
func (s *Store) GetSKU(ctx context.Context, id string) (SKU, error) {
	return scanSKU(s.pool.QueryRow(ctx, skuSelect+` WHERE s.id = $1`, id))
}

// ListSKUs returns SKUs by display name; publishedOnly filters the catalog view.
func (s *Store) ListSKUs(ctx context.Context, publishedOnly bool) ([]SKU, error) {
	return queryList(ctx, s.pool, scanSKU, skuSelect+` WHERE s.published OR NOT $1 ORDER BY s.display_name`, publishedOnly)
}

// CountAppsOfSKU says how many apps (incl. retained ones) were deployed from a SKU.
func (s *Store) CountAppsOfSKU(ctx context.Context, skuID string) (int, error) {
	var n int
	err := s.pool.QueryRow(ctx, `SELECT count(*) FROM apps WHERE sku_id = $1`, skuID).Scan(&n)
	return n, err
}

// DeleteSKU removes a SKU and its grants (the caller checks that no apps use it).
func (s *Store) DeleteSKU(ctx context.Context, skuID string) error {
	return s.inTx(ctx, func(tx querier) error {
		if _, err := tx.Exec(ctx, `DELETE FROM grants WHERE object_type = 'sku' AND object_id = $1`, skuID); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `DELETE FROM skus WHERE id = $1`, skuID)
		return err
	})
}
