-- app: 0.0.10
-- +goose Up

-- The role "sku-creator" is now called "catalog-creator" (catalog items were called SKUs before 0.0.10).
ALTER TABLE role_bindings DROP CONSTRAINT role_bindings_role_check;
UPDATE role_bindings SET role = 'catalog-creator' WHERE role = 'sku-creator';
ALTER TABLE role_bindings ADD CONSTRAINT role_bindings_role_check
    CHECK (role IN ('admin', 'template-creator', 'catalog-creator', 'api-user'));

-- +goose Down
ALTER TABLE role_bindings DROP CONSTRAINT role_bindings_role_check;
UPDATE role_bindings SET role = 'sku-creator' WHERE role = 'catalog-creator';
ALTER TABLE role_bindings ADD CONSTRAINT role_bindings_role_check
    CHECK (role IN ('admin', 'template-creator', 'sku-creator', 'api-user'));
