-- Drop index "product_variants_product_idx" from table: "product_variants"
DROP INDEX "product_variants_product_idx";
-- Create index "product_variants_name_uidx" to table: "product_variants"
CREATE UNIQUE INDEX "product_variants_name_uidx" ON "product_variants" ("product_id", "condition", (lower(name)));
-- Create index "products_name_uidx" to table: "products"
CREATE UNIQUE INDEX "products_name_uidx" ON "products" ("brand_id", (lower(name))) NULLS NOT DISTINCT;
-- A mano: registrar y corregir productos, categorías y marcas, y el puesto inicial que puede hacerlo.
INSERT INTO "permissions" ("code") VALUES ('catalog.edit');
INSERT INTO "role_permissions" ("role_id", "permission_code") SELECT "id", 'catalog.edit' FROM "roles" WHERE "code" = 'cashier';
