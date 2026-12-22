-- Propietario: módulo sales.

CREATE TABLE sales (
  id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  public_id uuid NOT NULL DEFAULT gen_random_uuid() UNIQUE,
  branch_id bigint NOT NULL REFERENCES branches (id) ON DELETE RESTRICT,
  cash_shift_id bigint NOT NULL,
  device_id bigint NOT NULL REFERENCES devices (id) ON DELETE RESTRICT,
  sold_by_id bigint NOT NULL REFERENCES employees (id) ON DELETE RESTRICT,
  -- Nulo: consumidor final.
  customer_id bigint REFERENCES customers (id) ON DELETE RESTRICT,
  status text NOT NULL DEFAULT 'pending',
  -- La operación que la confirmó.
  operation_record_id bigint UNIQUE REFERENCES operations (id) ON DELETE RESTRICT,
  receipt_number text UNIQUE,
  currency_code text NOT NULL DEFAULT 'USD',
  net_minor bigint NOT NULL,
  tax_minor bigint NOT NULL,
  total_minor bigint NOT NULL,
  is_offline boolean NOT NULL DEFAULT false,
  occurred_at timestamptz NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now(),
  UNIQUE (branch_id, id),
  FOREIGN KEY (branch_id, cash_shift_id) REFERENCES cash_shifts (branch_id, id) ON DELETE RESTRICT,
  CONSTRAINT sales_public_id_v4_check CHECK (uuid_extract_version(public_id) IS NOT DISTINCT FROM 4),
  CONSTRAINT sales_status_check CHECK (status IN ('pending', 'confirmed', 'cancelled')),
  CONSTRAINT sales_confirmed_check CHECK (
    (status = 'confirmed') = (operation_record_id IS NOT NULL) AND (status = 'confirmed') = (receipt_number IS NOT NULL)
  ),
  CONSTRAINT sales_receipt_number_check CHECK (receipt_number ~ '^[A-Z][A-Z0-9]{0,5}-[0-9]{6,}$'),
  CONSTRAINT sales_currency_check CHECK (currency_code = 'USD'),
  CONSTRAINT sales_totals_check CHECK (total_minor > 0 AND net_minor >= 0 AND tax_minor >= 0 AND net_minor + tax_minor = total_minor)
);

CREATE INDEX sales_branch_history_idx ON sales (branch_id, occurred_at DESC, id DESC);
CREATE INDEX sales_shift_idx ON sales (branch_id, cash_shift_id);
CREATE INDEX sales_seller_history_idx ON sales (sold_by_id, occurred_at DESC, id DESC);
CREATE INDEX sales_customer_idx ON sales (customer_id, occurred_at DESC) WHERE customer_id IS NOT NULL;
CREATE INDEX sales_pending_idx ON sales (branch_id, occurred_at) WHERE status = 'pending';

