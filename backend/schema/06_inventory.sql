-- Propietario: módulo inventory.

-- Coste promedio de toda la empresa. Aparte del precio: solo lo ve la dueña o el dueño.
CREATE TABLE variant_costs (
  product_variant_id bigint PRIMARY KEY REFERENCES product_variants (id) ON DELETE RESTRICT,
  unit_cost numeric(14, 4) NOT NULL,
  updated_at timestamptz NOT NULL DEFAULT now(),
  CONSTRAINT variant_costs_unit_cost_check CHECK (unit_cost >= 0)
);

-- Solo lo que se controla por cantidad. De los equipos con IMEI, cada unidad es su propia existencia.
CREATE TABLE inventory_balances (
  location_id bigint NOT NULL REFERENCES stock_locations (id) ON DELETE RESTRICT,
  product_variant_id bigint NOT NULL,
  tracking text NOT NULL DEFAULT 'quantity',
  on_hand integer NOT NULL DEFAULT 0,
  reserved integer NOT NULL DEFAULT 0,
  PRIMARY KEY (location_id, product_variant_id),
  FOREIGN KEY (product_variant_id, tracking) REFERENCES product_variants (id, tracking) ON DELETE RESTRICT,
  CONSTRAINT inventory_balances_tracking_check CHECK (tracking = 'quantity'),
  CONSTRAINT inventory_balances_on_hand_check CHECK (on_hand >= 0),
  CONSTRAINT inventory_balances_reserved_check CHECK (reserved BETWEEN 0 AND on_hand)
);

CREATE INDEX inventory_balances_variant_idx ON inventory_balances (product_variant_id);

CREATE TABLE inventory_units (
  id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  public_id uuid NOT NULL DEFAULT gen_random_uuid() UNIQUE,
  product_variant_id bigint NOT NULL,
  tracking text NOT NULL DEFAULT 'unit',
  -- Última ubicación conocida.
  location_id bigint NOT NULL REFERENCES stock_locations (id) ON DELETE RESTRICT,
  status text NOT NULL DEFAULT 'in_stock',
  -- Precio propio de un open box. Nulo: rige el de la variante.
  price_minor bigint,
  unit_cost numeric(14, 4),
  note text,
  created_at timestamptz NOT NULL DEFAULT now(),
  UNIQUE (id, product_variant_id),
  FOREIGN KEY (product_variant_id, tracking) REFERENCES product_variants (id, tracking) ON DELETE RESTRICT,
  CONSTRAINT inventory_units_tracking_check CHECK (tracking = 'unit'),
  CONSTRAINT inventory_units_status_check CHECK (status IN ('in_stock', 'reserved', 'in_transit', 'sold', 'removed')),
  CONSTRAINT inventory_units_price_check CHECK (price_minor > 0),
  CONSTRAINT inventory_units_unit_cost_check CHECK (unit_cost >= 0)
);

CREATE INDEX inventory_units_in_stock_idx ON inventory_units (product_variant_id, location_id) WHERE status = 'in_stock';

-- Tabla aparte para que un IMEI no se repita ni como segundo de otro equipo.
CREATE TABLE inventory_unit_imeis (
  imei text PRIMARY KEY,
  inventory_unit_id bigint NOT NULL REFERENCES inventory_units (id) ON DELETE RESTRICT,
  slot smallint NOT NULL,
  UNIQUE (inventory_unit_id, slot),
  CONSTRAINT inventory_unit_imeis_imei_check CHECK (imei ~ '^[0-9]{15}$'),
  CONSTRAINT inventory_unit_imeis_slot_check CHECK (slot IN (1, 2))
);

CREATE TABLE adjustment_reasons (
  id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  public_id uuid NOT NULL DEFAULT gen_random_uuid() UNIQUE,
  code text NOT NULL UNIQUE,
  name text NOT NULL,
  is_active boolean NOT NULL DEFAULT true
);

