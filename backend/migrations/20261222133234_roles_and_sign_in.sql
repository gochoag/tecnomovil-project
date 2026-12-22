-- Modify "employees" table
ALTER TABLE "employees" DROP CONSTRAINT "employees_failed_attempts_check", ADD CONSTRAINT "employees_failed_attempts_check" CHECK ((failed_attempts >= 0) AND (pin_failed_attempts >= 0)), ADD COLUMN "temporary_password_expires_at" timestamptz NULL, ADD COLUMN "pin_failed_attempts" integer NOT NULL DEFAULT 0, ADD COLUMN "pin_locked_until" timestamptz NULL;
-- Create "roles" table
CREATE TABLE "roles" (
  "id" bigint NOT NULL GENERATED ALWAYS AS IDENTITY,
  "public_id" uuid NOT NULL DEFAULT gen_random_uuid(),
  "code" text NULL,
  "name" text NOT NULL,
  "is_active" boolean NOT NULL DEFAULT true,
  PRIMARY KEY ("id"),
  CONSTRAINT "roles_code_key" UNIQUE ("code"),
  CONSTRAINT "roles_public_id_key" UNIQUE ("public_id"),
  CONSTRAINT "roles_name_check" CHECK (btrim(name) <> ''::text)
);
-- Create index "roles_name_uidx" to table: "roles"
CREATE UNIQUE INDEX "roles_name_uidx" ON "roles" ((lower(name)));
-- A mano: los puestos iniciales, y el de cada persona pasa del texto a su fila.
INSERT INTO "roles" ("code", "name") VALUES ('cashier', 'Cajero'), ('seller', 'Empleado');
-- Modify "employee_branches" table
ALTER TABLE "employee_branches" ADD COLUMN "role_id" bigint NULL, ADD CONSTRAINT "employee_branches_role_id_fkey" FOREIGN KEY ("role_id") REFERENCES "roles" ("id") ON UPDATE NO ACTION ON DELETE RESTRICT;
UPDATE "employee_branches" SET "role_id" = (SELECT "id" FROM "roles" WHERE "code" = "role");
ALTER TABLE "employee_branches" ALTER COLUMN "role_id" SET NOT NULL, DROP CONSTRAINT "employee_branches_role_check", DROP COLUMN "role";
-- Create index "employee_branches_role_idx" to table: "employee_branches"
CREATE INDEX "employee_branches_role_idx" ON "employee_branches" ("role_id");
-- Create "permissions" table
CREATE TABLE "permissions" (
  "code" text NOT NULL,
  PRIMARY KEY ("code"),
  CONSTRAINT "permissions_code_check" CHECK (code ~ '^[a-z_]+\.[a-z_]+$'::text)
);
-- Create "role_permissions" table
CREATE TABLE "role_permissions" (
  "role_id" bigint NOT NULL,
  "permission_code" text NOT NULL,
  PRIMARY KEY ("role_id", "permission_code"),
  CONSTRAINT "role_permissions_permission_code_fkey" FOREIGN KEY ("permission_code") REFERENCES "permissions" ("code") ON UPDATE NO ACTION ON DELETE RESTRICT,
  CONSTRAINT "role_permissions_role_id_fkey" FOREIGN KEY ("role_id") REFERENCES "roles" ("id") ON UPDATE NO ACTION ON DELETE RESTRICT
);
-- A mano: un permiso existe porque el programa lo comprueba. Solo lo agrega una migración.
REVOKE INSERT, UPDATE, DELETE ON "permissions" FROM tecnomovil_app;