CREATE TABLE sale_lines (
  sale_id bigint NOT NULL REFERENCES sales (id) ON DELETE RESTRICT,
  line_no integer NOT NULL,
  product_variant_id bigint NOT NULL,
  tracking text NOT NULL,
  -- Nulo con IMEI presente: venta sin conexión de un equipo que el inventario no reconoce. Ver inventory_discrepancies.
  inventory_unit_id bigint,
  imei text,
  stock_reservation_id bigint UNIQUE REFERENCES stock_reservations (id) ON DELETE RESTRICT,
  bundle_id bigint REFERENCES bundles (id) ON DELETE RESTRICT,
  variant_price_id bigint REFERENCES variant_prices (id) ON DELETE RESTRICT,
  -- Copias de lo pactado: el recibo no cambia si después cambia el catálogo.
  description text NOT NULL,
  warranty_days integer NOT NULL,
  tax_rate numeric(5, 4) NOT NULL,
  quantity integer NOT NULL,
  unit_price_minor bigint NOT NULL,
  net_minor bigint NOT NULL,
  tax_minor bigint NOT NULL,
  total_minor bigint NOT NULL,
  returned_quantity integer NOT NULL DEFAULT 0,
  note text,
  PRIMARY KEY (sale_id, line_no),
  FOREIGN KEY (product_variant_id, tracking) REFERENCES product_variants (id, tracking) ON DELETE RESTRICT,
  FOREIGN KEY (inventory_unit_id, product_variant_id) REFERENCES inventory_units (id, product_variant_id) ON DELETE RESTRICT,
  CONSTRAINT sale_lines_line_no_check CHECK (line_no > 0),
  CONSTRAINT sale_lines_imei_check CHECK ((tracking = 'unit') = (imei IS NOT NULL) AND (inventory_unit_id IS NULL OR tracking = 'unit')),
  CONSTRAINT sale_lines_imei_format_check CHECK (imei ~ '^[0-9]{15}$'),
  CONSTRAINT sale_lines_quantity_check CHECK (quantity > 0 AND (tracking <> 'unit' OR quantity = 1)),
  CONSTRAINT sale_lines_returned_quantity_check CHECK (returned_quantity BETWEEN 0 AND quantity),
  CONSTRAINT sale_lines_warranty_days_check CHECK (warranty_days >= 0),
  CONSTRAINT sale_lines_tax_rate_check CHECK (tax_rate >= 0 AND tax_rate < 1),
  CONSTRAINT sale_lines_totals_check CHECK (total_minor > 0 AND net_minor >= 0 AND tax_minor >= 0 AND net_minor + tax_minor = total_minor),
  -- Sin rebajas a mano: solo un combo reparte un total distinto.
  CONSTRAINT sale_lines_no_discount_check CHECK (unit_price_minor > 0 AND (bundle_id IS NOT NULL OR total_minor = unit_price_minor * quantity))
);

CREATE INDEX sale_lines_variant_sales_idx ON sale_lines (product_variant_id, sale_id);
CREATE INDEX sale_lines_imei_idx ON sale_lines (imei) WHERE imei IS NOT NULL;

-- Aparte de la línea para que el coste no salga con la venta.
CREATE TABLE sale_line_costs (
  sale_id bigint NOT NULL,
  line_no integer NOT NULL,
  unit_cost numeric(14, 4) NOT NULL,
  PRIMARY KEY (sale_id, line_no),
  FOREIGN KEY (sale_id, line_no) REFERENCES sale_lines (sale_id, line_no) ON DELETE RESTRICT,
  CONSTRAINT sale_line_costs_unit_cost_check CHECK (unit_cost >= 0)
);

CREATE TABLE return_reasons (
  id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  public_id uuid NOT NULL DEFAULT gen_random_uuid() UNIQUE,
  code text NOT NULL UNIQUE,
  name text NOT NULL,
  is_active boolean NOT NULL DEFAULT true
);

-- La venta original no se toca. La devolución es de su misma sucursal.
CREATE TABLE sale_returns (
  id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  public_id uuid NOT NULL DEFAULT gen_random_uuid() UNIQUE,
  branch_id bigint NOT NULL REFERENCES branches (id) ON DELETE RESTRICT,
  sale_id bigint NOT NULL,
  cash_shift_id bigint NOT NULL,
  device_id bigint REFERENCES devices (id) ON DELETE RESTRICT,
  operation_record_id bigint NOT NULL UNIQUE REFERENCES operations (id) ON DELETE RESTRICT,
  return_reason_id bigint NOT NULL REFERENCES return_reasons (id) ON DELETE RESTRICT,
  requested_by_id bigint NOT NULL REFERENCES employees (id) ON DELETE RESTRICT,
  approved_by_id bigint NOT NULL REFERENCES employees (id) ON DELETE RESTRICT,
  net_minor bigint NOT NULL,
  tax_minor bigint NOT NULL,
  total_minor bigint NOT NULL,
  note text,
  occurred_at timestamptz NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now(),
  UNIQUE (id, sale_id),
  FOREIGN KEY (branch_id, sale_id) REFERENCES sales (branch_id, id) ON DELETE RESTRICT,
  FOREIGN KEY (branch_id, cash_shift_id) REFERENCES cash_shifts (branch_id, id) ON DELETE RESTRICT,
  CONSTRAINT sale_returns_totals_check CHECK (total_minor > 0 AND net_minor >= 0 AND tax_minor >= 0 AND net_minor + tax_minor = total_minor)
);

