-- Propietario: módulo catalog.

CREATE TABLE tax_classes (
  id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  public_id uuid NOT NULL DEFAULT gen_random_uuid() UNIQUE,
  code text NOT NULL UNIQUE,
  name text NOT NULL,
  is_active boolean NOT NULL DEFAULT true
);

-- Rige la tarifa con la fecha más reciente que ya empezó.
CREATE TABLE tax_rates (
  tax_class_id bigint NOT NULL REFERENCES tax_classes (id) ON DELETE RESTRICT,
  valid_from date NOT NULL,
  rate numeric(5, 4) NOT NULL,
  PRIMARY KEY (tax_class_id, valid_from),
  CONSTRAINT tax_rates_rate_check CHECK (rate >= 0 AND rate < 1)
);

CREATE TABLE categories (
  id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  public_id uuid NOT NULL DEFAULT gen_random_uuid() UNIQUE,
  name text NOT NULL,
  is_active boolean NOT NULL DEFAULT true,
  CONSTRAINT categories_name_check CHECK (btrim(name) <> '')
);

CREATE UNIQUE INDEX categories_name_uidx ON categories (lower(name));

CREATE TABLE brands (
  id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  public_id uuid NOT NULL DEFAULT gen_random_uuid() UNIQUE,
  name text NOT NULL,
  is_active boolean NOT NULL DEFAULT true,
  CONSTRAINT brands_name_check CHECK (btrim(name) <> '')
);

CREATE UNIQUE INDEX brands_name_uidx ON brands (lower(name));

CREATE TABLE products (
  id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  public_id uuid NOT NULL DEFAULT gen_random_uuid() UNIQUE,
  category_id bigint NOT NULL REFERENCES categories (id) ON DELETE RESTRICT,
  brand_id bigint REFERENCES brands (id) ON DELETE RESTRICT,
  tax_class_id bigint NOT NULL REFERENCES tax_classes (id) ON DELETE RESTRICT,
  name text NOT NULL,
  description text,
  requires_customer boolean NOT NULL DEFAULT false,
  is_published boolean NOT NULL DEFAULT false,
  is_active boolean NOT NULL DEFAULT true,
  created_at timestamptz NOT NULL DEFAULT now(),
  CONSTRAINT products_name_check CHECK (btrim(name) <> '')
);

-- Con dos fichas del mismo producto, sus existencias quedarían repartidas.
CREATE UNIQUE INDEX products_name_uidx ON products (brand_id, lower(name)) NULLS NOT DISTINCT;
CREATE INDEX products_published_idx ON products (category_id, name) WHERE is_published AND is_active;

CREATE TABLE product_variants (
  id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  public_id uuid NOT NULL DEFAULT gen_random_uuid() UNIQUE,
  product_id bigint NOT NULL REFERENCES products (id) ON DELETE RESTRICT,
  sku text NOT NULL UNIQUE,
  barcode text UNIQUE,
  -- Lo que la distingue dentro del producto: «128 GB azul». Vacío si es la única.
  name text NOT NULL,
  condition text NOT NULL DEFAULT 'new',
  -- unit: por IMEI. quantity: por cantidad. none: sin existencias, como una recarga.
  tracking text NOT NULL,
  warranty_days integer NOT NULL DEFAULT 0,
  is_active boolean NOT NULL DEFAULT true,
  UNIQUE (id, tracking),
  CONSTRAINT product_variants_sku_check CHECK (sku ~ '^[A-Z0-9][A-Z0-9._-]{0,39}$'),
  CONSTRAINT product_variants_barcode_check CHECK (barcode ~ '^[!-~]{4,64}$'),
  CONSTRAINT product_variants_condition_check CHECK (condition IN ('new', 'open_box')),
  CONSTRAINT product_variants_tracking_check CHECK (tracking IN ('unit', 'quantity', 'none')),
  CONSTRAINT product_variants_warranty_days_check CHECK (warranty_days >= 0),
  CONSTRAINT product_variants_open_box_check CHECK (condition = 'new' OR (tracking = 'unit' AND warranty_days = 0))
);

CREATE UNIQUE INDEX product_variants_name_uidx ON product_variants (product_id, condition, lower(name));

-- No se edita: un precio nuevo es otra fila. Rige la de inicio más reciente; una oferta vigente gana al
-- precio normal y, dentro de cada tipo, el de la sucursal gana al general.
CREATE TABLE variant_prices (
  id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  public_id uuid NOT NULL DEFAULT gen_random_uuid() UNIQUE,
  product_variant_id bigint NOT NULL REFERENCES product_variants (id) ON DELETE RESTRICT,
  -- Nulo: precio de todas las sucursales.
  branch_id bigint REFERENCES branches (id) ON DELETE RESTRICT,
  kind text NOT NULL,
  -- Nulo en una excepción de sucursal: vuelve al precio general.
  price_minor bigint,
  currency_code text NOT NULL DEFAULT 'USD',
  valid_from timestamptz NOT NULL,
  valid_until timestamptz,
  created_by_id bigint NOT NULL REFERENCES employees (id) ON DELETE RESTRICT,
  created_at timestamptz NOT NULL DEFAULT now(),
  CONSTRAINT variant_prices_start_key UNIQUE NULLS NOT DISTINCT (product_variant_id, branch_id, kind, valid_from),
  CONSTRAINT variant_prices_kind_check CHECK (kind IN ('regular', 'offer')),
  CONSTRAINT variant_prices_price_check CHECK (price_minor > 0),
  CONSTRAINT variant_prices_removal_check CHECK (price_minor IS NOT NULL OR (kind = 'regular' AND branch_id IS NOT NULL)),
  CONSTRAINT variant_prices_currency_check CHECK (currency_code = 'USD'),
  CONSTRAINT variant_prices_validity_check CHECK ((kind = 'offer') = (valid_until IS NOT NULL) AND valid_until > valid_from)
);

CREATE TABLE bundles (
  id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  public_id uuid NOT NULL DEFAULT gen_random_uuid() UNIQUE,
  name text NOT NULL,
  price_minor bigint NOT NULL,
  currency_code text NOT NULL DEFAULT 'USD',
  valid_from timestamptz NOT NULL,
  valid_until timestamptz,
  is_active boolean NOT NULL DEFAULT true,
  CONSTRAINT bundles_name_check CHECK (btrim(name) <> ''),
  CONSTRAINT bundles_price_check CHECK (price_minor > 0),
  CONSTRAINT bundles_currency_check CHECK (currency_code = 'USD'),
  CONSTRAINT bundles_validity_check CHECK (valid_until > valid_from)
);

CREATE TABLE bundle_items (
  bundle_id bigint NOT NULL REFERENCES bundles (id) ON DELETE RESTRICT,
  product_variant_id bigint NOT NULL REFERENCES product_variants (id) ON DELETE RESTRICT,
  quantity integer NOT NULL,
  PRIMARY KEY (bundle_id, product_variant_id),
  CONSTRAINT bundle_items_quantity_check CHECK (quantity > 0)
);
