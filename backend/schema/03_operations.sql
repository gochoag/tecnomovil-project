-- Propietarios: módulos operations y sync.

CREATE TABLE operations (
  id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  operation_id uuid NOT NULL UNIQUE,
  kind text NOT NULL,
  branch_id bigint NOT NULL REFERENCES branches (id) ON DELETE RESTRICT,
  device_id bigint REFERENCES devices (id) ON DELETE RESTRICT,
  employee_id bigint NOT NULL REFERENCES employees (id) ON DELETE RESTRICT,
  fingerprint bytea NOT NULL,
  -- Respuesta que se devuelve al reenviar. Se completa en la misma transacción.
  result jsonb,
  occurred_at timestamptz NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now(),
  CONSTRAINT operations_operation_id_v4_check CHECK (uuid_extract_version(operation_id) IS NOT DISTINCT FROM 4),
  CONSTRAINT operations_kind_check CHECK (kind ~ '^[a-z_]+\.[a-z_]+$'),
  CONSTRAINT operations_fingerprint_check CHECK (octet_length(fingerprint) = 32)
);

-- Sobres recibidos de un POS que trabajó sin conexión.
CREATE TABLE sync_messages (
  id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  device_id bigint NOT NULL REFERENCES devices (id) ON DELETE RESTRICT,
  sequence bigint NOT NULL,
  operation_id uuid NOT NULL,
  employee_id bigint NOT NULL REFERENCES employees (id) ON DELETE RESTRICT,
  payload jsonb NOT NULL,
  fingerprint bytea NOT NULL,
  status text NOT NULL DEFAULT 'received',
  error_code text,
  operation_record_id bigint UNIQUE REFERENCES operations (id) ON DELETE RESTRICT,
  occurred_at timestamptz NOT NULL,
  received_at timestamptz NOT NULL DEFAULT now(),
  processed_at timestamptz,
  CONSTRAINT sync_messages_sequence_check CHECK (sequence > 0),
  CONSTRAINT sync_messages_fingerprint_check CHECK (octet_length(fingerprint) = 32),
  CONSTRAINT sync_messages_status_check CHECK (status IN ('received', 'applied', 'needs_review', 'conflict')),
  CONSTRAINT sync_messages_applied_check CHECK ((status = 'applied') = (operation_record_id IS NOT NULL))
);

-- El sobre en conflicto se guarda como evidencia sin ocupar la secuencia.
CREATE UNIQUE INDEX sync_messages_device_sequence_uidx ON sync_messages (device_id, sequence) WHERE status <> 'conflict';
CREATE INDEX sync_messages_review_idx ON sync_messages (received_at, id) WHERE status IN ('needs_review', 'conflict');

-- Una fila por equipo: se bloquea para aplicar sus sobres en orden.
CREATE TABLE sync_progress (
  device_id bigint PRIMARY KEY REFERENCES devices (id) ON DELETE RESTRICT,
  last_applied_sequence bigint NOT NULL DEFAULT 0,
  -- Última secuencia que el equipo dice tener. Mayor que la aplicada: faltan ventas por llegar.
  last_reported_sequence bigint NOT NULL DEFAULT 0,
  updated_at timestamptz NOT NULL DEFAULT now(),
  CONSTRAINT sync_progress_sequence_check CHECK (last_applied_sequence >= 0 AND last_reported_sequence >= last_applied_sequence)
);

-- Cambios que descargan los POS. El trabajador asigna la posición después del commit.
CREATE TABLE sync_changes (
  id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  -- Nulo: interesa a todas las sucursales.
  branch_id bigint REFERENCES branches (id) ON DELETE RESTRICT,
  entity_type text NOT NULL,
  entity_public_id uuid NOT NULL,
  is_deleted boolean NOT NULL DEFAULT false,
  created_at timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX sync_changes_branch_idx ON sync_changes (branch_id, id);