CREATE INDEX sale_returns_sale_idx ON sale_returns (branch_id, sale_id);
CREATE INDEX sale_returns_shift_idx ON sale_returns (branch_id, cash_shift_id);

CREATE TABLE sale_return_lines (
  sale_return_id bigint NOT NULL,
  sale_id bigint NOT NULL,
  sale_line_no integer NOT NULL,
  -- Adónde vuelve. Nulo si no tiene existencias.
  location_id bigint REFERENCES stock_locations (id) ON DELETE RESTRICT,
  quantity integer NOT NULL,
  net_minor bigint NOT NULL,
  tax_minor bigint NOT NULL,
  total_minor bigint NOT NULL,
  PRIMARY KEY (sale_return_id, sale_line_no),
  FOREIGN KEY (sale_return_id, sale_id) REFERENCES sale_returns (id, sale_id) ON DELETE RESTRICT,
  FOREIGN KEY (sale_id, sale_line_no) REFERENCES sale_lines (sale_id, line_no) ON DELETE RESTRICT,
  CONSTRAINT sale_return_lines_quantity_check CHECK (quantity > 0),
  CONSTRAINT sale_return_lines_totals_check CHECK (total_minor > 0 AND net_minor >= 0 AND tax_minor >= 0 AND net_minor + tax_minor = total_minor)
);

CREATE INDEX sale_return_lines_sale_line_idx ON sale_return_lines (sale_id, sale_line_no);

-- Encargo pagado por adelantado. La venta nace al entregar el equipo.
CREATE TABLE special_orders (
  id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  public_id uuid NOT NULL DEFAULT gen_random_uuid() UNIQUE,
  branch_id bigint NOT NULL REFERENCES branches (id) ON DELETE RESTRICT,
  cash_shift_id bigint NOT NULL,
  customer_id bigint NOT NULL REFERENCES customers (id) ON DELETE RESTRICT,
  taken_by_id bigint NOT NULL REFERENCES employees (id) ON DELETE RESTRICT,
  operation_record_id bigint NOT NULL UNIQUE REFERENCES operations (id) ON DELETE RESTRICT,
  -- Nulo si el equipo aún no está en el catálogo.
  product_variant_id bigint REFERENCES product_variants (id) ON DELETE RESTRICT,
  description text NOT NULL,
  currency_code text NOT NULL DEFAULT 'USD',
  total_minor bigint NOT NULL,
  status text NOT NULL DEFAULT 'requested',
  stock_reservation_id bigint UNIQUE REFERENCES stock_reservations (id) ON DELETE RESTRICT,
  sale_id bigint UNIQUE,
  expected_date date,
  note text,
  occurred_at timestamptz NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now(),
  FOREIGN KEY (branch_id, cash_shift_id) REFERENCES cash_shifts (branch_id, id) ON DELETE RESTRICT,
  FOREIGN KEY (branch_id, sale_id) REFERENCES sales (branch_id, id) ON DELETE RESTRICT,
  CONSTRAINT special_orders_description_check CHECK (btrim(description) <> ''),
  CONSTRAINT special_orders_currency_check CHECK (currency_code = 'USD'),
  CONSTRAINT special_orders_total_check CHECK (total_minor > 0),
  CONSTRAINT special_orders_status_check CHECK (status IN ('requested', 'arrived', 'delivered', 'cancelled')),
  CONSTRAINT special_orders_arrived_check CHECK (status <> 'arrived' OR stock_reservation_id IS NOT NULL),
  CONSTRAINT special_orders_delivered_check CHECK ((status = 'delivered') = (sale_id IS NOT NULL))
);

CREATE INDEX special_orders_open_idx ON special_orders (branch_id, occurred_at) WHERE status IN ('requested', 'arrived');
CREATE INDEX special_orders_customer_idx ON special_orders (customer_id);
