-- app: 0.0.10
-- +goose Up

-- The template built-in sku.name (before 0.0.10) is now catalogItem.name. Saved templates (files, Helm values) and
-- catalog-item outputs are rewritten once. Only sku.name after a space, {{ or ( is a placeholder name.
UPDATE template_versions
   SET spec = replace(replace(replace(spec::text, ' sku.name', ' catalogItem.name'), '{{sku.name', '{{catalogItem.name'), '(sku.name', '(catalogItem.name')::jsonb
 WHERE spec::text LIKE '%sku.name%';
UPDATE skus
   SET form = replace(replace(replace(form::text, ' sku.name', ' catalogItem.name'), '{{sku.name', '{{catalogItem.name'), '(sku.name', '(catalogItem.name')::jsonb
 WHERE form::text LIKE '%sku.name%';

-- +goose Down
UPDATE template_versions
   SET spec = replace(replace(replace(spec::text, ' catalogItem.name', ' sku.name'), '{{catalogItem.name', '{{sku.name'), '(catalogItem.name', '(sku.name')::jsonb
 WHERE spec::text LIKE '%catalogItem.name%';
UPDATE skus
   SET form = replace(replace(replace(form::text, ' catalogItem.name', ' sku.name'), '{{catalogItem.name', '{{sku.name'), '(catalogItem.name', '(sku.name')::jsonb
 WHERE form::text LIKE '%catalogItem.name%';
