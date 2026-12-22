-- Propietario: módulo payments.

CREATE TABLE payment_methods (
  id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  public_id uuid NOT NULL DEFAULT gen_random_uuid() UNIQUE,
  code text NOT NULL UNIQUE,
  name text NOT NULL,
  -- Cómo se comporta. exchange: el valor de una devolución aplicado a otra compra.
  kind text NOT NULL,
  is_active boolean NOT NULL DEFAULT true,
  UNIQUE (id, kind),
  CONSTRAINT payment_methods_kind_check CHECK (kind IN ('cash', 'transfer', 'exchange'))
);

-- Cuentas de la tienda donde llegan las transferencias.
CREATE TABLE bank_accounts (
  id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  public_id uuid NOT NULL DEFAULT gen_random_uuid() UNIQUE,
  name text NOT NULL UNIQUE,
  is_active boolean NOT NULL DEFAULT true,
  CONSTRAINT bank_accounts_name_check CHECK (btrim(name) <> '')
);

CREATE TABLE payments (
  id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  public_id uuid NOT NULL DEFAULT gen_random_uuid() UNIQUE,
  -- El de un pedido recibe su venta al entregarlo.
  sale_id bigint REFERENCES sales (id) ON DELETE RESTRICT,
  special_order_id bigint REFERENCES special_orders (id) ON DELETE RESTRICT,
  payment_method_id bigint NOT NULL,
  method_kind text NOT NULL,
  status text NOT NULL DEFAULT 'pending',
  amount_minor bigint NOT NULL,
  -- Lo que entregó en efectivo. El vuelto es la diferencia.
  tendered_minor bigint,
  bank_account_id bigint REFERENCES bank_accounts (id) ON DELETE RESTRICT,
  reference text,
  sale_return_id bigint REFERENCES sale_returns (id) ON DELETE RESTRICT,
  refunded_minor bigint NOT NULL DEFAULT 0,
  confirmed_by_id bigint REFERENCES employees (id) ON DELETE RESTRICT,
  confirmed_at timestamptz,
  created_at timestamptz NOT NULL DEFAULT now(),
  FOREIGN KEY (payment_method_id, method_kind) REFERENCES payment_methods (id, kind) ON DELETE RESTRICT,
  CONSTRAINT payments_target_check CHECK (num_nonnulls(sale_id, special_order_id) >= 1),
  CONSTRAINT payments_status_check CHECK (status IN ('pending', 'confirmed', 'cancelled')),
  CONSTRAINT payments_amount_check CHECK (amount_minor > 0),
  CONSTRAINT payments_refunded_check CHECK (refunded_minor BETWEEN 0 AND amount_minor),
  CONSTRAINT payments_cash_check CHECK ((method_kind = 'cash') = (tendered_minor IS NOT NULL) AND (tendered_minor IS NULL OR tendered_minor >= amount_minor)),
  CONSTRAINT payments_transfer_check CHECK ((method_kind = 'transfer') = (bank_account_id IS NOT NULL) AND (reference IS NULL OR method_kind = 'transfer')),
  CONSTRAINT payments_exchange_check CHECK ((method_kind = 'exchange') = (sale_return_id IS NOT NULL)),
  CONSTRAINT payments_reference_check CHECK (reference ~ '^[A-Z0-9-]{3,40}$'),
  -- Una transferencia solo se confirma con su número y con quien la vio en el banco.
  CONSTRAINT payments_confirmed_check CHECK (
    (status = 'confirmed') = (confirmed_at IS NOT NULL)
    AND (confirmed_at IS NULL) = (confirmed_by_id IS NULL)
    AND (status <> 'confirmed' OR method_kind <> 'transfer' OR reference IS NOT NULL)
  )
);

CREATE INDEX payments_sale_idx ON payments (sale_id);
CREATE INDEX payments_special_order_idx ON payments (special_order_id) WHERE special_order_id IS NOT NULL;
CREATE UNIQUE INDEX payments_bank_reference_uidx ON payments (bank_account_id, reference) WHERE status <> 'cancelled';
-- Anulado el cambio, la misma devolución puede aplicarse a otra compra.
CREATE UNIQUE INDEX payments_sale_return_uidx ON payments (sale_return_id) WHERE status <> 'cancelled';

-- Dinero que se devuelve por una devolución o por un pedido cancelado.
CREATE TABLE payment_refunds (
  id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  public_id uuid NOT NULL DEFAULT gen_random_uuid() UNIQUE,
  payment_id bigint NOT NULL REFERENCES payments (id) ON DELETE RESTRICT,
  sale_return_id bigint REFERENCES sale_returns (id) ON DELETE RESTRICT,
  special_order_id bigint REFERENCES special_orders (id) ON DELETE RESTRICT,
  payment_method_id bigint NOT NULL,
  method_kind text NOT NULL,
  amount_minor bigint NOT NULL,
  status text NOT NULL DEFAULT 'pending',
  reference text,
  completed_by_id bigint REFERENCES employees (id) ON DELETE RESTRICT,
  completed_at timestamptz,
  created_at timestamptz NOT NULL DEFAULT now(),
  FOREIGN KEY (payment_method_id, method_kind) REFERENCES payment_methods (id, kind) ON DELETE RESTRICT,
  CONSTRAINT payment_refunds_source_check CHECK (num_nonnulls(sale_return_id, special_order_id) = 1),
  CONSTRAINT payment_refunds_method_kind_check CHECK (method_kind IN ('cash', 'transfer')),
  CONSTRAINT payment_refunds_amount_check CHECK (amount_minor > 0),
  CONSTRAINT payment_refunds_reference_check CHECK (reference ~ '^[A-Z0-9-]{3,40}$'),
  CONSTRAINT payment_refunds_status_check CHECK (status IN ('pending', 'completed')),
  CONSTRAINT payment_refunds_completed_check CHECK (
    (status = 'completed') = (completed_at IS NOT NULL)
    AND (completed_at IS NULL) = (completed_by_id IS NULL)
    AND (status <> 'completed' OR method_kind <> 'transfer' OR reference IS NOT NULL)
  )
);

CREATE INDEX payment_refunds_payment_idx ON payment_refunds (payment_id);
CREATE INDEX payment_refunds_return_idx ON payment_refunds (sale_return_id) WHERE sale_return_id IS NOT NULL;
CREATE INDEX payment_refunds_pending_idx ON payment_refunds (created_at, id) WHERE status = 'pending';
