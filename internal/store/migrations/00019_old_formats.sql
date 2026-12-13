-- app: 0.0.10
-- +goose Up

-- Old data forms are rewritten once, so the code reads only the current ones:
-- lifecycle policy scope "sku" (before 0.0.10) becomes "catalogItem";
-- a template's single "manifests" text (before 0.0.8) becomes one file "manifests.yaml".
UPDATE lifecycle_policies
   SET scope = (scope - 'sku') || jsonb_build_object('catalogItem', scope->>'sku')
 WHERE scope ? 'sku' AND coalesce(scope->>'catalogItem', '') = '';
UPDATE lifecycle_policies SET scope = scope - 'sku' WHERE scope ? 'sku';

UPDATE template_versions
   SET spec = (spec - 'manifests') || jsonb_build_object('files',
              jsonb_build_array(jsonb_build_object('name', 'manifests.yaml', 'content', spec->>'manifests')))
 WHERE spec->>'engine' = 'manifests'
   AND coalesce(jsonb_array_length(CASE WHEN jsonb_typeof(spec->'files') = 'array' THEN spec->'files' END), 0) = 0
   AND coalesce(spec->>'manifests', '') <> '';
UPDATE template_versions SET spec = spec - 'manifests' WHERE spec ? 'manifests';

-- +goose Down
-- 0.0.9 read only "sku" in a policy scope; templates as files are read by every release since 0.0.8.
UPDATE lifecycle_policies
   SET scope = (scope - 'catalogItem') || jsonb_build_object('sku', scope->>'catalogItem')
 WHERE scope ? 'catalogItem';
