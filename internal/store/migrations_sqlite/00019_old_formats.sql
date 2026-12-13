-- app: 0.0.10
-- +goose Up

-- Old data forms are rewritten once, so the code reads only the current ones:
-- lifecycle policy scope "sku" (before 0.0.10) becomes "catalogItem";
-- a template's single "manifests" text (before 0.0.8) becomes one file "manifests.yaml".
UPDATE lifecycle_policies
   SET scope = json_set(json_remove(scope, '$.sku'), '$.catalogItem', json_extract(scope, '$.sku'))
 WHERE json_type(scope, '$.sku') IS NOT NULL AND coalesce(json_extract(scope, '$.catalogItem'), '') = '';
UPDATE lifecycle_policies SET scope = json_remove(scope, '$.sku') WHERE json_type(scope, '$.sku') IS NOT NULL;

UPDATE template_versions
   SET spec = json_set(json_remove(spec, '$.manifests'), '$.files',
              json_array(json_object('name', 'manifests.yaml', 'content', json_extract(spec, '$.manifests'))))
 WHERE json_extract(spec, '$.engine') = 'manifests'
   AND coalesce(CASE WHEN json_type(spec, '$.files') = 'array' THEN json_array_length(spec, '$.files') END, 0) = 0
   AND coalesce(json_extract(spec, '$.manifests'), '') <> '';
UPDATE template_versions SET spec = json_remove(spec, '$.manifests') WHERE json_type(spec, '$.manifests') IS NOT NULL;

-- +goose Down
-- 0.0.9 read only "sku" in a policy scope; templates as files are read by every release since 0.0.8.
UPDATE lifecycle_policies
   SET scope = json_set(json_remove(scope, '$.catalogItem'), '$.sku', json_extract(scope, '$.catalogItem'))
 WHERE json_type(scope, '$.catalogItem') IS NOT NULL;
