-- app: 0.0.10
-- +goose Up

-- The template built-in sku.name (before 0.0.10) is now catalogItem.name. Saved templates (files, Helm values) and
-- catalog-item outputs are rewritten once. Only sku.name after a space, {{ or ( is a placeholder name.
UPDATE template_versions
   SET spec = replace(replace(replace(spec, ' sku.name', ' catalogItem.name'), '{{sku.name', '{{catalogItem.name'), '(sku.name', '(catalogItem.name')
 WHERE spec LIKE '%sku.name%';
UPDATE skus
   SET form = replace(replace(replace(form, ' sku.name', ' catalogItem.name'), '{{sku.name', '{{catalogItem.name'), '(sku.name', '(catalogItem.name')
 WHERE form LIKE '%sku.name%';

-- +goose Down
UPDATE template_versions
   SET spec = replace(replace(replace(spec, ' catalogItem.name', ' sku.name'), '{{catalogItem.name', '{{sku.name'), '(catalogItem.name', '(sku.name')
 WHERE spec LIKE '%catalogItem.name%';
UPDATE skus
   SET form = replace(replace(replace(form, ' catalogItem.name', ' sku.name'), '{{catalogItem.name', '{{sku.name'), '(catalogItem.name', '(sku.name')
 WHERE form LIKE '%catalogItem.name%';
