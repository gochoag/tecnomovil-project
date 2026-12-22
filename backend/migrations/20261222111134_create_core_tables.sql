-- Modify "branches" table
ALTER TABLE "branches" ADD COLUMN "address" text NULL, ADD COLUMN "phone" text NULL, ADD COLUMN "timezone" text NOT NULL DEFAULT 'America/Guayaquil', ADD COLUMN "is_active" boolean NOT NULL DEFAULT true;
-- Create index "branches_name_uidx" to table: "branches"
CREATE UNIQUE INDEX "branches_name_uidx" ON "branches" ((lower(name)));
-- Create "devices" table
CREATE TABLE "devices" (
  "id" bigint NOT NULL GENERATED ALWAYS AS IDENTITY,
  "public_id" uuid NOT NULL DEFAULT gen_random_uuid(),
  "branch_id" bigint NOT NULL,
  "code" text NOT NULL,
  "name" text NOT NULL,
  "platform" text NOT NULL,
  "status" text NOT NULL DEFAULT 'pending',
  "credential_hash" bytea NULL,
  "last_seen_at" timestamptz NULL,
  "created_at" timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY ("id"),
  CONSTRAINT "devices_code_key" UNIQUE ("code"),
  CONSTRAINT "devices_credential_hash_key" UNIQUE ("credential_hash"),
  CONSTRAINT "devices_public_id_key" UNIQUE ("public_id"),
  CONSTRAINT "devices_branch_id_fkey" FOREIGN KEY ("branch_id") REFERENCES "branches" ("id") ON UPDATE NO ACTION ON DELETE RESTRICT,
  CONSTRAINT "devices_active_credential_check" CHECK ((status <> 'active'::text) OR (credential_hash IS NOT NULL)),
  CONSTRAINT "devices_code_check" CHECK (code ~ '^[A-Z][A-Z0-9]{0,5}$'::text),
  CONSTRAINT "devices_name_check" CHECK (btrim(name) <> ''::text),
  CONSTRAINT "devices_platform_check" CHECK (platform = ANY (ARRAY['windows'::text, 'android'::text])),
  CONSTRAINT "devices_status_check" CHECK (status = ANY (ARRAY['pending'::text, 'active'::text, 'revoked'::text]))
);
-- Create index "devices_branch_idx" to table: "devices"
CREATE INDEX "devices_branch_idx" ON "devices" ("branch_id");
-- Create "employees" table
CREATE TABLE "employees" (
  "id" bigint NOT NULL GENERATED ALWAYS AS IDENTITY,
  "public_id" uuid NOT NULL DEFAULT gen_random_uuid(),
  "full_name" text NOT NULL,
  "username" text NOT NULL,
  "email" text NULL,
  "password_hash" text NOT NULL,
  "pin_hash" text NULL,
  "failed_attempts" integer NOT NULL DEFAULT 0,
  "locked_until" timestamptz NULL,
  "is_owner" boolean NOT NULL DEFAULT false,
  "is_active" boolean NOT NULL DEFAULT true,
  "created_at" timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY ("id"),
  CONSTRAINT "employees_public_id_key" UNIQUE ("public_id"),
  CONSTRAINT "employees_username_key" UNIQUE ("username"),
  CONSTRAINT "employees_failed_attempts_check" CHECK (failed_attempts >= 0),
  CONSTRAINT "employees_full_name_check" CHECK (btrim(full_name) <> ''::text),
  CONSTRAINT "employees_username_check" CHECK (username ~ '^[a-z0-9._-]{3,40}$'::text)
);
-- Create index "employees_email_uidx" to table: "employees"
CREATE UNIQUE INDEX "employees_email_uidx" ON "employees" ((lower(email))) WHERE (email IS NOT NULL);
-- Create "operations" table
CREATE TABLE "operations" (
  "id" bigint NOT NULL GENERATED ALWAYS AS IDENTITY,
  "operation_id" uuid NOT NULL,
  "kind" text NOT NULL,
  "branch_id" bigint NOT NULL,
  "device_id" bigint NULL,
  "employee_id" bigint NOT NULL,
  "fingerprint" bytea NOT NULL,
  "result" jsonb NULL,
  "occurred_at" timestamptz NOT NULL,
  "created_at" timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY ("id"),
  CONSTRAINT "operations_operation_id_key" UNIQUE ("operation_id"),
  CONSTRAINT "operations_branch_id_fkey" FOREIGN KEY ("branch_id") REFERENCES "branches" ("id") ON UPDATE NO ACTION ON DELETE RESTRICT,
  CONSTRAINT "operations_device_id_fkey" FOREIGN KEY ("device_id") REFERENCES "devices" ("id") ON UPDATE NO ACTION ON DELETE RESTRICT,
  CONSTRAINT "operations_employee_id_fkey" FOREIGN KEY ("employee_id") REFERENCES "employees" ("id") ON UPDATE NO ACTION ON DELETE RESTRICT,
  CONSTRAINT "operations_fingerprint_check" CHECK (octet_length(fingerprint) = 32),
  CONSTRAINT "operations_kind_check" CHECK (kind ~ '^[a-z_]+\.[a-z_]+$'::text),
  CONSTRAINT "operations_operation_id_v4_check" CHECK (NOT (uuid_extract_version(operation_id) IS DISTINCT FROM 4))
);
-- Create "audit_log" table
CREATE TABLE "audit_log" (
  "id" bigint NOT NULL GENERATED ALWAYS AS IDENTITY,
  "employee_id" bigint NULL,
  "device_id" bigint NULL,
  "branch_id" bigint NULL,
  "operation_record_id" bigint NULL,
  "action" text NOT NULL,
  "entity_type" text NOT NULL,
  "entity_public_id" uuid NULL,
  "outcome" text NOT NULL,
  "reason" text NULL,
  "changes" jsonb NULL,
  "correlation_id" uuid NULL,
  "occurred_at" timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY ("id"),
  CONSTRAINT "audit_log_branch_id_fkey" FOREIGN KEY ("branch_id") REFERENCES "branches" ("id") ON UPDATE NO ACTION ON DELETE RESTRICT,
  CONSTRAINT "audit_log_device_id_fkey" FOREIGN KEY ("device_id") REFERENCES "devices" ("id") ON UPDATE NO ACTION ON DELETE RESTRICT,
  CONSTRAINT "audit_log_employee_id_fkey" FOREIGN KEY ("employee_id") REFERENCES "employees" ("id") ON UPDATE NO ACTION ON DELETE RESTRICT,
  CONSTRAINT "audit_log_operation_record_id_fkey" FOREIGN KEY ("operation_record_id") REFERENCES "operations" ("id") ON UPDATE NO ACTION ON DELETE RESTRICT,
  CONSTRAINT "audit_log_action_check" CHECK (action ~ '^[a-z_]+\.[a-z_]+$'::text),
  CONSTRAINT "audit_log_outcome_check" CHECK (outcome = ANY (ARRAY['succeeded'::text, 'denied'::text]))
);
-- Create index "audit_log_branch_idx" to table: "audit_log"
CREATE INDEX "audit_log_branch_idx" ON "audit_log" ("branch_id", "id" DESC);
-- Create index "audit_log_employee_idx" to table: "audit_log"
CREATE INDEX "audit_log_employee_idx" ON "audit_log" ("employee_id", "id" DESC);
-- Create index "audit_log_entity_idx" to table: "audit_log"
CREATE INDEX "audit_log_entity_idx" ON "audit_log" ("entity_type", "entity_public_id", "id");
-- Create "bundles" table
CREATE TABLE "bundles" (
  "id" bigint NOT NULL GENERATED ALWAYS AS IDENTITY,
  "public_id" uuid NOT NULL DEFAULT gen_random_uuid(),
  "name" text NOT NULL,
  "price_minor" bigint NOT NULL,
  "currency_code" text NOT NULL DEFAULT 'USD',
  "valid_from" timestamptz NOT NULL,
  "valid_until" timestamptz NULL,
  "is_active" boolean NOT NULL DEFAULT true,
  PRIMARY KEY ("id"),
  CONSTRAINT "bundles_public_id_key" UNIQUE ("public_id"),
  CONSTRAINT "bundles_currency_check" CHECK (currency_code = 'USD'::text),
  CONSTRAINT "bundles_name_check" CHECK (btrim(name) <> ''::text),
  CONSTRAINT "bundles_price_check" CHECK (price_minor > 0),
  CONSTRAINT "bundles_validity_check" CHECK (valid_until > valid_from)
);
-- Create "brands" table
CREATE TABLE "brands" (
  "id" bigint NOT NULL GENERATED ALWAYS AS IDENTITY,
  "public_id" uuid NOT NULL DEFAULT gen_random_uuid(),
  "name" text NOT NULL,
  "is_active" boolean NOT NULL DEFAULT true,
  PRIMARY KEY ("id"),
  CONSTRAINT "brands_public_id_key" UNIQUE ("public_id"),
  CONSTRAINT "brands_name_check" CHECK (btrim(name) <> ''::text)
);
-- Create index "brands_name_uidx" to table: "brands"
CREATE UNIQUE INDEX "brands_name_uidx" ON "brands" ((lower(name)));
-- Create "categories" table
CREATE TABLE "categories" (
  "id" bigint NOT NULL GENERATED ALWAYS AS IDENTITY,
  "public_id" uuid NOT NULL DEFAULT gen_random_uuid(),
  "name" text NOT NULL,
  "is_active" boolean NOT NULL DEFAULT true,
  PRIMARY KEY ("id"),
  CONSTRAINT "categories_public_id_key" UNIQUE ("public_id"),
  CONSTRAINT "categories_name_check" CHECK (btrim(name) <> ''::text)
);
-- Create index "categories_name_uidx" to table: "categories"
CREATE UNIQUE INDEX "categories_name_uidx" ON "categories" ((lower(name)));
-- Create "tax_classes" table
CREATE TABLE "tax_classes" (
  "id" bigint NOT NULL GENERATED ALWAYS AS IDENTITY,
  "public_id" uuid NOT NULL DEFAULT gen_random_uuid(),
  "code" text NOT NULL,
  "name" text NOT NULL,
  "is_active" boolean NOT NULL DEFAULT true,
  PRIMARY KEY ("id"),
  CONSTRAINT "tax_classes_code_key" UNIQUE ("code"),
  CONSTRAINT "tax_classes_public_id_key" UNIQUE ("public_id")
);
-- Create "products" table
CREATE TABLE "products" (
  "id" bigint NOT NULL GENERATED ALWAYS AS IDENTITY,
  "public_id" uuid NOT NULL DEFAULT gen_random_uuid(),
  "category_id" bigint NOT NULL,
  "brand_id" bigint NULL,
  "tax_class_id" bigint NOT NULL,
  "name" text NOT NULL,
  "description" text NULL,
  "requires_customer" boolean NOT NULL DEFAULT false,
  "is_published" boolean NOT NULL DEFAULT false,
  "is_active" boolean NOT NULL DEFAULT true,
  "created_at" timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY ("id"),
  CONSTRAINT "products_public_id_key" UNIQUE ("public_id"),
  CONSTRAINT "products_brand_id_fkey" FOREIGN KEY ("brand_id") REFERENCES "brands" ("id") ON UPDATE NO ACTION ON DELETE RESTRICT,
  CONSTRAINT "products_category_id_fkey" FOREIGN KEY ("category_id") REFERENCES "categories" ("id") ON UPDATE NO ACTION ON DELETE RESTRICT,
  CONSTRAINT "products_tax_class_id_fkey" FOREIGN KEY ("tax_class_id") REFERENCES "tax_classes" ("id") ON UPDATE NO ACTION ON DELETE RESTRICT,
  CONSTRAINT "products_name_check" CHECK (btrim(name) <> ''::text)
);
-- Create index "products_published_idx" to table: "products"
CREATE INDEX "products_published_idx" ON "products" ("category_id", "name") WHERE (is_published AND is_active);
-- Create "product_variants" table
CREATE TABLE "product_variants" (
  "id" bigint NOT NULL GENERATED ALWAYS AS IDENTITY,
  "public_id" uuid NOT NULL DEFAULT gen_random_uuid(),
  "product_id" bigint NOT NULL,
  "sku" text NOT NULL,
  "barcode" text NULL,
  "name" text NOT NULL,
  "condition" text NOT NULL DEFAULT 'new',
  "tracking" text NOT NULL,
  "warranty_days" integer NOT NULL DEFAULT 0,
  "is_active" boolean NOT NULL DEFAULT true,
  PRIMARY KEY ("id"),
  CONSTRAINT "product_variants_barcode_key" UNIQUE ("barcode"),
  CONSTRAINT "product_variants_id_tracking_key" UNIQUE ("id", "tracking"),
  CONSTRAINT "product_variants_public_id_key" UNIQUE ("public_id"),
  CONSTRAINT "product_variants_sku_key" UNIQUE ("sku"),
  CONSTRAINT "product_variants_product_id_fkey" FOREIGN KEY ("product_id") REFERENCES "products" ("id") ON UPDATE NO ACTION ON DELETE RESTRICT,
  CONSTRAINT "product_variants_barcode_check" CHECK (barcode ~ '^[!-~]{4,64}$'::text),
  CONSTRAINT "product_variants_condition_check" CHECK (condition = ANY (ARRAY['new'::text, 'open_box'::text])),
  CONSTRAINT "product_variants_open_box_check" CHECK ((condition = 'new'::text) OR ((tracking = 'unit'::text) AND (warranty_days = 0))),
  CONSTRAINT "product_variants_sku_check" CHECK (sku ~ '^[A-Z0-9][A-Z0-9._-]{0,39}$'::text),
  CONSTRAINT "product_variants_tracking_check" CHECK (tracking = ANY (ARRAY['unit'::text, 'quantity'::text, 'none'::text])),
  CONSTRAINT "product_variants_warranty_days_check" CHECK (warranty_days >= 0)
);
-- Create index "product_variants_product_idx" to table: "product_variants"
CREATE INDEX "product_variants_product_idx" ON "product_variants" ("product_id");
-- Create "bundle_items" table
CREATE TABLE "bundle_items" (
  "bundle_id" bigint NOT NULL,
  "product_variant_id" bigint NOT NULL,
  "quantity" integer NOT NULL,
  PRIMARY KEY ("bundle_id", "product_variant_id"),
  CONSTRAINT "bundle_items_bundle_id_fkey" FOREIGN KEY ("bundle_id") REFERENCES "bundles" ("id") ON UPDATE NO ACTION ON DELETE RESTRICT,
  CONSTRAINT "bundle_items_product_variant_id_fkey" FOREIGN KEY ("product_variant_id") REFERENCES "product_variants" ("id") ON UPDATE NO ACTION ON DELETE RESTRICT,
  CONSTRAINT "bundle_items_quantity_check" CHECK (quantity > 0)
);
-- Create "cash_movement_reasons" table
CREATE TABLE "cash_movement_reasons" (
  "id" bigint NOT NULL GENERATED ALWAYS AS IDENTITY,
  "public_id" uuid NOT NULL DEFAULT gen_random_uuid(),
  "code" text NOT NULL,
  "name" text NOT NULL,
  "is_active" boolean NOT NULL DEFAULT true,
  PRIMARY KEY ("id"),
  CONSTRAINT "cash_movement_reasons_code_key" UNIQUE ("code"),
  CONSTRAINT "cash_movement_reasons_public_id_key" UNIQUE ("public_id")
);
-- Create "cash_registers" table
CREATE TABLE "cash_registers" (
  "id" bigint NOT NULL GENERATED ALWAYS AS IDENTITY,
  "public_id" uuid NOT NULL DEFAULT gen_random_uuid(),
  "branch_id" bigint NOT NULL,
  "name" text NOT NULL,
  "is_active" boolean NOT NULL DEFAULT true,
  PRIMARY KEY ("id"),
  CONSTRAINT "cash_registers_branch_id_id_key" UNIQUE ("branch_id", "id"),
  CONSTRAINT "cash_registers_branch_id_name_key" UNIQUE ("branch_id", "name"),
  CONSTRAINT "cash_registers_public_id_key" UNIQUE ("public_id"),
  CONSTRAINT "cash_registers_branch_id_fkey" FOREIGN KEY ("branch_id") REFERENCES "branches" ("id") ON UPDATE NO ACTION ON DELETE RESTRICT,
  CONSTRAINT "cash_registers_name_check" CHECK (btrim(name) <> ''::text)
);
-- Create "cash_shifts" table
CREATE TABLE "cash_shifts" (
  "id" bigint NOT NULL GENERATED ALWAYS AS IDENTITY,
  "public_id" uuid NOT NULL DEFAULT gen_random_uuid(),
  "branch_id" bigint NOT NULL,
  "cash_register_id" bigint NOT NULL,
  "business_date" date NOT NULL,
  "status" text NOT NULL DEFAULT 'open',
  "currency_code" text NOT NULL DEFAULT 'USD',
  "opening_minor" bigint NOT NULL,
  "opened_by_id" bigint NOT NULL,
  "opened_at" timestamptz NOT NULL,
  "counted_minor" bigint NULL,
  "expected_minor" bigint NULL,
  "closed_by_id" bigint NULL,
  "closed_at" timestamptz NULL,
  "reviewed_by_id" bigint NULL,
  "reviewed_at" timestamptz NULL,
  "review_note" text NULL,
  PRIMARY KEY ("id"),
  CONSTRAINT "cash_shifts_branch_id_id_key" UNIQUE ("branch_id", "id"),
  CONSTRAINT "cash_shifts_public_id_key" UNIQUE ("public_id"),
  CONSTRAINT "cash_shifts_branch_id_cash_register_id_fkey" FOREIGN KEY ("branch_id", "cash_register_id") REFERENCES "cash_registers" ("branch_id", "id") ON UPDATE NO ACTION ON DELETE RESTRICT,
  CONSTRAINT "cash_shifts_branch_id_fkey" FOREIGN KEY ("branch_id") REFERENCES "branches" ("id") ON UPDATE NO ACTION ON DELETE RESTRICT,
  CONSTRAINT "cash_shifts_closed_by_id_fkey" FOREIGN KEY ("closed_by_id") REFERENCES "employees" ("id") ON UPDATE NO ACTION ON DELETE RESTRICT,
  CONSTRAINT "cash_shifts_opened_by_id_fkey" FOREIGN KEY ("opened_by_id") REFERENCES "employees" ("id") ON UPDATE NO ACTION ON DELETE RESTRICT,
  CONSTRAINT "cash_shifts_reviewed_by_id_fkey" FOREIGN KEY ("reviewed_by_id") REFERENCES "employees" ("id") ON UPDATE NO ACTION ON DELETE RESTRICT,
  CONSTRAINT "cash_shifts_amounts_check" CHECK ((opening_minor >= 0) AND (counted_minor >= 0)),
  CONSTRAINT "cash_shifts_chronology_check" CHECK (closed_at >= opened_at),
  CONSTRAINT "cash_shifts_closed_check" CHECK (((status = 'closed'::text) = (closed_at IS NOT NULL)) AND ((closed_at IS NULL) = (closed_by_id IS NULL)) AND ((closed_at IS NULL) = (expected_minor IS NULL))),
  CONSTRAINT "cash_shifts_counted_check" CHECK ((status = 'open'::text) OR (counted_minor IS NOT NULL)),
  CONSTRAINT "cash_shifts_currency_check" CHECK (currency_code = 'USD'::text),
  CONSTRAINT "cash_shifts_public_id_v4_check" CHECK (NOT (uuid_extract_version(public_id) IS DISTINCT FROM 4)),
  CONSTRAINT "cash_shifts_reviewed_check" CHECK (((reviewed_at IS NULL) = (reviewed_by_id IS NULL)) AND ((reviewed_at IS NULL) OR (status = 'closed'::text))),
  CONSTRAINT "cash_shifts_status_check" CHECK (status = ANY (ARRAY['open'::text, 'closing'::text, 'closed'::text]))
);
-- Create index "cash_shifts_branch_history_idx" to table: "cash_shifts"
CREATE INDEX "cash_shifts_branch_history_idx" ON "cash_shifts" ("branch_id", "opened_at" DESC, "id" DESC);
-- Create index "cash_shifts_one_open_per_register_uidx" to table: "cash_shifts"
CREATE UNIQUE INDEX "cash_shifts_one_open_per_register_uidx" ON "cash_shifts" ("cash_register_id") WHERE (status <> 'closed'::text);
-- Create "cash_movements" table
CREATE TABLE "cash_movements" (
  "id" bigint NOT NULL GENERATED ALWAYS AS IDENTITY,
  "cash_shift_id" bigint NOT NULL,
  "operation_record_id" bigint NOT NULL,
  "kind" text NOT NULL,
  "amount_minor" bigint NOT NULL,
  "cash_movement_reason_id" bigint NULL,
  "note" text NULL,
  "occurred_at" timestamptz NOT NULL,
  "created_at" timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY ("id"),
  CONSTRAINT "cash_movements_operation_record_id_kind_key" UNIQUE ("operation_record_id", "kind"),
  CONSTRAINT "cash_movements_cash_movement_reason_id_fkey" FOREIGN KEY ("cash_movement_reason_id") REFERENCES "cash_movement_reasons" ("id") ON UPDATE NO ACTION ON DELETE RESTRICT,
  CONSTRAINT "cash_movements_cash_shift_id_fkey" FOREIGN KEY ("cash_shift_id") REFERENCES "cash_shifts" ("id") ON UPDATE NO ACTION ON DELETE RESTRICT,
  CONSTRAINT "cash_movements_operation_record_id_fkey" FOREIGN KEY ("operation_record_id") REFERENCES "operations" ("id") ON UPDATE NO ACTION ON DELETE RESTRICT,
  CONSTRAINT "cash_movements_kind_check" CHECK (kind = ANY (ARRAY['sale'::text, 'order_payment'::text, 'refund'::text, 'deposit'::text, 'withdrawal'::text])),
  CONSTRAINT "cash_movements_reason_check" CHECK ((kind = ANY (ARRAY['deposit'::text, 'withdrawal'::text])) = (cash_movement_reason_id IS NOT NULL)),
  CONSTRAINT "cash_movements_sign_check" CHECK (
CASE
    WHEN (kind = ANY (ARRAY['refund'::text, 'withdrawal'::text])) THEN (amount_minor < 0)
    ELSE (amount_minor > 0)
END)
);
-- Create index "cash_movements_shift_idx" to table: "cash_movements"
CREATE INDEX "cash_movements_shift_idx" ON "cash_movements" ("cash_shift_id", "id");
-- Create "employee_branches" table
CREATE TABLE "employee_branches" (
  "employee_id" bigint NOT NULL,
  "branch_id" bigint NOT NULL,
  "role" text NOT NULL,
  PRIMARY KEY ("employee_id", "branch_id"),
  CONSTRAINT "employee_branches_branch_id_fkey" FOREIGN KEY ("branch_id") REFERENCES "branches" ("id") ON UPDATE NO ACTION ON DELETE RESTRICT,
  CONSTRAINT "employee_branches_employee_id_fkey" FOREIGN KEY ("employee_id") REFERENCES "employees" ("id") ON UPDATE NO ACTION ON DELETE RESTRICT,
  CONSTRAINT "employee_branches_role_check" CHECK (role = ANY (ARRAY['cashier'::text, 'seller'::text]))
);
-- Create index "employee_branches_branch_idx" to table: "employee_branches"
CREATE INDEX "employee_branches_branch_idx" ON "employee_branches" ("branch_id");
-- Create "stock_locations" table
CREATE TABLE "stock_locations" (
  "id" bigint NOT NULL GENERATED ALWAYS AS IDENTITY,
  "public_id" uuid NOT NULL DEFAULT gen_random_uuid(),
  "branch_id" bigint NOT NULL,
  "kind" text NOT NULL,
  PRIMARY KEY ("id"),
  CONSTRAINT "stock_locations_branch_id_kind_key" UNIQUE ("branch_id", "kind"),
  CONSTRAINT "stock_locations_public_id_key" UNIQUE ("public_id"),
  CONSTRAINT "stock_locations_branch_id_fkey" FOREIGN KEY ("branch_id") REFERENCES "branches" ("id") ON UPDATE NO ACTION ON DELETE RESTRICT,
  CONSTRAINT "stock_locations_kind_check" CHECK (kind = ANY (ARRAY['sellable'::text, 'inspection'::text]))
);
-- Create "inventory_balances" table
CREATE TABLE "inventory_balances" (
  "location_id" bigint NOT NULL,
  "product_variant_id" bigint NOT NULL,
  "tracking" text NOT NULL DEFAULT 'quantity',
  "on_hand" integer NOT NULL DEFAULT 0,
  "reserved" integer NOT NULL DEFAULT 0,
  PRIMARY KEY ("location_id", "product_variant_id"),
  CONSTRAINT "inventory_balances_location_id_fkey" FOREIGN KEY ("location_id") REFERENCES "stock_locations" ("id") ON UPDATE NO ACTION ON DELETE RESTRICT,
  CONSTRAINT "inventory_balances_product_variant_id_tracking_fkey" FOREIGN KEY ("product_variant_id", "tracking") REFERENCES "product_variants" ("id", "tracking") ON UPDATE NO ACTION ON DELETE RESTRICT,
  CONSTRAINT "inventory_balances_on_hand_check" CHECK (on_hand >= 0),
  CONSTRAINT "inventory_balances_reserved_check" CHECK ((reserved >= 0) AND (reserved <= on_hand)),
  CONSTRAINT "inventory_balances_tracking_check" CHECK (tracking = 'quantity'::text)
);
-- Create index "inventory_balances_variant_idx" to table: "inventory_balances"
CREATE INDEX "inventory_balances_variant_idx" ON "inventory_balances" ("product_variant_id");
-- Create "inventory_discrepancies" table
CREATE TABLE "inventory_discrepancies" (
  "id" bigint NOT NULL GENERATED ALWAYS AS IDENTITY,
  "public_id" uuid NOT NULL DEFAULT gen_random_uuid(),
  "operation_record_id" bigint NOT NULL,
  "location_id" bigint NOT NULL,
  "product_variant_id" bigint NOT NULL,
  "imei" text NULL,
  "missing_quantity" integer NOT NULL,
  "resolved_at" timestamptz NULL,
  "resolved_by_id" bigint NULL,
  "resolution_note" text NULL,
  "created_at" timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY ("id"),
  CONSTRAINT "inventory_discrepancies_effect_key" UNIQUE NULLS NOT DISTINCT ("operation_record_id", "product_variant_id", "imei"),
  CONSTRAINT "inventory_discrepancies_public_id_key" UNIQUE ("public_id"),
  CONSTRAINT "inventory_discrepancies_location_id_fkey" FOREIGN KEY ("location_id") REFERENCES "stock_locations" ("id") ON UPDATE NO ACTION ON DELETE RESTRICT,
  CONSTRAINT "inventory_discrepancies_operation_record_id_fkey" FOREIGN KEY ("operation_record_id") REFERENCES "operations" ("id") ON UPDATE NO ACTION ON DELETE RESTRICT,
  CONSTRAINT "inventory_discrepancies_product_variant_id_fkey" FOREIGN KEY ("product_variant_id") REFERENCES "product_variants" ("id") ON UPDATE NO ACTION ON DELETE RESTRICT,
  CONSTRAINT "inventory_discrepancies_resolved_by_id_fkey" FOREIGN KEY ("resolved_by_id") REFERENCES "employees" ("id") ON UPDATE NO ACTION ON DELETE RESTRICT,
  CONSTRAINT "inventory_discrepancies_missing_quantity_check" CHECK (missing_quantity > 0),
  CONSTRAINT "inventory_discrepancies_resolution_check" CHECK (((resolved_at IS NULL) = (resolved_by_id IS NULL)) AND ((resolved_at IS NULL) = (resolution_note IS NULL)))
);
-- Create index "inventory_discrepancies_open_idx" to table: "inventory_discrepancies"
CREATE INDEX "inventory_discrepancies_open_idx" ON "inventory_discrepancies" ("created_at", "id") WHERE (resolved_at IS NULL);
-- Create "adjustment_reasons" table
CREATE TABLE "adjustment_reasons" (
  "id" bigint NOT NULL GENERATED ALWAYS AS IDENTITY,
  "public_id" uuid NOT NULL DEFAULT gen_random_uuid(),
  "code" text NOT NULL,
  "name" text NOT NULL,
  "is_active" boolean NOT NULL DEFAULT true,
  PRIMARY KEY ("id"),
  CONSTRAINT "adjustment_reasons_code_key" UNIQUE ("code"),
  CONSTRAINT "adjustment_reasons_public_id_key" UNIQUE ("public_id")
);
-- Create "inventory_units" table
CREATE TABLE "inventory_units" (
  "id" bigint NOT NULL GENERATED ALWAYS AS IDENTITY,
  "public_id" uuid NOT NULL DEFAULT gen_random_uuid(),
  "product_variant_id" bigint NOT NULL,
  "tracking" text NOT NULL DEFAULT 'unit',
  "location_id" bigint NOT NULL,
  "status" text NOT NULL DEFAULT 'in_stock',
  "price_minor" bigint NULL,
  "unit_cost" numeric(14,4) NULL,
  "note" text NULL,
  "created_at" timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY ("id"),
  CONSTRAINT "inventory_units_id_product_variant_id_key" UNIQUE ("id", "product_variant_id"),
  CONSTRAINT "inventory_units_public_id_key" UNIQUE ("public_id"),
  CONSTRAINT "inventory_units_location_id_fkey" FOREIGN KEY ("location_id") REFERENCES "stock_locations" ("id") ON UPDATE NO ACTION ON DELETE RESTRICT,
  CONSTRAINT "inventory_units_product_variant_id_tracking_fkey" FOREIGN KEY ("product_variant_id", "tracking") REFERENCES "product_variants" ("id", "tracking") ON UPDATE NO ACTION ON DELETE RESTRICT,
  CONSTRAINT "inventory_units_price_check" CHECK (price_minor > 0),
  CONSTRAINT "inventory_units_status_check" CHECK (status = ANY (ARRAY['in_stock'::text, 'reserved'::text, 'in_transit'::text, 'sold'::text, 'removed'::text])),
  CONSTRAINT "inventory_units_tracking_check" CHECK (tracking = 'unit'::text),
  CONSTRAINT "inventory_units_unit_cost_check" CHECK (unit_cost >= (0)::numeric)
);
-- Create index "inventory_units_in_stock_idx" to table: "inventory_units"
CREATE INDEX "inventory_units_in_stock_idx" ON "inventory_units" ("product_variant_id", "location_id") WHERE (status = 'in_stock'::text);
-- Create "inventory_movements" table
CREATE TABLE "inventory_movements" (
  "id" bigint NOT NULL GENERATED ALWAYS AS IDENTITY,
  "operation_record_id" bigint NOT NULL,
  "location_id" bigint NOT NULL,
  "product_variant_id" bigint NOT NULL,
  "inventory_unit_id" bigint NULL,
  "kind" text NOT NULL,
  "quantity" integer NOT NULL,
  "adjustment_reason_id" bigint NULL,
  "note" text NULL,
  "occurred_at" timestamptz NOT NULL,
  "created_at" timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY ("id"),
  CONSTRAINT "inventory_movements_effect_key" UNIQUE NULLS NOT DISTINCT ("operation_record_id", "location_id", "product_variant_id", "inventory_unit_id", "kind"),
  CONSTRAINT "inventory_movements_adjustment_reason_id_fkey" FOREIGN KEY ("adjustment_reason_id") REFERENCES "adjustment_reasons" ("id") ON UPDATE NO ACTION ON DELETE RESTRICT,
  CONSTRAINT "inventory_movements_inventory_unit_id_product_variant_id_fkey" FOREIGN KEY ("inventory_unit_id", "product_variant_id") REFERENCES "inventory_units" ("id", "product_variant_id") ON UPDATE NO ACTION ON DELETE RESTRICT,
  CONSTRAINT "inventory_movements_location_id_fkey" FOREIGN KEY ("location_id") REFERENCES "stock_locations" ("id") ON UPDATE NO ACTION ON DELETE RESTRICT,
  CONSTRAINT "inventory_movements_operation_record_id_fkey" FOREIGN KEY ("operation_record_id") REFERENCES "operations" ("id") ON UPDATE NO ACTION ON DELETE RESTRICT,
  CONSTRAINT "inventory_movements_product_variant_id_fkey" FOREIGN KEY ("product_variant_id") REFERENCES "product_variants" ("id") ON UPDATE NO ACTION ON DELETE RESTRICT,
  CONSTRAINT "inventory_movements_kind_check" CHECK (kind = ANY (ARRAY['opening'::text, 'purchase'::text, 'sale'::text, 'sale_return'::text, 'transfer_out'::text, 'transfer_in'::text, 'relocation'::text, 'adjustment'::text])),
  CONSTRAINT "inventory_movements_quantity_check" CHECK ((quantity <> 0) AND ((inventory_unit_id IS NULL) OR (abs(quantity) = 1))),
  CONSTRAINT "inventory_movements_reason_check" CHECK ((kind = 'adjustment'::text) = (adjustment_reason_id IS NOT NULL)),
  CONSTRAINT "inventory_movements_sign_check" CHECK (
CASE
    WHEN (kind = ANY (ARRAY['sale'::text, 'transfer_out'::text])) THEN (quantity < 0)
    WHEN (kind = ANY (ARRAY['opening'::text, 'purchase'::text, 'sale_return'::text, 'transfer_in'::text])) THEN (quantity > 0)
    ELSE true
END)
);
-- Create index "inventory_movements_stock_idx" to table: "inventory_movements"
CREATE INDEX "inventory_movements_stock_idx" ON "inventory_movements" ("location_id", "product_variant_id", "id");
-- Create index "inventory_movements_unit_idx" to table: "inventory_movements"
CREATE INDEX "inventory_movements_unit_idx" ON "inventory_movements" ("inventory_unit_id", "id") WHERE (inventory_unit_id IS NOT NULL);
-- Create "inventory_unit_imeis" table
CREATE TABLE "inventory_unit_imeis" (
  "imei" text NOT NULL,
  "inventory_unit_id" bigint NOT NULL,
  "slot" smallint NOT NULL,
  PRIMARY KEY ("imei"),
  CONSTRAINT "inventory_unit_imeis_inventory_unit_id_slot_key" UNIQUE ("inventory_unit_id", "slot"),
  CONSTRAINT "inventory_unit_imeis_inventory_unit_id_fkey" FOREIGN KEY ("inventory_unit_id") REFERENCES "inventory_units" ("id") ON UPDATE NO ACTION ON DELETE RESTRICT,
  CONSTRAINT "inventory_unit_imeis_imei_check" CHECK (imei ~ '^[0-9]{15}$'::text),
  CONSTRAINT "inventory_unit_imeis_slot_check" CHECK (slot = ANY (ARRAY[1, 2]))
);
-- Create "outbox_events" table
CREATE TABLE "outbox_events" (
  "id" bigint NOT NULL GENERATED ALWAYS AS IDENTITY,
  "public_id" uuid NOT NULL DEFAULT gen_random_uuid(),
  "type" text NOT NULL,
  "branch_id" bigint NULL,
  "entity_type" text NOT NULL,
  "entity_public_id" uuid NOT NULL,
  "payload" jsonb NOT NULL,
  "created_at" timestamptz NOT NULL DEFAULT now(),
  "processed_at" timestamptz NULL,
  PRIMARY KEY ("id"),
  CONSTRAINT "outbox_events_public_id_key" UNIQUE ("public_id"),
  CONSTRAINT "outbox_events_branch_id_fkey" FOREIGN KEY ("branch_id") REFERENCES "branches" ("id") ON UPDATE NO ACTION ON DELETE RESTRICT,
  CONSTRAINT "outbox_events_type_check" CHECK (type ~ '^[a-z_]+\.[a-z_]+\.v[0-9]+$'::text)
);
-- Create index "outbox_events_pending_idx" to table: "outbox_events"
CREATE INDEX "outbox_events_pending_idx" ON "outbox_events" ("id") WHERE (processed_at IS NULL);
-- Create "outbox_deliveries" table
CREATE TABLE "outbox_deliveries" (
  "id" bigint NOT NULL GENERATED ALWAYS AS IDENTITY,
  "outbox_event_id" bigint NOT NULL,
  "destination" text NOT NULL,
  "status" text NOT NULL DEFAULT 'pending',
  "attempts" integer NOT NULL DEFAULT 0,
  "next_attempt_at" timestamptz NOT NULL DEFAULT now(),
  "claim_token" uuid NULL,
  "claimed_until" timestamptz NULL,
  "last_error" text NULL,
  "created_at" timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY ("id"),
  CONSTRAINT "outbox_deliveries_outbox_event_id_destination_key" UNIQUE ("outbox_event_id", "destination"),
  CONSTRAINT "outbox_deliveries_outbox_event_id_fkey" FOREIGN KEY ("outbox_event_id") REFERENCES "outbox_events" ("id") ON UPDATE NO ACTION ON DELETE RESTRICT,
  CONSTRAINT "outbox_deliveries_attempts_check" CHECK (attempts >= 0),
  CONSTRAINT "outbox_deliveries_claim_check" CHECK (((status = 'claimed'::text) = (claim_token IS NOT NULL)) AND ((claim_token IS NULL) = (claimed_until IS NULL))),
  CONSTRAINT "outbox_deliveries_status_check" CHECK (status = ANY (ARRAY['pending'::text, 'claimed'::text, 'delivered'::text, 'needs_review'::text]))
);
-- Create index "outbox_deliveries_claimed_idx" to table: "outbox_deliveries"
CREATE INDEX "outbox_deliveries_claimed_idx" ON "outbox_deliveries" ("claimed_until") WHERE (status = 'claimed'::text);
-- Create index "outbox_deliveries_pending_idx" to table: "outbox_deliveries"
CREATE INDEX "outbox_deliveries_pending_idx" ON "outbox_deliveries" ("next_attempt_at", "id") WHERE (status = 'pending'::text);
-- Create "bank_accounts" table
CREATE TABLE "bank_accounts" (
  "id" bigint NOT NULL GENERATED ALWAYS AS IDENTITY,
  "public_id" uuid NOT NULL DEFAULT gen_random_uuid(),
  "name" text NOT NULL,
  "is_active" boolean NOT NULL DEFAULT true,
  PRIMARY KEY ("id"),
  CONSTRAINT "bank_accounts_name_key" UNIQUE ("name"),
  CONSTRAINT "bank_accounts_public_id_key" UNIQUE ("public_id"),
  CONSTRAINT "bank_accounts_name_check" CHECK (btrim(name) <> ''::text)
);
-- Create "payment_methods" table
CREATE TABLE "payment_methods" (
  "id" bigint NOT NULL GENERATED ALWAYS AS IDENTITY,
  "public_id" uuid NOT NULL DEFAULT gen_random_uuid(),
  "code" text NOT NULL,
  "name" text NOT NULL,
  "kind" text NOT NULL,
  "is_active" boolean NOT NULL DEFAULT true,
  PRIMARY KEY ("id"),
  CONSTRAINT "payment_methods_code_key" UNIQUE ("code"),
  CONSTRAINT "payment_methods_id_kind_key" UNIQUE ("id", "kind"),
  CONSTRAINT "payment_methods_public_id_key" UNIQUE ("public_id"),
  CONSTRAINT "payment_methods_kind_check" CHECK (kind = ANY (ARRAY['cash'::text, 'transfer'::text, 'exchange'::text]))
);
-- Create "customers" table
CREATE TABLE "customers" (
  "id" bigint NOT NULL GENERATED ALWAYS AS IDENTITY,
  "public_id" uuid NOT NULL DEFAULT gen_random_uuid(),
  "full_name" text NOT NULL,
  "id_type" text NOT NULL,
  "id_number" text NOT NULL,
  "phone" text NULL,
  "email" text NULL,
  "is_active" boolean NOT NULL DEFAULT true,
  "created_at" timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY ("id"),
  CONSTRAINT "customers_id_type_id_number_key" UNIQUE ("id_type", "id_number"),
  CONSTRAINT "customers_public_id_key" UNIQUE ("public_id"),
  CONSTRAINT "customers_full_name_check" CHECK (btrim(full_name) <> ''::text),
  CONSTRAINT "customers_id_number_check" CHECK (
CASE id_type
    WHEN 'cedula'::text THEN (id_number ~ '^[0-9]{10}$'::text)
    WHEN 'ruc'::text THEN (id_number ~ '^[0-9]{13}$'::text)
    ELSE (id_number ~ '^[A-Z0-9]{4,20}$'::text)
END),
  CONSTRAINT "customers_id_type_check" CHECK (id_type = ANY (ARRAY['cedula'::text, 'ruc'::text, 'passport'::text]))
);
-- Create index "customers_phone_idx" to table: "customers"
CREATE INDEX "customers_phone_idx" ON "customers" ("phone");
-- Create "sales" table
CREATE TABLE "sales" (
  "id" bigint NOT NULL GENERATED ALWAYS AS IDENTITY,
  "public_id" uuid NOT NULL DEFAULT gen_random_uuid(),
  "branch_id" bigint NOT NULL,
  "cash_shift_id" bigint NOT NULL,
  "device_id" bigint NOT NULL,
  "sold_by_id" bigint NOT NULL,
  "customer_id" bigint NULL,
  "status" text NOT NULL DEFAULT 'pending',
  "operation_record_id" bigint NULL,
  "receipt_number" text NULL,
  "currency_code" text NOT NULL DEFAULT 'USD',
  "net_minor" bigint NOT NULL,
  "tax_minor" bigint NOT NULL,
  "total_minor" bigint NOT NULL,
  "is_offline" boolean NOT NULL DEFAULT false,
  "occurred_at" timestamptz NOT NULL,
  "created_at" timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY ("id"),
  CONSTRAINT "sales_branch_id_id_key" UNIQUE ("branch_id", "id"),
  CONSTRAINT "sales_operation_record_id_key" UNIQUE ("operation_record_id"),
  CONSTRAINT "sales_public_id_key" UNIQUE ("public_id"),
  CONSTRAINT "sales_receipt_number_key" UNIQUE ("receipt_number"),
  CONSTRAINT "sales_branch_id_cash_shift_id_fkey" FOREIGN KEY ("branch_id", "cash_shift_id") REFERENCES "cash_shifts" ("branch_id", "id") ON UPDATE NO ACTION ON DELETE RESTRICT,
  CONSTRAINT "sales_branch_id_fkey" FOREIGN KEY ("branch_id") REFERENCES "branches" ("id") ON UPDATE NO ACTION ON DELETE RESTRICT,
  CONSTRAINT "sales_customer_id_fkey" FOREIGN KEY ("customer_id") REFERENCES "customers" ("id") ON UPDATE NO ACTION ON DELETE RESTRICT,
  CONSTRAINT "sales_device_id_fkey" FOREIGN KEY ("device_id") REFERENCES "devices" ("id") ON UPDATE NO ACTION ON DELETE RESTRICT,
  CONSTRAINT "sales_operation_record_id_fkey" FOREIGN KEY ("operation_record_id") REFERENCES "operations" ("id") ON UPDATE NO ACTION ON DELETE RESTRICT,
  CONSTRAINT "sales_sold_by_id_fkey" FOREIGN KEY ("sold_by_id") REFERENCES "employees" ("id") ON UPDATE NO ACTION ON DELETE RESTRICT,
  CONSTRAINT "sales_confirmed_check" CHECK (((status = 'confirmed'::text) = (operation_record_id IS NOT NULL)) AND ((status = 'confirmed'::text) = (receipt_number IS NOT NULL))),
  CONSTRAINT "sales_currency_check" CHECK (currency_code = 'USD'::text),
  CONSTRAINT "sales_public_id_v4_check" CHECK (NOT (uuid_extract_version(public_id) IS DISTINCT FROM 4)),
  CONSTRAINT "sales_receipt_number_check" CHECK (receipt_number ~ '^[A-Z][A-Z0-9]{0,5}-[0-9]{6,}$'::text),
  CONSTRAINT "sales_status_check" CHECK (status = ANY (ARRAY['pending'::text, 'confirmed'::text, 'cancelled'::text])),
  CONSTRAINT "sales_totals_check" CHECK ((total_minor > 0) AND (net_minor >= 0) AND (tax_minor >= 0) AND ((net_minor + tax_minor) = total_minor))
);
-- Create index "sales_branch_history_idx" to table: "sales"
CREATE INDEX "sales_branch_history_idx" ON "sales" ("branch_id", "occurred_at" DESC, "id" DESC);
-- Create index "sales_customer_idx" to table: "sales"
CREATE INDEX "sales_customer_idx" ON "sales" ("customer_id", "occurred_at" DESC) WHERE (customer_id IS NOT NULL);
-- Create index "sales_pending_idx" to table: "sales"
CREATE INDEX "sales_pending_idx" ON "sales" ("branch_id", "occurred_at") WHERE (status = 'pending'::text);
-- Create index "sales_seller_history_idx" to table: "sales"
CREATE INDEX "sales_seller_history_idx" ON "sales" ("sold_by_id", "occurred_at" DESC, "id" DESC);
-- Create index "sales_shift_idx" to table: "sales"
CREATE INDEX "sales_shift_idx" ON "sales" ("branch_id", "cash_shift_id");
-- Create "return_reasons" table
CREATE TABLE "return_reasons" (
  "id" bigint NOT NULL GENERATED ALWAYS AS IDENTITY,
  "public_id" uuid NOT NULL DEFAULT gen_random_uuid(),
  "code" text NOT NULL,
  "name" text NOT NULL,
  "is_active" boolean NOT NULL DEFAULT true,
  PRIMARY KEY ("id"),
  CONSTRAINT "return_reasons_code_key" UNIQUE ("code"),
  CONSTRAINT "return_reasons_public_id_key" UNIQUE ("public_id")
);
-- Create "sale_returns" table
CREATE TABLE "sale_returns" (
  "id" bigint NOT NULL GENERATED ALWAYS AS IDENTITY,
  "public_id" uuid NOT NULL DEFAULT gen_random_uuid(),
  "branch_id" bigint NOT NULL,
  "sale_id" bigint NOT NULL,
  "cash_shift_id" bigint NOT NULL,
  "device_id" bigint NULL,
  "operation_record_id" bigint NOT NULL,
  "return_reason_id" bigint NOT NULL,
  "requested_by_id" bigint NOT NULL,
  "approved_by_id" bigint NOT NULL,
  "net_minor" bigint NOT NULL,
  "tax_minor" bigint NOT NULL,
  "total_minor" bigint NOT NULL,
  "note" text NULL,
  "occurred_at" timestamptz NOT NULL,
  "created_at" timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY ("id"),
  CONSTRAINT "sale_returns_id_sale_id_key" UNIQUE ("id", "sale_id"),
  CONSTRAINT "sale_returns_operation_record_id_key" UNIQUE ("operation_record_id"),
  CONSTRAINT "sale_returns_public_id_key" UNIQUE ("public_id"),
  CONSTRAINT "sale_returns_approved_by_id_fkey" FOREIGN KEY ("approved_by_id") REFERENCES "employees" ("id") ON UPDATE NO ACTION ON DELETE RESTRICT,
  CONSTRAINT "sale_returns_branch_id_cash_shift_id_fkey" FOREIGN KEY ("branch_id", "cash_shift_id") REFERENCES "cash_shifts" ("branch_id", "id") ON UPDATE NO ACTION ON DELETE RESTRICT,
  CONSTRAINT "sale_returns_branch_id_fkey" FOREIGN KEY ("branch_id") REFERENCES "branches" ("id") ON UPDATE NO ACTION ON DELETE RESTRICT,
  CONSTRAINT "sale_returns_branch_id_sale_id_fkey" FOREIGN KEY ("branch_id", "sale_id") REFERENCES "sales" ("branch_id", "id") ON UPDATE NO ACTION ON DELETE RESTRICT,
  CONSTRAINT "sale_returns_device_id_fkey" FOREIGN KEY ("device_id") REFERENCES "devices" ("id") ON UPDATE NO ACTION ON DELETE RESTRICT,
  CONSTRAINT "sale_returns_operation_record_id_fkey" FOREIGN KEY ("operation_record_id") REFERENCES "operations" ("id") ON UPDATE NO ACTION ON DELETE RESTRICT,
  CONSTRAINT "sale_returns_requested_by_id_fkey" FOREIGN KEY ("requested_by_id") REFERENCES "employees" ("id") ON UPDATE NO ACTION ON DELETE RESTRICT,
  CONSTRAINT "sale_returns_return_reason_id_fkey" FOREIGN KEY ("return_reason_id") REFERENCES "return_reasons" ("id") ON UPDATE NO ACTION ON DELETE RESTRICT,
  CONSTRAINT "sale_returns_totals_check" CHECK ((total_minor > 0) AND (net_minor >= 0) AND (tax_minor >= 0) AND ((net_minor + tax_minor) = total_minor))
);
-- Create index "sale_returns_sale_idx" to table: "sale_returns"
CREATE INDEX "sale_returns_sale_idx" ON "sale_returns" ("branch_id", "sale_id");
-- Create index "sale_returns_shift_idx" to table: "sale_returns"
CREATE INDEX "sale_returns_shift_idx" ON "sale_returns" ("branch_id", "cash_shift_id");
-- Create "stock_reservations" table
CREATE TABLE "stock_reservations" (
  "id" bigint NOT NULL GENERATED ALWAYS AS IDENTITY,
  "location_id" bigint NOT NULL,
  "product_variant_id" bigint NOT NULL,
  "inventory_unit_id" bigint NULL,
  "quantity" integer NOT NULL,
  "status" text NOT NULL DEFAULT 'active',
  "expires_at" timestamptz NULL,
  "created_at" timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY ("id"),
  CONSTRAINT "stock_reservations_inventory_unit_id_product_variant_id_fkey" FOREIGN KEY ("inventory_unit_id", "product_variant_id") REFERENCES "inventory_units" ("id", "product_variant_id") ON UPDATE NO ACTION ON DELETE RESTRICT,
  CONSTRAINT "stock_reservations_location_id_fkey" FOREIGN KEY ("location_id") REFERENCES "stock_locations" ("id") ON UPDATE NO ACTION ON DELETE RESTRICT,
  CONSTRAINT "stock_reservations_product_variant_id_fkey" FOREIGN KEY ("product_variant_id") REFERENCES "product_variants" ("id") ON UPDATE NO ACTION ON DELETE RESTRICT,
  CONSTRAINT "stock_reservations_quantity_check" CHECK ((quantity > 0) AND ((inventory_unit_id IS NULL) OR (quantity = 1))),
  CONSTRAINT "stock_reservations_status_check" CHECK (status = ANY (ARRAY['active'::text, 'consumed'::text, 'released'::text]))
);
-- Create index "stock_reservations_expiry_idx" to table: "stock_reservations"
CREATE INDEX "stock_reservations_expiry_idx" ON "stock_reservations" ("expires_at") WHERE (status = 'active'::text);
-- Create index "stock_reservations_one_active_per_unit_uidx" to table: "stock_reservations"
CREATE UNIQUE INDEX "stock_reservations_one_active_per_unit_uidx" ON "stock_reservations" ("inventory_unit_id") WHERE (status = 'active'::text);
-- Create "special_orders" table
CREATE TABLE "special_orders" (
  "id" bigint NOT NULL GENERATED ALWAYS AS IDENTITY,
  "public_id" uuid NOT NULL DEFAULT gen_random_uuid(),
  "branch_id" bigint NOT NULL,
  "cash_shift_id" bigint NOT NULL,
  "customer_id" bigint NOT NULL,
  "taken_by_id" bigint NOT NULL,
  "operation_record_id" bigint NOT NULL,
  "product_variant_id" bigint NULL,
  "description" text NOT NULL,
  "currency_code" text NOT NULL DEFAULT 'USD',
  "total_minor" bigint NOT NULL,
  "status" text NOT NULL DEFAULT 'requested',
  "stock_reservation_id" bigint NULL,
  "sale_id" bigint NULL,
  "expected_date" date NULL,
  "note" text NULL,
  "occurred_at" timestamptz NOT NULL,
  "created_at" timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY ("id"),
  CONSTRAINT "special_orders_operation_record_id_key" UNIQUE ("operation_record_id"),
  CONSTRAINT "special_orders_public_id_key" UNIQUE ("public_id"),
  CONSTRAINT "special_orders_sale_id_key" UNIQUE ("sale_id"),
  CONSTRAINT "special_orders_stock_reservation_id_key" UNIQUE ("stock_reservation_id"),
  CONSTRAINT "special_orders_branch_id_cash_shift_id_fkey" FOREIGN KEY ("branch_id", "cash_shift_id") REFERENCES "cash_shifts" ("branch_id", "id") ON UPDATE NO ACTION ON DELETE RESTRICT,
  CONSTRAINT "special_orders_branch_id_fkey" FOREIGN KEY ("branch_id") REFERENCES "branches" ("id") ON UPDATE NO ACTION ON DELETE RESTRICT,
  CONSTRAINT "special_orders_branch_id_sale_id_fkey" FOREIGN KEY ("branch_id", "sale_id") REFERENCES "sales" ("branch_id", "id") ON UPDATE NO ACTION ON DELETE RESTRICT,
  CONSTRAINT "special_orders_customer_id_fkey" FOREIGN KEY ("customer_id") REFERENCES "customers" ("id") ON UPDATE NO ACTION ON DELETE RESTRICT,
  CONSTRAINT "special_orders_operation_record_id_fkey" FOREIGN KEY ("operation_record_id") REFERENCES "operations" ("id") ON UPDATE NO ACTION ON DELETE RESTRICT,
  CONSTRAINT "special_orders_product_variant_id_fkey" FOREIGN KEY ("product_variant_id") REFERENCES "product_variants" ("id") ON UPDATE NO ACTION ON DELETE RESTRICT,
  CONSTRAINT "special_orders_stock_reservation_id_fkey" FOREIGN KEY ("stock_reservation_id") REFERENCES "stock_reservations" ("id") ON UPDATE NO ACTION ON DELETE RESTRICT,
  CONSTRAINT "special_orders_taken_by_id_fkey" FOREIGN KEY ("taken_by_id") REFERENCES "employees" ("id") ON UPDATE NO ACTION ON DELETE RESTRICT,
  CONSTRAINT "special_orders_arrived_check" CHECK ((status <> 'arrived'::text) OR (stock_reservation_id IS NOT NULL)),
  CONSTRAINT "special_orders_currency_check" CHECK (currency_code = 'USD'::text),
  CONSTRAINT "special_orders_delivered_check" CHECK ((status = 'delivered'::text) = (sale_id IS NOT NULL)),
  CONSTRAINT "special_orders_description_check" CHECK (btrim(description) <> ''::text),
  CONSTRAINT "special_orders_status_check" CHECK (status = ANY (ARRAY['requested'::text, 'arrived'::text, 'delivered'::text, 'cancelled'::text])),
  CONSTRAINT "special_orders_total_check" CHECK (total_minor > 0)
);
-- Create index "special_orders_customer_idx" to table: "special_orders"
CREATE INDEX "special_orders_customer_idx" ON "special_orders" ("customer_id");
-- Create index "special_orders_open_idx" to table: "special_orders"
CREATE INDEX "special_orders_open_idx" ON "special_orders" ("branch_id", "occurred_at") WHERE (status = ANY (ARRAY['requested'::text, 'arrived'::text]));
-- Create "payments" table
CREATE TABLE "payments" (
  "id" bigint NOT NULL GENERATED ALWAYS AS IDENTITY,
  "public_id" uuid NOT NULL DEFAULT gen_random_uuid(),
  "sale_id" bigint NULL,
  "special_order_id" bigint NULL,
  "payment_method_id" bigint NOT NULL,
  "method_kind" text NOT NULL,
  "status" text NOT NULL DEFAULT 'pending',
  "amount_minor" bigint NOT NULL,
  "tendered_minor" bigint NULL,
  "bank_account_id" bigint NULL,
  "reference" text NULL,
  "sale_return_id" bigint NULL,
  "refunded_minor" bigint NOT NULL DEFAULT 0,
  "confirmed_by_id" bigint NULL,
  "confirmed_at" timestamptz NULL,
  "created_at" timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY ("id"),
  CONSTRAINT "payments_public_id_key" UNIQUE ("public_id"),
  CONSTRAINT "payments_sale_return_id_key" UNIQUE ("sale_return_id"),
  CONSTRAINT "payments_bank_account_id_fkey" FOREIGN KEY ("bank_account_id") REFERENCES "bank_accounts" ("id") ON UPDATE NO ACTION ON DELETE RESTRICT,
  CONSTRAINT "payments_confirmed_by_id_fkey" FOREIGN KEY ("confirmed_by_id") REFERENCES "employees" ("id") ON UPDATE NO ACTION ON DELETE RESTRICT,
  CONSTRAINT "payments_payment_method_id_method_kind_fkey" FOREIGN KEY ("payment_method_id", "method_kind") REFERENCES "payment_methods" ("id", "kind") ON UPDATE NO ACTION ON DELETE RESTRICT,
  CONSTRAINT "payments_sale_id_fkey" FOREIGN KEY ("sale_id") REFERENCES "sales" ("id") ON UPDATE NO ACTION ON DELETE RESTRICT,
  CONSTRAINT "payments_sale_return_id_fkey" FOREIGN KEY ("sale_return_id") REFERENCES "sale_returns" ("id") ON UPDATE NO ACTION ON DELETE RESTRICT,
  CONSTRAINT "payments_special_order_id_fkey" FOREIGN KEY ("special_order_id") REFERENCES "special_orders" ("id") ON UPDATE NO ACTION ON DELETE RESTRICT,
  CONSTRAINT "payments_amount_check" CHECK (amount_minor > 0),
  CONSTRAINT "payments_cash_check" CHECK (((method_kind = 'cash'::text) = (tendered_minor IS NOT NULL)) AND ((tendered_minor IS NULL) OR (tendered_minor >= amount_minor))),
  CONSTRAINT "payments_confirmed_check" CHECK (((status = 'confirmed'::text) = (confirmed_at IS NOT NULL)) AND ((confirmed_at IS NULL) = (confirmed_by_id IS NULL)) AND ((status <> 'confirmed'::text) OR (method_kind <> 'transfer'::text) OR (reference IS NOT NULL))),
  CONSTRAINT "payments_exchange_check" CHECK ((method_kind = 'exchange'::text) = (sale_return_id IS NOT NULL)),
  CONSTRAINT "payments_reference_check" CHECK (reference ~ '^[A-Z0-9-]{3,40}$'::text),
  CONSTRAINT "payments_refunded_check" CHECK ((refunded_minor >= 0) AND (refunded_minor <= amount_minor)),
  CONSTRAINT "payments_status_check" CHECK (status = ANY (ARRAY['pending'::text, 'confirmed'::text, 'cancelled'::text])),
  CONSTRAINT "payments_target_check" CHECK (num_nonnulls(sale_id, special_order_id) >= 1),
  CONSTRAINT "payments_transfer_check" CHECK (((method_kind = 'transfer'::text) = (bank_account_id IS NOT NULL)) AND ((reference IS NULL) OR (method_kind = 'transfer'::text)))
);
-- Create index "payments_bank_reference_uidx" to table: "payments"
CREATE UNIQUE INDEX "payments_bank_reference_uidx" ON "payments" ("bank_account_id", "reference") WHERE (status <> 'cancelled'::text);
-- Create index "payments_sale_idx" to table: "payments"
CREATE INDEX "payments_sale_idx" ON "payments" ("sale_id");
-- Create index "payments_special_order_idx" to table: "payments"
CREATE INDEX "payments_special_order_idx" ON "payments" ("special_order_id") WHERE (special_order_id IS NOT NULL);
-- Create "payment_refunds" table
CREATE TABLE "payment_refunds" (
  "id" bigint NOT NULL GENERATED ALWAYS AS IDENTITY,
  "public_id" uuid NOT NULL DEFAULT gen_random_uuid(),
  "payment_id" bigint NOT NULL,
  "sale_return_id" bigint NULL,
  "special_order_id" bigint NULL,
  "payment_method_id" bigint NOT NULL,
  "method_kind" text NOT NULL,
  "amount_minor" bigint NOT NULL,
  "status" text NOT NULL DEFAULT 'pending',
  "reference" text NULL,
  "completed_by_id" bigint NULL,
  "completed_at" timestamptz NULL,
  "created_at" timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY ("id"),
  CONSTRAINT "payment_refunds_public_id_key" UNIQUE ("public_id"),
  CONSTRAINT "payment_refunds_completed_by_id_fkey" FOREIGN KEY ("completed_by_id") REFERENCES "employees" ("id") ON UPDATE NO ACTION ON DELETE RESTRICT,
  CONSTRAINT "payment_refunds_payment_id_fkey" FOREIGN KEY ("payment_id") REFERENCES "payments" ("id") ON UPDATE NO ACTION ON DELETE RESTRICT,
  CONSTRAINT "payment_refunds_payment_method_id_method_kind_fkey" FOREIGN KEY ("payment_method_id", "method_kind") REFERENCES "payment_methods" ("id", "kind") ON UPDATE NO ACTION ON DELETE RESTRICT,
  CONSTRAINT "payment_refunds_sale_return_id_fkey" FOREIGN KEY ("sale_return_id") REFERENCES "sale_returns" ("id") ON UPDATE NO ACTION ON DELETE RESTRICT,
  CONSTRAINT "payment_refunds_special_order_id_fkey" FOREIGN KEY ("special_order_id") REFERENCES "special_orders" ("id") ON UPDATE NO ACTION ON DELETE RESTRICT,
  CONSTRAINT "payment_refunds_amount_check" CHECK (amount_minor > 0),
  CONSTRAINT "payment_refunds_completed_check" CHECK (((status = 'completed'::text) = (completed_at IS NOT NULL)) AND ((completed_at IS NULL) = (completed_by_id IS NULL)) AND ((status <> 'completed'::text) OR (method_kind <> 'transfer'::text) OR (reference IS NOT NULL))),
  CONSTRAINT "payment_refunds_method_kind_check" CHECK (method_kind = ANY (ARRAY['cash'::text, 'transfer'::text])),
  CONSTRAINT "payment_refunds_source_check" CHECK (num_nonnulls(sale_return_id, special_order_id) = 1),
  CONSTRAINT "payment_refunds_status_check" CHECK (status = ANY (ARRAY['pending'::text, 'completed'::text]))
);
-- Create index "payment_refunds_payment_idx" to table: "payment_refunds"
CREATE INDEX "payment_refunds_payment_idx" ON "payment_refunds" ("payment_id");
-- Create index "payment_refunds_pending_idx" to table: "payment_refunds"
CREATE INDEX "payment_refunds_pending_idx" ON "payment_refunds" ("created_at", "id") WHERE (status = 'pending'::text);
-- Create index "payment_refunds_return_idx" to table: "payment_refunds"
CREATE INDEX "payment_refunds_return_idx" ON "payment_refunds" ("sale_return_id") WHERE (sale_return_id IS NOT NULL);
-- Create "variant_prices" table
CREATE TABLE "variant_prices" (
  "id" bigint NOT NULL GENERATED ALWAYS AS IDENTITY,
  "public_id" uuid NOT NULL DEFAULT gen_random_uuid(),
  "product_variant_id" bigint NOT NULL,
  "branch_id" bigint NULL,
  "kind" text NOT NULL,
  "price_minor" bigint NULL,
  "currency_code" text NOT NULL DEFAULT 'USD',
  "valid_from" timestamptz NOT NULL,
  "valid_until" timestamptz NULL,
  "created_by_id" bigint NOT NULL,
  "created_at" timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY ("id"),
  CONSTRAINT "variant_prices_public_id_key" UNIQUE ("public_id"),
  CONSTRAINT "variant_prices_start_key" UNIQUE NULLS NOT DISTINCT ("product_variant_id", "branch_id", "kind", "valid_from"),
  CONSTRAINT "variant_prices_branch_id_fkey" FOREIGN KEY ("branch_id") REFERENCES "branches" ("id") ON UPDATE NO ACTION ON DELETE RESTRICT,
  CONSTRAINT "variant_prices_created_by_id_fkey" FOREIGN KEY ("created_by_id") REFERENCES "employees" ("id") ON UPDATE NO ACTION ON DELETE RESTRICT,
  CONSTRAINT "variant_prices_product_variant_id_fkey" FOREIGN KEY ("product_variant_id") REFERENCES "product_variants" ("id") ON UPDATE NO ACTION ON DELETE RESTRICT,
  CONSTRAINT "variant_prices_currency_check" CHECK (currency_code = 'USD'::text),
  CONSTRAINT "variant_prices_kind_check" CHECK (kind = ANY (ARRAY['regular'::text, 'offer'::text])),
  CONSTRAINT "variant_prices_price_check" CHECK (price_minor > 0),
  CONSTRAINT "variant_prices_removal_check" CHECK ((price_minor IS NOT NULL) OR ((kind = 'regular'::text) AND (branch_id IS NOT NULL))),
  CONSTRAINT "variant_prices_validity_check" CHECK (((kind = 'offer'::text) = (valid_until IS NOT NULL)) AND (valid_until > valid_from))
);
-- Create "sale_lines" table
CREATE TABLE "sale_lines" (
  "sale_id" bigint NOT NULL,
  "line_no" integer NOT NULL,
  "product_variant_id" bigint NOT NULL,
  "tracking" text NOT NULL,
  "inventory_unit_id" bigint NULL,
  "imei" text NULL,
  "stock_reservation_id" bigint NULL,
  "bundle_id" bigint NULL,
  "variant_price_id" bigint NULL,
  "description" text NOT NULL,
  "warranty_days" integer NOT NULL,
  "tax_rate" numeric(5,4) NOT NULL,
  "quantity" integer NOT NULL,
  "unit_price_minor" bigint NOT NULL,
  "net_minor" bigint NOT NULL,
  "tax_minor" bigint NOT NULL,
  "total_minor" bigint NOT NULL,
  "returned_quantity" integer NOT NULL DEFAULT 0,
  "note" text NULL,
  PRIMARY KEY ("sale_id", "line_no"),
  CONSTRAINT "sale_lines_stock_reservation_id_key" UNIQUE ("stock_reservation_id"),
  CONSTRAINT "sale_lines_bundle_id_fkey" FOREIGN KEY ("bundle_id") REFERENCES "bundles" ("id") ON UPDATE NO ACTION ON DELETE RESTRICT,
  CONSTRAINT "sale_lines_inventory_unit_id_product_variant_id_fkey" FOREIGN KEY ("inventory_unit_id", "product_variant_id") REFERENCES "inventory_units" ("id", "product_variant_id") ON UPDATE NO ACTION ON DELETE RESTRICT,
  CONSTRAINT "sale_lines_product_variant_id_tracking_fkey" FOREIGN KEY ("product_variant_id", "tracking") REFERENCES "product_variants" ("id", "tracking") ON UPDATE NO ACTION ON DELETE RESTRICT,
  CONSTRAINT "sale_lines_sale_id_fkey" FOREIGN KEY ("sale_id") REFERENCES "sales" ("id") ON UPDATE NO ACTION ON DELETE RESTRICT,
  CONSTRAINT "sale_lines_stock_reservation_id_fkey" FOREIGN KEY ("stock_reservation_id") REFERENCES "stock_reservations" ("id") ON UPDATE NO ACTION ON DELETE RESTRICT,
  CONSTRAINT "sale_lines_variant_price_id_fkey" FOREIGN KEY ("variant_price_id") REFERENCES "variant_prices" ("id") ON UPDATE NO ACTION ON DELETE RESTRICT,
  CONSTRAINT "sale_lines_imei_check" CHECK (((tracking = 'unit'::text) = (imei IS NOT NULL)) AND ((inventory_unit_id IS NULL) OR (tracking = 'unit'::text))),
  CONSTRAINT "sale_lines_line_no_check" CHECK (line_no > 0),
  CONSTRAINT "sale_lines_no_discount_check" CHECK ((unit_price_minor > 0) AND ((bundle_id IS NOT NULL) OR (total_minor = (unit_price_minor * quantity)))),
  CONSTRAINT "sale_lines_quantity_check" CHECK ((quantity > 0) AND ((tracking <> 'unit'::text) OR (quantity = 1))),
  CONSTRAINT "sale_lines_returned_quantity_check" CHECK ((returned_quantity >= 0) AND (returned_quantity <= quantity)),
  CONSTRAINT "sale_lines_tax_rate_check" CHECK ((tax_rate >= (0)::numeric) AND (tax_rate < (1)::numeric)),
  CONSTRAINT "sale_lines_totals_check" CHECK ((total_minor > 0) AND (net_minor >= 0) AND (tax_minor >= 0) AND ((net_minor + tax_minor) = total_minor)),
  CONSTRAINT "sale_lines_warranty_days_check" CHECK (warranty_days >= 0)
);
-- Create index "sale_lines_imei_idx" to table: "sale_lines"
CREATE INDEX "sale_lines_imei_idx" ON "sale_lines" ("imei") WHERE (imei IS NOT NULL);
-- Create index "sale_lines_variant_sales_idx" to table: "sale_lines"
CREATE INDEX "sale_lines_variant_sales_idx" ON "sale_lines" ("product_variant_id", "sale_id");
-- Create "sale_line_costs" table
CREATE TABLE "sale_line_costs" (
  "sale_id" bigint NOT NULL,
  "line_no" integer NOT NULL,
  "unit_cost" numeric(14,4) NOT NULL,
  PRIMARY KEY ("sale_id", "line_no"),
  CONSTRAINT "sale_line_costs_sale_id_line_no_fkey" FOREIGN KEY ("sale_id", "line_no") REFERENCES "sale_lines" ("sale_id", "line_no") ON UPDATE NO ACTION ON DELETE RESTRICT,
  CONSTRAINT "sale_line_costs_unit_cost_check" CHECK (unit_cost >= (0)::numeric)
);
-- Create "sale_return_lines" table
CREATE TABLE "sale_return_lines" (
  "sale_return_id" bigint NOT NULL,
  "sale_id" bigint NOT NULL,
  "sale_line_no" integer NOT NULL,
  "location_id" bigint NULL,
  "quantity" integer NOT NULL,
  "net_minor" bigint NOT NULL,
  "tax_minor" bigint NOT NULL,
  "total_minor" bigint NOT NULL,
  PRIMARY KEY ("sale_return_id", "sale_line_no"),
  CONSTRAINT "sale_return_lines_location_id_fkey" FOREIGN KEY ("location_id") REFERENCES "stock_locations" ("id") ON UPDATE NO ACTION ON DELETE RESTRICT,
  CONSTRAINT "sale_return_lines_sale_id_sale_line_no_fkey" FOREIGN KEY ("sale_id", "sale_line_no") REFERENCES "sale_lines" ("sale_id", "line_no") ON UPDATE NO ACTION ON DELETE RESTRICT,
  CONSTRAINT "sale_return_lines_sale_return_id_sale_id_fkey" FOREIGN KEY ("sale_return_id", "sale_id") REFERENCES "sale_returns" ("id", "sale_id") ON UPDATE NO ACTION ON DELETE RESTRICT,
  CONSTRAINT "sale_return_lines_quantity_check" CHECK (quantity > 0),
  CONSTRAINT "sale_return_lines_totals_check" CHECK ((total_minor > 0) AND (net_minor >= 0) AND (tax_minor >= 0) AND ((net_minor + tax_minor) = total_minor))
);
-- Create index "sale_return_lines_sale_line_idx" to table: "sale_return_lines"
CREATE INDEX "sale_return_lines_sale_line_idx" ON "sale_return_lines" ("sale_id", "sale_line_no");
-- Create "sessions" table
CREATE TABLE "sessions" (
  "id" bigint NOT NULL GENERATED ALWAYS AS IDENTITY,
  "public_id" uuid NOT NULL DEFAULT gen_random_uuid(),
  "token_hash" bytea NOT NULL,
  "employee_id" bigint NOT NULL,
  "device_id" bigint NULL,
  "created_at" timestamptz NOT NULL DEFAULT now(),
  "last_used_at" timestamptz NOT NULL DEFAULT now(),
  "expires_at" timestamptz NOT NULL,
  "revoked_at" timestamptz NULL,
  PRIMARY KEY ("id"),
  CONSTRAINT "sessions_public_id_key" UNIQUE ("public_id"),
  CONSTRAINT "sessions_token_hash_key" UNIQUE ("token_hash"),
  CONSTRAINT "sessions_device_id_fkey" FOREIGN KEY ("device_id") REFERENCES "devices" ("id") ON UPDATE NO ACTION ON DELETE RESTRICT,
  CONSTRAINT "sessions_employee_id_fkey" FOREIGN KEY ("employee_id") REFERENCES "employees" ("id") ON UPDATE NO ACTION ON DELETE RESTRICT,
  CONSTRAINT "sessions_chronology_check" CHECK (expires_at > created_at),
  CONSTRAINT "sessions_token_hash_check" CHECK (octet_length(token_hash) = 32)
);
-- Create index "sessions_active_device_idx" to table: "sessions"
CREATE INDEX "sessions_active_device_idx" ON "sessions" ("device_id") WHERE (revoked_at IS NULL);
-- Create index "sessions_active_employee_idx" to table: "sessions"
CREATE INDEX "sessions_active_employee_idx" ON "sessions" ("employee_id") WHERE (revoked_at IS NULL);
-- Create "sync_changes" table
CREATE TABLE "sync_changes" (
  "id" bigint NOT NULL GENERATED ALWAYS AS IDENTITY,
  "branch_id" bigint NULL,
  "entity_type" text NOT NULL,
  "entity_public_id" uuid NOT NULL,
  "is_deleted" boolean NOT NULL DEFAULT false,
  "created_at" timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY ("id"),
  CONSTRAINT "sync_changes_branch_id_fkey" FOREIGN KEY ("branch_id") REFERENCES "branches" ("id") ON UPDATE NO ACTION ON DELETE RESTRICT
);
-- Create index "sync_changes_branch_idx" to table: "sync_changes"
CREATE INDEX "sync_changes_branch_idx" ON "sync_changes" ("branch_id", "id");
-- Create "sync_messages" table
CREATE TABLE "sync_messages" (
  "id" bigint NOT NULL GENERATED ALWAYS AS IDENTITY,
  "device_id" bigint NOT NULL,
  "sequence" bigint NOT NULL,
  "operation_id" uuid NOT NULL,
  "employee_id" bigint NOT NULL,
  "payload" jsonb NOT NULL,
  "fingerprint" bytea NOT NULL,
  "status" text NOT NULL DEFAULT 'received',
  "error_code" text NULL,
  "operation_record_id" bigint NULL,
  "occurred_at" timestamptz NOT NULL,
  "received_at" timestamptz NOT NULL DEFAULT now(),
  "processed_at" timestamptz NULL,
  PRIMARY KEY ("id"),
  CONSTRAINT "sync_messages_operation_record_id_key" UNIQUE ("operation_record_id"),
  CONSTRAINT "sync_messages_device_id_fkey" FOREIGN KEY ("device_id") REFERENCES "devices" ("id") ON UPDATE NO ACTION ON DELETE RESTRICT,
  CONSTRAINT "sync_messages_employee_id_fkey" FOREIGN KEY ("employee_id") REFERENCES "employees" ("id") ON UPDATE NO ACTION ON DELETE RESTRICT,
  CONSTRAINT "sync_messages_operation_record_id_fkey" FOREIGN KEY ("operation_record_id") REFERENCES "operations" ("id") ON UPDATE NO ACTION ON DELETE RESTRICT,
  CONSTRAINT "sync_messages_applied_check" CHECK ((status = 'applied'::text) = (operation_record_id IS NOT NULL)),
  CONSTRAINT "sync_messages_fingerprint_check" CHECK (octet_length(fingerprint) = 32),
  CONSTRAINT "sync_messages_sequence_check" CHECK (sequence > 0),
  CONSTRAINT "sync_messages_status_check" CHECK (status = ANY (ARRAY['received'::text, 'applied'::text, 'needs_review'::text, 'conflict'::text]))
);
-- Create index "sync_messages_device_sequence_uidx" to table: "sync_messages"
CREATE UNIQUE INDEX "sync_messages_device_sequence_uidx" ON "sync_messages" ("device_id", "sequence") WHERE (status <> 'conflict'::text);
-- Create index "sync_messages_review_idx" to table: "sync_messages"
CREATE INDEX "sync_messages_review_idx" ON "sync_messages" ("received_at", "id") WHERE (status = ANY (ARRAY['needs_review'::text, 'conflict'::text]));
-- Create "sync_progress" table
CREATE TABLE "sync_progress" (
  "device_id" bigint NOT NULL,
  "last_applied_sequence" bigint NOT NULL DEFAULT 0,
  "last_reported_sequence" bigint NOT NULL DEFAULT 0,
  "updated_at" timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY ("device_id"),
  CONSTRAINT "sync_progress_device_id_fkey" FOREIGN KEY ("device_id") REFERENCES "devices" ("id") ON UPDATE NO ACTION ON DELETE RESTRICT,
  CONSTRAINT "sync_progress_sequence_check" CHECK ((last_applied_sequence >= 0) AND (last_reported_sequence >= last_applied_sequence))
);
-- Create "tax_rates" table
CREATE TABLE "tax_rates" (
  "tax_class_id" bigint NOT NULL,
  "valid_from" date NOT NULL,
  "rate" numeric(5,4) NOT NULL,
  PRIMARY KEY ("tax_class_id", "valid_from"),
  CONSTRAINT "tax_rates_tax_class_id_fkey" FOREIGN KEY ("tax_class_id") REFERENCES "tax_classes" ("id") ON UPDATE NO ACTION ON DELETE RESTRICT,
  CONSTRAINT "tax_rates_rate_check" CHECK ((rate >= (0)::numeric) AND (rate < (1)::numeric))
);
-- Create "variant_costs" table
CREATE TABLE "variant_costs" (
  "product_variant_id" bigint NOT NULL,
  "unit_cost" numeric(14,4) NOT NULL,
  "updated_at" timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY ("product_variant_id"),
  CONSTRAINT "variant_costs_product_variant_id_fkey" FOREIGN KEY ("product_variant_id") REFERENCES "product_variants" ("id") ON UPDATE NO ACTION ON DELETE RESTRICT,
  CONSTRAINT "variant_costs_unit_cost_check" CHECK (unit_cost >= (0)::numeric)
);
