-- Create "branches" table
CREATE TABLE "branches" (
  "id" bigint NOT NULL GENERATED ALWAYS AS IDENTITY,
  "public_id" uuid NOT NULL DEFAULT gen_random_uuid(),
  "name" text NOT NULL,
  PRIMARY KEY ("id"),
  CONSTRAINT "branches_name_check" CHECK (btrim(name) <> ''::text)
);
-- Create index "branches_public_id_key" to table: "branches"
CREATE UNIQUE INDEX "branches_public_id_key" ON "branches" ("public_id");
