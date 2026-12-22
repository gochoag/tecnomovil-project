-- Propietario: módulo branches.

CREATE TABLE branches (
  id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  public_id uuid NOT NULL DEFAULT gen_random_uuid(),
  name text NOT NULL,
  address text,
  phone text,
  timezone text NOT NULL DEFAULT 'America/Guayaquil',
  is_active boolean NOT NULL DEFAULT true,
  CONSTRAINT branches_name_check CHECK (btrim(name) <> '')
);

CREATE UNIQUE INDEX branches_public_id_key ON branches (public_id);
CREATE UNIQUE INDEX branches_name_uidx ON branches (lower(name));

-- Lo que está en inspección no se vende.
CREATE TABLE stock_locations (
  id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  public_id uuid NOT NULL DEFAULT gen_random_uuid() UNIQUE,
  branch_id bigint NOT NULL REFERENCES branches (id) ON DELETE RESTRICT,
  kind text NOT NULL,
  UNIQUE (branch_id, kind),
  CONSTRAINT stock_locations_kind_check CHECK (kind IN ('sellable', 'inspection'))
);

CREATE TABLE devices (
  id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  public_id uuid NOT NULL DEFAULT gen_random_uuid() UNIQUE,
  -- Sucursal actual. El celular de quien cubre otro local cambia; la venta guarda la suya.
  branch_id bigint NOT NULL REFERENCES branches (id) ON DELETE RESTRICT,
  -- Prefijo del recibo. Permite numerar sin conexión sin repetir.
  code text NOT NULL UNIQUE,
  name text NOT NULL,
  platform text NOT NULL,
  status text NOT NULL DEFAULT 'pending',
  credential_hash bytea UNIQUE,
  last_seen_at timestamptz,
  created_at timestamptz NOT NULL DEFAULT now(),
  CONSTRAINT devices_code_check CHECK (code ~ '^[A-Z][A-Z0-9]{0,5}$'),
  CONSTRAINT devices_name_check CHECK (btrim(name) <> ''),
  CONSTRAINT devices_platform_check CHECK (platform IN ('windows', 'android')),
  CONSTRAINT devices_status_check CHECK (status IN ('pending', 'active', 'revoked')),
  CONSTRAINT devices_credential_hash_check CHECK (octet_length(credential_hash) = 32),
  CONSTRAINT devices_active_credential_check CHECK (status <> 'active' OR credential_hash IS NOT NULL)
);

CREATE INDEX devices_branch_idx ON devices (branch_id);
