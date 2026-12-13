package store

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
)

// Template is one row of the template list.
type Template struct {
	ID               string    `json:"id"`
	Name             string    `json:"name"`
	DisplayName      string    `json:"displayName"`
	Description      string    `json:"description"`
	Tags             []string  `json:"tags"`
	CreatedBy        string    `json:"createdBy"`
	CreatedAt        time.Time `json:"createdAt"`
	UpdatedAt        time.Time `json:"updatedAt"`
	PublishedVersion int       `json:"publishedVersion"` // 0 = never published
	DraftVersion     int       `json:"draftVersion"`     // 0 = no draft
	Builtin          bool      `json:"builtin"`          // shipped with KubeBound: no edits, no delete
	// List columns: who made the newest version and when, when the newest published one was
	// published. VersionBy is empty for versions made before 0.1.0 or by a deleted user.
	VersionBy   string     `json:"versionBy"`
	VersionAt   time.Time  `json:"versionAt"`
	PublishedAt *time.Time `json:"publishedAt"`
}

// TemplateVersion is one stored version; Spec is a template.Template as JSON.
type TemplateVersion struct {
	TemplateID  string          `json:"templateId"`
	Version     int             `json:"version"`
	Spec        json.RawMessage `json:"spec"`
	PublishedAt *time.Time      `json:"publishedAt"`
	CreatedAt   time.Time       `json:"createdAt"`
}

const templateSelect = `
	SELECT t.id, t.name, t.display_name, t.description, t.tags, coalesce(t.created_by::text, ''), t.created_at, t.updated_at,
	       coalesce((SELECT max(version) FROM template_versions v WHERE v.template_id = t.id AND v.published_at IS NOT NULL), 0),
	       coalesce((SELECT version FROM template_versions v WHERE v.template_id = t.id AND v.published_at IS NULL), 0),
	       t.builtin,
	       coalesce((SELECT coalesce(nullif(u.display_name, ''), u.username) FROM template_versions v
	                 LEFT JOIN users u ON u.id = v.created_by WHERE v.template_id = t.id ORDER BY v.version DESC LIMIT 1), ''),
	       (SELECT max(v.created_at) FROM template_versions v WHERE v.template_id = t.id),
	       (SELECT max(v.published_at) FROM template_versions v WHERE v.template_id = t.id)
	FROM templates t`

func scanTemplate(row Row) (Template, error) {
	var t Template
	err := row.Scan(&t.ID, &t.Name, &t.DisplayName, &t.Description, &t.Tags, &t.CreatedBy, &t.CreatedAt, &t.UpdatedAt,
		&t.PublishedVersion, &t.DraftVersion, &t.Builtin, &t.VersionBy, &t.VersionAt, &t.PublishedAt)
	return t, notFound(err)
}

// CreateTemplate adds a template with version 1 as a draft.
func (s *Store) CreateTemplate(ctx context.Context, name, displayName, description string, tags []string, createdBy string, spec json.RawMessage) (Template, error) {
	var id string
	err := s.inTx(ctx, func(tx querier) error {
		err := tx.QueryRow(ctx, `
			INSERT INTO templates (name, display_name, description, tags, created_by) VALUES ($1, $2, $3, $4, $5) RETURNING id`,
			name, displayName, description, tags, nullID(createdBy)).Scan(&id)
		if err != nil {
			return conflict(err)
		}
		_, err = tx.Exec(ctx, `INSERT INTO template_versions (template_id, version, spec, created_by) VALUES ($1, 1, $2, $3)`,
			id, spec, nullID(createdBy))
		return err
	})
	if err != nil {
		return Template{}, err
	}
	return s.GetTemplate(ctx, id)
}

// ListTemplates returns all templates by name.
func (s *Store) ListTemplates(ctx context.Context) ([]Template, error) {
	return queryList(ctx, s.pool, scanTemplate, templateSelect+` ORDER BY t.name`)
}

// GetTemplate loads one template.
func (s *Store) GetTemplate(ctx context.Context, id string) (Template, error) {
	return scanTemplate(s.pool.QueryRow(ctx, templateSelect+` WHERE t.id = $1`, id))
}

// UpdateTemplateInfo changes display name, description and tags.
func (s *Store) UpdateTemplateInfo(ctx context.Context, id, displayName, description string, tags []string) error {
	tag, err := s.pool.Exec(ctx, `UPDATE templates SET display_name = $2, description = $3, tags = $4, updated_at = now() WHERE id = $1`,
		id, displayName, description, tags)
	if err == nil && tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return err
}

