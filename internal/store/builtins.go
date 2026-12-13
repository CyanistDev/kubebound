package store

import (
	"context"
	"encoding/json"
)

// BuiltinInput is one shipped template (version 1, published) with its one catalog item (published).
type BuiltinInput struct {
	Template    string
	DisplayName string
	Description string
	Tags        []string
	Spec        json.RawMessage
	Item        SKUInput
}

// CreateBuiltin adds a built-in template and its catalog item in one step. Both have no creator and no grants
// (not shared). It returns false, and changes nothing, when either name is already taken.
func (s *Store) CreateBuiltin(ctx context.Context, in BuiltinInput) (bool, error) {
	created := false
	err := s.inTx(ctx, func(tx querier) error {
		var taken int
		err := tx.QueryRow(ctx, `SELECT (SELECT count(*) FROM templates WHERE name = $1) + (SELECT count(*) FROM skus WHERE name = $2)`,
			in.Template, in.Item.Name).Scan(&taken)
		if err != nil || taken > 0 {
			return err
		}
		var id string
		err = tx.QueryRow(ctx, `
			INSERT INTO templates (name, display_name, description, tags, builtin) VALUES ($1, $2, $3, $4, true) RETURNING id`,
			in.Template, in.DisplayName, in.Description, in.Tags).Scan(&id)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO template_versions (template_id, version, spec, published_at) VALUES ($1, 1, $2, now())`,
			id, in.Spec); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO skus (name, display_name, description, template_id, template_version, form, settings, published, published_at, builtin)
			VALUES ($1, $2, $3, $4, 1, $5, $6, true, now(), true)`,
			in.Item.Name, in.Item.DisplayName, in.Item.Description, id, in.Item.Form, in.Item.Settings); err != nil {
			return err
		}
		created = true
		return nil
	})
	return created, err
}
