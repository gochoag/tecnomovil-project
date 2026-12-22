-- Propietario: módulo outbox.

CREATE TABLE outbox_events (
  id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  public_id uuid NOT NULL DEFAULT gen_random_uuid() UNIQUE,
  type text NOT NULL,
  branch_id bigint REFERENCES branches (id) ON DELETE RESTRICT,
  entity_type text NOT NULL,
  entity_public_id uuid NOT NULL,
  payload jsonb NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now(),
  processed_at timestamptz,
  CONSTRAINT outbox_events_type_check CHECK (type ~ '^[a-z_]+\.[a-z_]+\.v[0-9]+$')
);

CREATE INDEX outbox_events_pending_idx ON outbox_events (id) WHERE processed_at IS NULL;

CREATE TABLE outbox_deliveries (
  id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  outbox_event_id bigint NOT NULL REFERENCES outbox_events (id) ON DELETE RESTRICT,
  destination text NOT NULL,
  status text NOT NULL DEFAULT 'pending',
  attempts integer NOT NULL DEFAULT 0,
  next_attempt_at timestamptz NOT NULL DEFAULT now(),
  -- Reserva del trabajador. Vencida, otro la recupera.
  claim_token uuid,
  claimed_until timestamptz,
  last_error text,
  created_at timestamptz NOT NULL DEFAULT now(),
  UNIQUE (outbox_event_id, destination),
  CONSTRAINT outbox_deliveries_status_check CHECK (status IN ('pending', 'claimed', 'delivered', 'needs_review')),
  CONSTRAINT outbox_deliveries_attempts_check CHECK (attempts >= 0),
  CONSTRAINT outbox_deliveries_claim_check CHECK (
    (status = 'claimed') = (claim_token IS NOT NULL) AND (claim_token IS NULL) = (claimed_until IS NULL)
  )
);

CREATE INDEX outbox_deliveries_pending_idx ON outbox_deliveries (next_attempt_at, id) WHERE status = 'pending';
CREATE INDEX outbox_deliveries_claimed_idx ON outbox_deliveries (claimed_until) WHERE status = 'claimed';
