-- Modify "devices" table
ALTER TABLE "devices" ADD CONSTRAINT "devices_credential_hash_check" CHECK (octet_length(credential_hash) = 32);
-- Modify "inventory_discrepancies" table
ALTER TABLE "inventory_discrepancies" ADD CONSTRAINT "inventory_discrepancies_imei_check" CHECK (imei ~ '^[0-9]{15}$'::text);
-- Modify "payment_refunds" table
ALTER TABLE "payment_refunds" ADD CONSTRAINT "payment_refunds_reference_check" CHECK (reference ~ '^[A-Z0-9-]{3,40}$'::text);
-- Modify "payments" table
ALTER TABLE "payments" DROP CONSTRAINT "payments_sale_return_id_key";
-- Create index "payments_sale_return_uidx" to table: "payments"
CREATE UNIQUE INDEX "payments_sale_return_uidx" ON "payments" ("sale_return_id") WHERE (status <> 'cancelled'::text);
-- Modify "sale_lines" table
ALTER TABLE "sale_lines" ADD CONSTRAINT "sale_lines_imei_format_check" CHECK (imei ~ '^[0-9]{15}$'::text);
