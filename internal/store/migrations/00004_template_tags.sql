-- app: 0.0.3
-- +goose Up

-- Free tags for grouping and filtering templates (e.g. "gpu", "database").
ALTER TABLE templates ADD COLUMN tags text[] NOT NULL DEFAULT '{}';

-- +goose Down
ALTER TABLE templates DROP COLUMN tags;