-- Solo inserción. Un error se corrige con otro movimiento.
CREATE TABLE inventory_movements (
  id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  operation_record_id bigint NOT NULL REFERENCES operations (id) ON DELETE RESTRICT,
  location_id bigint NOT NULL REFERENCES stock_locations (id) ON DELETE RESTRICT,
  product_variant_id bigint NOT NULL REFERENCES product_variants (id) ON DELETE RESTRICT,
  inventory_unit_id bigint,
  kind text NOT NULL,
  quantity integer NOT NULL,
  adjustment_reason_id bigint REFERENCES adjustment_reasons (id) ON DELETE RESTRICT,
  note text,
  occurred_at timestamptz NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now(),
  -- Un efecto por operación: repetirla no descuenta dos veces.
  CONSTRAINT inventory_movements_effect_key UNIQUE NULLS NOT DISTINCT (operation_record_id, location_id, product_variant_id, inventory_unit_id, kind),
  FOREIGN KEY (inventory_unit_id, product_variant_id) REFERENCES inventory_units (id, product_variant_id) ON DELETE RESTRICT,
  CONSTRAINT inventory_movements_kind_check CHECK (
    kind IN ('opening', 'purchase', 'sale', 'sale_return', 'transfer_out', 'transfer_in', 'relocation', 'adjustment')
  ),
  CONSTRAINT inventory_movements_quantity_check CHECK (quantity <> 0 AND (inventory_unit_id IS NULL OR abs(quantity) = 1)),
  CONSTRAINT inventory_movements_sign_check CHECK (
    CASE
      WHEN kind IN ('sale', 'transfer_out') THEN quantity < 0
      WHEN kind IN ('opening', 'purchase', 'sale_return', 'transfer_in') THEN quantity > 0
      ELSE true
    END
  ),
  CONSTRAINT inventory_movements_reason_check CHECK ((kind = 'adjustment') = (adjustment_reason_id IS NOT NULL))
);

CREATE INDEX inventory_movements_stock_idx ON inventory_movements (location_id, product_variant_id, id);
CREATE INDEX inventory_movements_unit_idx ON inventory_movements (inventory_unit_id, id) WHERE inventory_unit_id IS NOT NULL;

-- Apartado mientras se comprueba una transferencia o se entrega un pedido.
CREATE TABLE stock_reservations (
  id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  location_id bigint NOT NULL REFERENCES stock_locations (id) ON DELETE RESTRICT,
  product_variant_id bigint NOT NULL REFERENCES product_variants (id) ON DELETE RESTRICT,
  inventory_unit_id bigint,
  quantity integer NOT NULL,
  status text NOT NULL DEFAULT 'active',
  -- Nulo: no vence, como la de un pedido ya pagado.
  expires_at timestamptz,
  created_at timestamptz NOT NULL DEFAULT now(),
  FOREIGN KEY (inventory_unit_id, product_variant_id) REFERENCES inventory_units (id, product_variant_id) ON DELETE RESTRICT,
  CONSTRAINT stock_reservations_quantity_check CHECK (quantity > 0 AND (inventory_unit_id IS NULL OR quantity = 1)),
  CONSTRAINT stock_reservations_status_check CHECK (status IN ('active', 'consumed', 'released'))
);

CREATE UNIQUE INDEX stock_reservations_one_active_per_unit_uidx ON stock_reservations (inventory_unit_id) WHERE status = 'active';
CREATE INDEX stock_reservations_expiry_idx ON stock_reservations (expires_at) WHERE status = 'active';

-- Ventas sin conexión que el inventario no pudo cubrir: la venta queda y el conteo se revisa.
CREATE TABLE inventory_discrepancies (
  id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  public_id uuid NOT NULL DEFAULT gen_random_uuid() UNIQUE,
  operation_record_id bigint NOT NULL REFERENCES operations (id) ON DELETE RESTRICT,
  location_id bigint NOT NULL REFERENCES stock_locations (id) ON DELETE RESTRICT,
  product_variant_id bigint NOT NULL REFERENCES product_variants (id) ON DELETE RESTRICT,
  imei text,
  missing_quantity integer NOT NULL,
  resolved_at timestamptz,
  resolved_by_id bigint REFERENCES employees (id) ON DELETE RESTRICT,
  resolution_note text,
  created_at timestamptz NOT NULL DEFAULT now(),
  CONSTRAINT inventory_discrepancies_effect_key UNIQUE NULLS NOT DISTINCT (operation_record_id, product_variant_id, imei),
  CONSTRAINT inventory_discrepancies_imei_check CHECK (imei ~ '^[0-9]{15}$'),
  CONSTRAINT inventory_discrepancies_missing_quantity_check CHECK (missing_quantity > 0),
  CONSTRAINT inventory_discrepancies_resolution_check CHECK (
    (resolved_at IS NULL) = (resolved_by_id IS NULL) AND (resolved_at IS NULL) = (resolution_note IS NULL)
  )
);

CREATE INDEX inventory_discrepancies_open_idx ON inventory_discrepancies (created_at, id) WHERE resolved_at IS NULL;
