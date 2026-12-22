-- Propietario: módulo branches.

CREATE TABLE branches (
  id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  public_id uuid NOT NULL DEFAULT gen_random_uuid(),
  name text NOT NULL,
  CONSTRAINT branches_name_check CHECK (btrim(name) <> '')
);

CREATE UNIQUE INDEX branches_public_id_key ON branches (public_id);