// ListTemplateVersions returns all versions, newest first.
func (s *Store) ListTemplateVersions(ctx context.Context, templateID string) ([]TemplateVersion, error) {
	return queryList(ctx, s.pool, func(r Row) (TemplateVersion, error) {
		var v TemplateVersion
		err := r.Scan(&v.TemplateID, &v.Version, &v.Spec, &v.PublishedAt, &v.CreatedAt)
		return v, err
	}, `
		SELECT template_id, version, spec, published_at, created_at FROM template_versions
		WHERE template_id = $1 ORDER BY version DESC`, templateID)
}

// GetTemplateVersion loads one version.
func (s *Store) GetTemplateVersion(ctx context.Context, templateID string, version int) (TemplateVersion, error) {
	var v TemplateVersion
	err := s.pool.QueryRow(ctx, `
		SELECT template_id, version, spec, published_at, created_at FROM template_versions
		WHERE template_id = $1 AND version = $2`, templateID, version,
	).Scan(&v.TemplateID, &v.Version, &v.Spec, &v.PublishedAt, &v.CreatedAt)
	return v, notFound(err)
}

// SaveDraft stores spec as the template's draft (creating a new draft
// version after the newest one if there is none, made by userID) and returns its number.
func (s *Store) SaveDraft(ctx context.Context, templateID string, spec json.RawMessage, userID string) (int, error) {
	var version int
	err := s.inTx(ctx, func(tx querier) error {
		err := tx.QueryRow(ctx, `
			UPDATE template_versions SET spec = $2 WHERE template_id = $1 AND published_at IS NULL
			RETURNING version`, templateID, spec).Scan(&version)
		if err == nil {
			return touchTemplate(ctx, tx, templateID)
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		err = tx.QueryRow(ctx, `
			INSERT INTO template_versions (template_id, version, spec, created_by)
			SELECT $1, coalesce(max(version), 0) + 1, $2, $3 FROM template_versions WHERE template_id = $1
			RETURNING version`, templateID, spec, nullID(userID)).Scan(&version)
		if err != nil {
			return err
		}
		return touchTemplate(ctx, tx, templateID)
	})
	return version, err
}

// PublishDraft makes the draft an immutable published version.
func (s *Store) PublishDraft(ctx context.Context, templateID string) (int, error) {
	var version int
	err := s.pool.QueryRow(ctx, `
		UPDATE template_versions SET published_at = now()
		WHERE template_id = $1 AND published_at IS NULL RETURNING version`, templateID).Scan(&version)
	return version, notFound(err)
}

func touchTemplate(ctx context.Context, tx querier, id string) error {
	_, err := tx.Exec(ctx, `UPDATE templates SET updated_at = now() WHERE id = $1`, id)
	return err
}

// SKUUsage is one SKU of a template with the number of apps deployed from it.
type SKUUsage struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Apps int    `json:"apps"`
}

// TemplateUsage lists the SKUs built on a template and their app counts.
func (s *Store) TemplateUsage(ctx context.Context, templateID string) ([]SKUUsage, error) {
	return queryList(ctx, s.pool, func(r Row) (SKUUsage, error) {
		var u SKUUsage
		err := r.Scan(&u.ID, &u.Name, &u.Apps)
		return u, err
	}, `
		SELECT s.id, s.name, (SELECT count(*) FROM apps a WHERE a.sku_id = s.id)
		FROM skus s WHERE s.template_id = $1 ORDER BY s.name`, templateID)
}

// DeleteTemplate removes a template with its versions, its SKUs and their
// grants. The caller makes sure no apps use those SKUs (the apps table also
// refuses it through its foreign key).
func (s *Store) DeleteTemplate(ctx context.Context, templateID string) error {
	return s.inTx(ctx, func(tx querier) error {
		statements := []string{
			`DELETE FROM grants WHERE object_type = 'sku' AND object_id IN (SELECT id FROM skus WHERE template_id = $1)`,
			`DELETE FROM grants WHERE object_type = 'template' AND object_id = $1`,
			`DELETE FROM skus WHERE template_id = $1`,
			`DELETE FROM templates WHERE id = $1`,
		}
		for _, q := range statements {
			if _, err := tx.Exec(ctx, q, templateID); err != nil {
				return err
			}
		}
		return nil
	})
}
