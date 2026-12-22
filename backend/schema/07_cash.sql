-- Propietario: módulo cash.

-- El cajón de dinero. Los celulares venden contra el turno abierto del cajón de su local.
CREATE TABLE cash_registers (
  id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  public_id uuid NOT NULL DEFAULT gen_random_uuid() UNIQUE,
  branch_id bigint NOT NULL REFERENCES branches (id) ON DELETE RESTRICT,
  name text NOT NULL,
  is_active boolean NOT NULL DEFAULT true,
  UNIQUE (branch_id, id),
  UNIQUE (branch_id, name),
  CONSTRAINT cash_registers_name_check CHECK (btrim(name) <> '')
);

CREATE TABLE cash_shifts (
  id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  public_id uuid NOT NULL DEFAULT gen_random_uuid() UNIQUE,
  branch_id bigint NOT NULL REFERENCES branches (id) ON DELETE RESTRICT,
  cash_register_id bigint NOT NULL,
  business_date date NOT NULL,
  status text NOT NULL DEFAULT 'open',
  currency_code text NOT NULL DEFAULT 'USD',
  opening_minor bigint NOT NULL,
  opened_by_id bigint NOT NULL REFERENCES employees (id) ON DELETE RESTRICT,
  opened_at timestamptz NOT NULL,
  -- Lo que se contó, antes de ver lo esperado.
  counted_minor bigint,
  expected_minor bigint,
  closed_by_id bigint REFERENCES employees (id) ON DELETE RESTRICT,
  closed_at timestamptz,
  reviewed_by_id bigint REFERENCES employees (id) ON DELETE RESTRICT,
  reviewed_at timestamptz,
  review_note text,
  UNIQUE (branch_id, id),
  FOREIGN KEY (branch_id, cash_register_id) REFERENCES cash_registers (branch_id, id) ON DELETE RESTRICT,
  CONSTRAINT cash_shifts_public_id_v4_check CHECK (uuid_extract_version(public_id) IS NOT DISTINCT FROM 4),
  -- closing: ya se contó, pero algún equipo tiene ventas sin enviar.
  CONSTRAINT cash_shifts_status_check CHECK (status IN ('open', 'closing', 'closed')),
  CONSTRAINT cash_shifts_currency_check CHECK (currency_code = 'USD'),
  CONSTRAINT cash_shifts_amounts_check CHECK (opening_minor >= 0 AND counted_minor >= 0),
  CONSTRAINT cash_shifts_counted_check CHECK (status = 'open' OR counted_minor IS NOT NULL),
  CONSTRAINT cash_shifts_closed_check CHECK (
    (status = 'closed') = (closed_at IS NOT NULL)
    AND (closed_at IS NULL) = (closed_by_id IS NULL)
    AND (closed_at IS NULL) = (expected_minor IS NULL)
  ),
  CONSTRAINT cash_shifts_reviewed_check CHECK ((reviewed_at IS NULL) = (reviewed_by_id IS NULL) AND (reviewed_at IS NULL OR status = 'closed')),
  CONSTRAINT cash_shifts_chronology_check CHECK (closed_at >= opened_at)
);

CREATE UNIQUE INDEX cash_shifts_one_open_per_register_uidx ON cash_shifts (cash_register_id) WHERE status <> 'closed';
CREATE INDEX cash_shifts_branch_history_idx ON cash_shifts (branch_id, opened_at DESC, id DESC);

CREATE TABLE cash_movement_reasons (
  id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  public_id uuid NOT NULL DEFAULT gen_random_uuid() UNIQUE,
  code text NOT NULL UNIQUE,
  name text NOT NULL,
  is_active boolean NOT NULL DEFAULT true
);

-- Solo inserción. Una venta sin conexión que llega tarde se anota en su turno aunque esté cerrado:
-- lo contado y lo esperado al cerrar no cambian y la diferencia queda a la vista.
CREATE TABLE cash_movements (
  id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  cash_shift_id bigint NOT NULL REFERENCES cash_shifts (id) ON DELETE RESTRICT,
  operation_record_id bigint NOT NULL REFERENCES operations (id) ON DELETE RESTRICT,
  kind text NOT NULL,
  amount_minor bigint NOT NULL,
  cash_movement_reason_id bigint REFERENCES cash_movement_reasons (id) ON DELETE RESTRICT,
  note text,
  occurred_at timestamptz NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now(),
  UNIQUE (operation_record_id, kind),
  CONSTRAINT cash_movements_kind_check CHECK (kind IN ('sale', 'order_payment', 'refund', 'deposit', 'withdrawal')),
  CONSTRAINT cash_movements_sign_check CHECK (
    CASE WHEN kind IN ('refund', 'withdrawal') THEN amount_minor < 0 ELSE amount_minor > 0 END
  ),
  CONSTRAINT cash_movements_reason_check CHECK ((kind IN ('deposit', 'withdrawal')) = (cash_movement_reason_id IS NOT NULL))
);

CREATE INDEX cash_movements_shift_idx ON cash_movements (cash_shift_id, id);
