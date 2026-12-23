-- name: ListCategories :many
SELECT public_id, name, is_active FROM categories ORDER BY lower(name), id;

-- name: InsertCategory :one
INSERT INTO categories (name) VALUES ($1)
RETURNING public_id, name, is_active;

-- name: UpdateCategory :one
UPDATE categories
SET name = coalesce(sqlc.narg(name), name), is_active = coalesce(sqlc.narg(is_active), is_active)
WHERE public_id = sqlc.arg(public_id)
RETURNING public_id, name, is_active;

-- name: FindCategory :one
SELECT id, is_active FROM categories WHERE public_id = $1;

-- name: ListBrands :many
SELECT public_id, name, is_active FROM brands ORDER BY lower(name), id;

-- name: InsertBrand :one
INSERT INTO brands (name) VALUES ($1)
RETURNING public_id, name, is_active;

-- name: UpdateBrand :one
UPDATE brands
SET name = coalesce(sqlc.narg(name), name), is_active = coalesce(sqlc.narg(is_active), is_active)
WHERE public_id = sqlc.arg(public_id)
RETURNING public_id, name, is_active;

-- name: FindBrand :one
SELECT id, is_active FROM brands WHERE public_id = $1;

-- name: ListTaxClasses :many
SELECT public_id, name, is_active FROM tax_classes ORDER BY id;

-- name: FindTaxClass :one
SELECT id, is_active FROM tax_classes WHERE public_id = $1;

-- Cada palabra debe estar en el nombre, la marca, la categoría o una presentación, con o sin tildes. Sin identificador,
-- todos desde el que sigue a after.
-- shortcut: buscar recorre todo el catálogo; con decenas de miles de productos, un índice pg_trgm.
-- name: ListProducts :many
SELECT p.id, p.public_id, p.name, c.public_id AS category_id, b.public_id AS brand_id, t.public_id AS tax_class_id,
  p.requires_customer, p.is_active
FROM products p
JOIN categories c ON c.id = p.category_id
JOIN tax_classes t ON t.id = p.tax_class_id
LEFT JOIN brands b ON b.id = p.brand_id
WHERE p.public_id = coalesce(sqlc.narg(public_id), p.public_id)
  AND NOT EXISTS (
    SELECT FROM unnest(sqlc.arg(words)::text[]) AS word
    WHERE strpos(
      translate(lower(concat_ws(' ', p.name, b.name, c.name, (
        SELECT string_agg(concat_ws(' ', v.name, v.sku, v.barcode), ' ') FROM product_variants v WHERE v.product_id = p.id
      ))), 'áéíóúü', 'aeiouu'),
      translate(lower(word), 'áéíóúü', 'aeiouu')
    ) = 0
  )
  AND (sqlc.narg(after)::uuid IS NULL
    OR (lower(p.name), p.id) > (SELECT lower(a.name), a.id FROM products a WHERE a.public_id = sqlc.narg(after)))
ORDER BY lower(p.name), p.id
LIMIT sqlc.arg(row_limit);

-- name: ListVariants :many
SELECT * FROM product_variants
WHERE product_id = ANY (sqlc.arg(product_ids)::bigint[])
ORDER BY product_id, id;

-- name: InsertProduct :one
INSERT INTO products (category_id, brand_id, tax_class_id, name, requires_customer)
VALUES ($1, $2, $3, $4, $5)
RETURNING id, public_id;

-- name: FindProduct :one
SELECT id FROM products WHERE public_id = $1;

-- NO KEY: con FOR UPDATE esperaría cada alta que menciona la fila, como una existencia.
-- name: LockProduct :one
SELECT id, category_id, brand_id, tax_class_id, name, requires_customer, is_active
FROM products
WHERE public_id = $1
FOR NO KEY UPDATE;

-- name: UpdateProduct :exec
UPDATE products
SET category_id = $2, brand_id = $3, tax_class_id = $4, name = $5, requires_customer = $6, is_active = $7
WHERE id = $1;

-- Dos altas a la vez no calculan el mismo SKU. La siguiente sentencia ya ve el de quien tenía el turno.
-- name: LockSKUs :exec
SELECT pg_advisory_xact_lock(hashtext('product_variants.sku'));

-- name: InsertVariant :one
INSERT INTO product_variants (product_id, sku, barcode, name, condition, tracking, warranty_days)
SELECT sqlc.arg(product_id), 'T' || (coalesce(max(substring(sku FROM '^T([0-9]{1,9})$')::integer), 0) + 1),
  sqlc.narg(barcode), sqlc.arg(name), sqlc.arg(condition), sqlc.arg(tracking), sqlc.arg(warranty_days)
FROM product_variants
RETURNING *;

-- NO KEY, como el producto.
-- name: LockVariant :one
SELECT * FROM product_variants WHERE public_id = $1 FOR NO KEY UPDATE;

-- name: UpdateVariant :one
UPDATE product_variants
SET barcode = $2, name = $3, condition = $4, tracking = $5, warranty_days = $6, is_active = $7
WHERE id = $1
RETURNING *;
