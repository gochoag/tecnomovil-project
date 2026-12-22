-- Propietario: módulo audit. Solo inserción.

CREATE TABLE audit_log (
  id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  -- Nulos si el rechazo ocurre antes de saber quién es.
  employee_id bigint REFERENCES employees (id) ON DELETE RESTRICT,
  device_id bigint REFERENCES devices (id) ON DELETE RESTRICT,
  branch_id bigint REFERENCES branches (id) ON DELETE RESTRICT,
  operation_record_id bigint REFERENCES operations (id) ON DELETE RESTRICT,
  action text NOT NULL,
  entity_type text NOT NULL,
  entity_public_id uuid,
  outcome text NOT NULL,
  reason text,
  changes jsonb,
  correlation_id uuid,
  occurred_at timestamptz NOT NULL DEFAULT now(),
  CONSTRAINT audit_log_action_check CHECK (action ~ '^[a-z_]+\.[a-z_]+$'),
  CONSTRAINT audit_log_outcome_check CHECK (outcome IN ('succeeded', 'denied'))
);

CREATE INDEX audit_log_entity_idx ON audit_log (entity_type, entity_public_id, id);
CREATE INDEX audit_log_branch_idx ON audit_log (branch_id, id DESC);
CREATE INDEX audit_log_employee_idx ON audit_log (employee_id, id DESC);
