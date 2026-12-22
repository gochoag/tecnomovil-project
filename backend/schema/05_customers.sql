-- Propietario: módulo customers.

CREATE TABLE customers (
  id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  public_id uuid NOT NULL DEFAULT gen_random_uuid() UNIQUE,
  full_name text NOT NULL,
  id_type text NOT NULL,
  id_number text NOT NULL,
  phone text,
  email text,
  is_active boolean NOT NULL DEFAULT true,
  created_at timestamptz NOT NULL DEFAULT now(),
  UNIQUE (id_type, id_number),
  CONSTRAINT customers_full_name_check CHECK (btrim(full_name) <> ''),
  CONSTRAINT customers_id_type_check CHECK (id_type IN ('cedula', 'ruc', 'passport')),
  CONSTRAINT customers_id_number_check CHECK (
    CASE id_type
      WHEN 'cedula' THEN id_number ~ '^[0-9]{10}$'
      WHEN 'ruc' THEN id_number ~ '^[0-9]{13}$'
      ELSE id_number ~ '^[A-Z0-9]{4,20}$'
    END
  )
);

CREATE INDEX customers_phone_idx ON customers (phone);
