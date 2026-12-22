-- Propietario: módulo identity.

-- Los puestos y sus permisos los cambia la dueña o el dueño.
CREATE TABLE roles (
  id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  public_id uuid NOT NULL DEFAULT gen_random_uuid() UNIQUE,
  -- Solo en los puestos iniciales: por él les da sus permisos la migración de cada módulo.
  code text UNIQUE,
  name text NOT NULL,
  is_active boolean NOT NULL DEFAULT true,
  CONSTRAINT roles_name_check CHECK (btrim(name) <> '')
);

CREATE UNIQUE INDEX roles_name_uidx ON roles (lower(name));

-- Lo que el programa sabe comprobar. Cada módulo agrega los suyos en su migración.
CREATE TABLE permissions (
  code text PRIMARY KEY,
  CONSTRAINT permissions_code_check CHECK (code ~ '^[a-z_]+\.[a-z_]+$')
);

CREATE TABLE role_permissions (
  role_id bigint NOT NULL REFERENCES roles (id) ON DELETE RESTRICT,
  permission_code text NOT NULL REFERENCES permissions (code) ON DELETE RESTRICT,
  PRIMARY KEY (role_id, permission_code)
);

CREATE TABLE employees (
  id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  public_id uuid NOT NULL DEFAULT gen_random_uuid() UNIQUE,
  full_name text NOT NULL,
  username text NOT NULL UNIQUE,
  email text,
  password_hash text NOT NULL,
  -- Con fecha, la clave es temporal: vence y hay que cambiarla al ingresar.
  temporary_password_expires_at timestamptz,
  failed_attempts integer NOT NULL DEFAULT 0,
  locked_until timestamptz,
  pin_hash text,
  -- Aparte de la clave: quien prueba claves desde la web no bloquea a nadie en la caja.
  pin_failed_attempts integer NOT NULL DEFAULT 0,
  pin_locked_until timestamptz,
  -- Puede todo en todas las sucursales y es quien ve los costes.
  is_owner boolean NOT NULL DEFAULT false,
  is_active boolean NOT NULL DEFAULT true,
  created_at timestamptz NOT NULL DEFAULT now(),
  CONSTRAINT employees_full_name_check CHECK (btrim(full_name) <> ''),
  CONSTRAINT employees_username_check CHECK (username ~ '^[a-z0-9._-]{3,40}$'),
  CONSTRAINT employees_failed_attempts_check CHECK (failed_attempts >= 0 AND pin_failed_attempts >= 0)
);

CREATE UNIQUE INDEX employees_email_uidx ON employees (lower(email)) WHERE email IS NOT NULL;

CREATE TABLE employee_branches (
  employee_id bigint NOT NULL REFERENCES employees (id) ON DELETE RESTRICT,
  branch_id bigint NOT NULL REFERENCES branches (id) ON DELETE RESTRICT,
  role_id bigint NOT NULL REFERENCES roles (id) ON DELETE RESTRICT,
  PRIMARY KEY (employee_id, branch_id)
);

CREATE INDEX employee_branches_branch_idx ON employee_branches (branch_id);
CREATE INDEX employee_branches_role_idx ON employee_branches (role_id);

CREATE TABLE sessions (
  id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  public_id uuid NOT NULL DEFAULT gen_random_uuid() UNIQUE,
  token_hash bytea NOT NULL UNIQUE,
  employee_id bigint NOT NULL REFERENCES employees (id) ON DELETE RESTRICT,
  -- Nulo en la web.
  device_id bigint REFERENCES devices (id) ON DELETE RESTRICT,
  created_at timestamptz NOT NULL DEFAULT now(),
  last_used_at timestamptz NOT NULL DEFAULT now(),
  expires_at timestamptz NOT NULL,
  revoked_at timestamptz,
  CONSTRAINT sessions_token_hash_check CHECK (octet_length(token_hash) = 32),
  CONSTRAINT sessions_chronology_check CHECK (expires_at > created_at)
);

CREATE INDEX sessions_active_employee_idx ON sessions (employee_id) WHERE revoked_at IS NULL;
CREATE INDEX sessions_active_device_idx ON sessions (device_id) WHERE revoked_at IS NULL;
