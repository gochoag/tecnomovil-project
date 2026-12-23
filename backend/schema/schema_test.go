// Package schema_test comprueba las reglas que docs/modelo-datos.md atribuye a la base.
package schema_test

import (
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/gochoag/tecnomovil-project/backend/internal/platform/dbtest"
)

// shop son los id de una tienda con dos sucursales y una venta de USD 230: un celular de 225 y una mica de 5,
// pagados con una transferencia de 150 y 80 en efectivo.
type shop struct {
	centro, norte                 int64
	shelf, inspection             int64 // zonas de Centro
	pc, pcNorte                   int64
	ana, seller                   int64 // seller es el puesto Empleado
	saleOp, freeOp                int64 // freeOp aún no tiene efectos
	product                       int64
	mica, phone, otherPhone       int64
	unit, spareUnit               int64
	carla                         int64
	register, registerNorte       int64
	shift, shiftNorte             int64
	cash, transfer, bank          int64
	sale, pendingSale             int64
	cashPayment, transferPayment  int64
	pendingPayment, bundle, event int64
	saleReturn, returnReason      int64
	returnOp, orderOp             int64
	order, cashReason             int64
	topUp                         int64 // recarga, sin existencias
}

const (
	imei1         = "356000000000011"
	imei2         = "356000000000029"
	spareIMEI     = "356000000000037"
	newJob        = "INSERT INTO employee_branches (employee_id, branch_id, role_id) VALUES ($1, $2, $3)"
	newLine       = "INSERT INTO sale_lines (sale_id, line_no, product_variant_id, tracking, inventory_unit_id, imei, bundle_id, tax_rate, quantity, unit_price_minor, net_minor, tax_minor, total_minor, description, warranty_days) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, 'Prueba', 0)"
	newSale       = "INSERT INTO sales (branch_id, cash_shift_id, device_id, sold_by_id, net_minor, tax_minor, total_minor, occurred_at) VALUES ($1, $2, $3, $4, $5, $6, $7, now())"
	newShift      = "INSERT INTO cash_shifts (branch_id, cash_register_id, business_date, opening_minor, opened_by_id, opened_at) VALUES ($1, $2, '2026-12-22', 2000, $3, now())"
	newOp         = "INSERT INTO operations (operation_id, kind, branch_id, device_id, employee_id, fingerprint, occurred_at) VALUES ($1, 'sale.confirm', $2, $3, $4, sha256('x'), now())"
	newProduct    = "INSERT INTO products (category_id, tax_class_id, name, brand_id) SELECT c.id, t.id, $1, (SELECT id FROM brands WHERE name = $2) FROM categories c, tax_classes t WHERE c.name = 'Esquema' AND t.code = 'standard'"
	newVariant    = "INSERT INTO product_variants (product_id, sku, name, condition, tracking, warranty_days) VALUES ($1, $2, $2, $3, $4, $5)"
	newUnit       = "INSERT INTO inventory_units (product_variant_id, location_id) VALUES ($1, $2)"
	newMove       = "INSERT INTO inventory_movements (operation_record_id, location_id, product_variant_id, inventory_unit_id, kind, quantity, occurred_at) VALUES ($1, $2, $3, $4, $5, $6, now())"
	newReasoned   = "INSERT INTO cash_movements (cash_shift_id, operation_record_id, kind, amount_minor, cash_movement_reason_id, occurred_at) VALUES ($1, $2, $3, $4, $5, now())"
	newCash       = "INSERT INTO cash_movements (cash_shift_id, operation_record_id, kind, amount_minor, occurred_at) VALUES ($1, $2, $3, $4, now())"
	newPayment    = "INSERT INTO payments (sale_id, payment_method_id, method_kind, amount_minor, tendered_minor, bank_account_id, reference) VALUES ($1, $2, $3, $4, $5, $6, $7)"
	newExchange   = "INSERT INTO payments (sale_id, payment_method_id, method_kind, amount_minor, sale_return_id) SELECT $1, id, kind, 500, $2 FROM payment_methods WHERE code = 'exchange'"
	newRefund     = "INSERT INTO payment_refunds (payment_id, sale_return_id, special_order_id, payment_method_id, method_kind, amount_minor, status, reference, completed_by_id, completed_at) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, CASE $7 WHEN 'completed' THEN now() END)"
	newReturnLine = "INSERT INTO sale_return_lines (sale_return_id, sale_id, sale_line_no, quantity, net_minor, tax_minor, total_minor) VALUES ($1, $2, $3, 1, $4, $5, 500)"
	newReturn     = "INSERT INTO sale_returns (branch_id, sale_id, cash_shift_id, operation_record_id, return_reason_id, requested_by_id, approved_by_id, net_minor, tax_minor, total_minor, occurred_at) VALUES ($1, $2, $3, $4, $5, $6, $6, 435, 65, 500, now())"
	newMissing    = "INSERT INTO inventory_discrepancies (operation_record_id, location_id, product_variant_id, imei, missing_quantity) VALUES ($1, $2, $3, $4, 1)"
	newSync       = "INSERT INTO sync_messages (device_id, sequence, operation_id, employee_id, payload, fingerprint, status, occurred_at) VALUES ($1, 41, gen_random_uuid(), $2, '{}', sha256('x'), $3, now())"
	newPrice      = "INSERT INTO variant_prices (product_variant_id, branch_id, kind, price_minor, valid_from, valid_until, created_by_id) VALUES ($1, $2, $3, 500, '2026-12-01', $4, $5)"
	newBuyer      = "INSERT INTO customers (full_name, id_type, id_number) VALUES ('Prueba', $1, $2)"
	newReserve    = "INSERT INTO stock_reservations (location_id, product_variant_id, inventory_unit_id, quantity) VALUES ($1, $2, $3, 1)"
	newOrder      = "INSERT INTO special_orders (branch_id, cash_shift_id, customer_id, taken_by_id, operation_record_id, description, total_minor, status, occurred_at) VALUES ($1, $2, $3, $4, $5, 'iPhone 17', 90000, $6, now())"
)

func newShop(t *testing.T, tx pgx.Tx) shop {
	t.Helper()
	add := func(sql string, args ...any) (id int64) {
		t.Helper()
		if err := tx.QueryRow(t.Context(), sql+" RETURNING id", args...).Scan(&id); err != nil {
			t.Fatalf("%s: %v", sql, err)
		}
		return id
	}
	find := func(sql string) (id int64) {
		t.Helper()
		if err := tx.QueryRow(t.Context(), sql).Scan(&id); err != nil {
			t.Fatalf("%s: %v", sql, err)
		}
		return id
	}
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := tx.Exec(t.Context(), sql, args...); err != nil {
			t.Fatalf("%s: %v", sql, err)
		}
	}

	var s shop
	s.centro = add("INSERT INTO branches (name) VALUES ('Esquema Centro')")
	s.norte = add("INSERT INTO branches (name) VALUES ('Esquema Norte')")
	s.shelf = add("INSERT INTO stock_locations (branch_id, kind) VALUES ($1, 'sellable')", s.centro)
	s.inspection = add("INSERT INTO stock_locations (branch_id, kind) VALUES ($1, 'inspection')", s.centro)
	s.pc = add("INSERT INTO devices (branch_id, code, name, platform) VALUES ($1, 'ZZT1', 'PC', 'windows')", s.centro)
	s.pcNorte = add("INSERT INTO devices (branch_id, code, name, platform) VALUES ($1, 'ZZT2', 'PC', 'windows')", s.norte)
	s.ana = add("INSERT INTO employees (full_name, username, password_hash) VALUES ('Ana', 'esquema.ana', 'x')")
	s.seller = find("SELECT id FROM roles WHERE code = 'seller'")
	exec(newJob, s.ana, s.centro, find("SELECT id FROM roles WHERE code = 'cashier'"))
	s.saleOp = add(newOp, uuid.New(), s.centro, s.pc, s.ana)
	s.freeOp = add(newOp, uuid.New(), s.centro, s.pc, s.ana)

	category := add("INSERT INTO categories (name) VALUES ('Esquema')")
	tax := find("SELECT id FROM tax_classes WHERE code = 'standard'")
	s.product = add("INSERT INTO products (category_id, tax_class_id, name) VALUES ($1, $2, 'Prueba')", category, tax)
	s.mica = add(newVariant, s.product, "ESQUEMA-MICA", "new", "quantity", 0)
	s.phone = add(newVariant, s.product, "ESQUEMA-A", "new", "unit", 365)
	s.otherPhone = add(newVariant, s.product, "ESQUEMA-B", "new", "unit", 365)
	s.topUp = add(newVariant, s.product, "ESQUEMA-RECARGA", "new", "none", 0)
	exec(newPrice, s.mica, nil, "regular", nil, s.ana)
	s.bundle = add("INSERT INTO bundles (name, price_minor, valid_from) VALUES ('Combo', 22800, '2026-12-01')")
	s.carla = add(newBuyer, "cedula", "1799999999")

	exec("INSERT INTO inventory_balances (location_id, product_variant_id, on_hand) VALUES ($1, $2, 3)", s.shelf, s.mica)
	s.unit = add(newUnit, s.phone, s.shelf)
	s.spareUnit = add(newUnit, s.phone, s.shelf)
	exec("INSERT INTO inventory_unit_imeis (imei, inventory_unit_id, slot) VALUES ($1, $3, 1), ($2, $3, 2)", imei1, imei2, s.unit)

	s.register = add("INSERT INTO cash_registers (branch_id, name) VALUES ($1, 'Caja')", s.centro)
	s.registerNorte = add("INSERT INTO cash_registers (branch_id, name) VALUES ($1, 'Caja')", s.norte)
	s.shift = add(newShift, s.centro, s.register, s.ana)
	s.shiftNorte = add(newShift, s.norte, s.registerNorte, s.ana)

	s.cash = find("SELECT id FROM payment_methods WHERE code = 'cash'")
	s.transfer = find("SELECT id FROM payment_methods WHERE code = 'transfer'")
	s.bank = add("INSERT INTO bank_accounts (name) VALUES ('Esquema')")

	s.sale = add(newSale, s.centro, s.shift, s.pc, s.ana, 20000, 3000, 23000)
	exec(newLine, s.sale, 1, s.phone, "unit", s.unit, imei2, nil, 0.15, 1, 22500, 19565, 2935, 22500)
	exec(newLine, s.sale, 2, s.mica, "quantity", nil, nil, nil, 0.15, 1, 500, 435, 65, 500)
	exec("UPDATE sales SET status = 'confirmed', operation_record_id = $2, receipt_number = 'ZZT1-000001', customer_id = $3 WHERE id = $1", s.sale, s.saleOp, s.carla)
	exec(newMove, s.saleOp, s.shelf, s.phone, s.unit, "sale", -1)
	exec(newMove, s.saleOp, s.shelf, s.mica, nil, "sale", -1)
	exec(newCash, s.shift, s.saleOp, "sale", 8000)
	s.cashPayment = add(newPayment, s.sale, s.cash, "cash", 8000, 10000, nil, nil)
	s.transferPayment = add(newPayment, s.sale, s.transfer, "transfer", 15000, nil, s.bank, "ABC123")
	exec("UPDATE payments SET status = 'confirmed', confirmed_by_id = $2, confirmed_at = now() WHERE sale_id = $1", s.sale, s.ana)

	s.pendingSale = add(newSale, s.centro, s.shift, s.pc, s.ana, 435, 65, 500)
	exec(newLine, s.pendingSale, 1, s.mica, "quantity", nil, nil, nil, 0.15, 1, 500, 435, 65, 500)
	s.pendingPayment = add(newPayment, s.pendingSale, s.transfer, "transfer", 500, nil, s.bank, nil)

	s.returnOp = add(newOp, uuid.New(), s.centro, s.pc, s.ana)
	s.returnReason = add("INSERT INTO return_reasons (code, name) VALUES ('schema_test', 'Prueba')")
	s.saleReturn = add(newReturn, s.centro, s.sale, s.shift, s.returnOp, s.returnReason, s.ana)
	s.orderOp = add(newOp, uuid.New(), s.centro, s.pc, s.ana)
	s.order = add(newOrder, s.centro, s.shift, s.carla, s.ana, s.orderOp, "requested")
	s.cashReason = add("INSERT INTO cash_movement_reasons (code, name) VALUES ('schema_test', 'Prueba')")
	s.event = add("INSERT INTO outbox_events (type, entity_type, entity_public_id, payload) VALUES ('sale.confirmed.v1', 'sale', gen_random_uuid(), '{}')")
	exec("INSERT INTO outbox_deliveries (outbox_event_id, destination) VALUES ($1, 'sync')", s.event)
	exec(newSync, s.pc, s.ana, "received")
	exec(newReserve, s.shelf, s.phone, s.spareUnit)
	return s
}

type stmt struct {
	sql  string
	args []any
}

func q(sql string, args ...any) stmt { return stmt{sql, args} }

// run ejecuta las sentencias en un punto de guardado, lo revierte y devuelve el error de la última.
// Las anteriores preparan el caso y deben funcionar.
func run(t *testing.T, tx pgx.Tx, stmts []stmt) error {
	t.Helper()
	sp, err := tx.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer sp.Rollback(t.Context())
	for i, st := range stmts {
		tag, err := sp.Exec(t.Context(), st.sql, st.args...)
		if i == len(stmts)-1 {
			if err == nil && tag.RowsAffected() == 0 {
				t.Fatalf("no tocó ninguna fila: %s", st.sql)
			}
			return err
		}
		if err != nil || tag.RowsAffected() == 0 {
			t.Fatalf("preparación, %d filas: %s: %v", tag.RowsAffected(), st.sql, err)
		}
	}
	return nil
}

func TestRejects(t *testing.T) {
	tx := dbtest.Begin(t)
	s := newShop(t, tx)
	v1 := uuid.MustParse("6ba7b810-9dad-11d1-80b4-00c04fd430c8")

	tests := []struct {
		name, constraint string
		stmts            []stmt
	}{
		// Sucursales y accesos
		{"dos puestos en una sucursal", "employee_branches_pkey", []stmt{q(newJob, s.ana, s.centro, s.seller)}},
		{"puesto que no existe", "employee_branches_role_id_fkey", []stmt{q(newJob, s.ana, s.norte, 0)}},
		{"borrar un puesto con personas", "employee_branches_role_id_fkey", []stmt{q("DELETE FROM roles WHERE code = 'cashier'")}},
		{"dos puestos con el mismo nombre", "roles_name_uidx", []stmt{
			q("INSERT INTO roles (name) VALUES ('Esquema Bodeguero')"),
			q("INSERT INTO roles (name) VALUES ('ESQUEMA BODEGUERO')"),
		}},
		{"puesto sin nombre", "roles_name_check", []stmt{q("INSERT INTO roles (name) VALUES (' ')")}},
		{"dos puestos iniciales con el mismo código", "roles_code_key", []stmt{q("INSERT INTO roles (code, name) VALUES ('cashier', 'Esquema')")}},
		{"usuario con mayúsculas", "employees_username_check", []stmt{q("UPDATE employees SET username = 'Esquema.Ana' WHERE id = $1", s.ana)}},
		{"usuario de dos letras", "employees_username_check", []stmt{q("UPDATE employees SET username = 'an' WHERE id = $1", s.ana)}},
		{"permiso que el programa no conoce", "role_permissions_permission_code_fkey", []stmt{q("INSERT INTO role_permissions (role_id, permission_code) VALUES ($1, 'schema.unknown')", s.seller)}},
		{"intentos de PIN negativos", "employees_failed_attempts_check", []stmt{q("UPDATE employees SET pin_failed_attempts = -1 WHERE id = $1", s.ana)}},
		{"dos zonas de venta en una sucursal", "stock_locations_branch_id_kind_key", []stmt{q("INSERT INTO stock_locations (branch_id, kind) VALUES ($1, 'sellable')", s.centro)}},
		{"equipo activo sin credencial", "devices_active_credential_check", []stmt{q("UPDATE devices SET status = 'active' WHERE id = $1", s.pc)}},
		{"credencial de equipo sin huella", "devices_credential_hash_check", []stmt{q("UPDATE devices SET credential_hash = 'clave' WHERE id = $1", s.pc)}},
		{"sesión sin huella", "sessions_token_hash_check", []stmt{q("INSERT INTO sessions (token_hash, employee_id, expires_at) VALUES ('token', $1, now() + interval '1 hour')", s.ana)}},

		// Catálogo
		{"SKU repetido", "product_variants_sku_key", []stmt{q(newVariant, s.product, "ESQUEMA-MICA", "new", "quantity", 0)}},
		{"código de barras repetido", "product_variants_barcode_key", []stmt{
			q("UPDATE product_variants SET barcode = 'ESQUEMA-00001' WHERE id = $1", s.mica),
			q("UPDATE product_variants SET barcode = 'ESQUEMA-00001' WHERE id = $1", s.phone),
		}},
		{"producto repetido de la misma marca", "products_name_uidx", []stmt{
			q("INSERT INTO brands (name) VALUES ('Esquema')"),
			q(newProduct, "Galaxy A15", "Esquema"),
			q(newProduct, "GALAXY a15", "Esquema"),
		}},
		{"producto repetido sin marca", "products_name_uidx", []stmt{q(newProduct, "PRUEBA", nil)}},
		{"presentación repetida en un producto", "product_variants_name_uidx", []stmt{q("UPDATE product_variants SET name = 'esquema-a' WHERE id = $1", s.otherPhone)}},
		{"open box con garantía", "product_variants_open_box_check", []stmt{q(newVariant, s.product, "ESQUEMA-OB", "open_box", "unit", 90)}},
		{"open box sin IMEI", "product_variants_open_box_check", []stmt{q(newVariant, s.product, "ESQUEMA-OB", "open_box", "quantity", 0)}},
		{"open box sin existencias", "product_variants_open_box_check", []stmt{q(newVariant, s.product, "ESQUEMA-OB", "open_box", "none", 0)}},
		{"oferta sin fecha de fin", "variant_prices_validity_check", []stmt{q(newPrice, s.mica, nil, "offer", nil, s.ana)}},
		{"oferta que termina antes de empezar", "variant_prices_validity_check", []stmt{q(newPrice, s.mica, nil, "offer", "2026-11-30", s.ana)}},
		{"dos precios generales desde la misma fecha", "variant_prices_start_key", []stmt{q(newPrice, s.mica, nil, "regular", nil, s.ana)}},

		// Clientes
		{"cédula repetida", "customers_id_type_id_number_key", []stmt{q(newBuyer, "cedula", "1799999999")}},
		{"cédula de 9 dígitos", "customers_id_number_check", []stmt{q(newBuyer, "cedula", "179999999")}},
		{"cédula de 11 dígitos", "customers_id_number_check", []stmt{q(newBuyer, "cedula", "17999999999")}},
		{"cédula con letras", "customers_id_number_check", []stmt{q(newBuyer, "cedula", "17999A9999")}},
		{"RUC de 14 dígitos", "customers_id_number_check", []stmt{q(newBuyer, "ruc", "17999999990012")}},
		{"RUC de 12 dígitos", "customers_id_number_check", []stmt{q(newBuyer, "ruc", "179999999900")}},

		// Inventario
		{"existencias negativas", "inventory_balances_on_hand_check", []stmt{q("UPDATE inventory_balances SET on_hand = on_hand - 4 WHERE location_id = $1", s.shelf)}},
		{"apartar más de lo que hay", "inventory_balances_reserved_check", []stmt{q("UPDATE inventory_balances SET reserved = 4 WHERE location_id = $1", s.shelf)}},
		{"apartado negativo", "inventory_balances_reserved_check", []stmt{q("UPDATE inventory_balances SET reserved = -1 WHERE location_id = $1", s.shelf)}},
		{"IMEI principal repetido", "inventory_unit_imeis_pkey", []stmt{q("INSERT INTO inventory_unit_imeis (imei, inventory_unit_id, slot) VALUES ($1, $2, 1)", imei1, s.spareUnit)}},
		{"segundo IMEI de otro equipo como principal", "inventory_unit_imeis_pkey", []stmt{q("INSERT INTO inventory_unit_imeis (imei, inventory_unit_id, slot) VALUES ($1, $2, 1)", imei2, s.spareUnit)}},
		{"IMEI con guiones", "inventory_unit_imeis_imei_check", []stmt{q("INSERT INTO inventory_unit_imeis (imei, inventory_unit_id, slot) VALUES ('35-600000-000001-1', $1, 1)", s.spareUnit)}},
		{"IMEI de 14 dígitos", "inventory_unit_imeis_imei_check", []stmt{q("INSERT INTO inventory_unit_imeis (imei, inventory_unit_id, slot) VALUES ('35600000000001', $1, 1)", s.spareUnit)}},
		{"IMEI de 16 dígitos", "inventory_unit_imeis_imei_check", []stmt{q("INSERT INTO inventory_unit_imeis (imei, inventory_unit_id, slot) VALUES ('3560000000000110', $1, 1)", s.spareUnit)}},
		{"saldo de una variante por equipo", "inventory_balances_tracking_check", []stmt{q("INSERT INTO inventory_balances (location_id, product_variant_id, tracking, on_hand) VALUES ($1, $2, 'unit', 1)", s.shelf, s.phone)}},
		{"equipo de una variante por cantidad", "inventory_units_tracking_check", []stmt{q("INSERT INTO inventory_units (product_variant_id, tracking, location_id) VALUES ($1, 'quantity', $2)", s.mica, s.shelf)}},
		{"celular contado por cantidad", "inventory_balances_product_variant_id_tracking_fkey", []stmt{q("INSERT INTO inventory_balances (location_id, product_variant_id, on_hand) VALUES ($1, $2, 1)", s.shelf, s.phone)}},
		{"mica registrada como equipo", "inventory_units_product_variant_id_tracking_fkey", []stmt{q(newUnit, s.mica, s.shelf)}},
		{"dos reservas activas de un equipo", "stock_reservations_one_active_per_unit_uidx", []stmt{q(newReserve, s.shelf, s.phone, s.spareUnit)}},
		{"descuento repetido de una mica", "inventory_movements_effect_key", []stmt{q(newMove, s.saleOp, s.shelf, s.mica, nil, "sale", -1)}},
		{"descuento repetido de un equipo", "inventory_movements_effect_key", []stmt{q(newMove, s.saleOp, s.shelf, s.phone, s.unit, "sale", -1)}},
		{"venta que suma existencias", "inventory_movements_sign_check", []stmt{q(newMove, s.freeOp, s.shelf, s.mica, nil, "sale", 1)}},
		{"salida de traslado que suma existencias", "inventory_movements_sign_check", []stmt{q(newMove, s.freeOp, s.shelf, s.mica, nil, "transfer_out", 1)}},
		{"entrada de traslado que resta existencias", "inventory_movements_sign_check", []stmt{q(newMove, s.freeOp, s.shelf, s.mica, nil, "transfer_in", -1)}},
		{"inventario inicial que resta existencias", "inventory_movements_sign_check", []stmt{q(newMove, s.freeOp, s.shelf, s.mica, nil, "opening", -1)}},
		{"compra que resta existencias", "inventory_movements_sign_check", []stmt{q(newMove, s.freeOp, s.shelf, s.mica, nil, "purchase", -1)}},
		{"devolución que resta existencias", "inventory_movements_sign_check", []stmt{q(newMove, s.freeOp, s.shelf, s.mica, nil, "sale_return", -1)}},
		{"un equipo descontado dos veces en un movimiento", "inventory_movements_quantity_check", []stmt{q(newMove, s.freeOp, s.shelf, s.phone, s.spareUnit, "sale", -2)}},
		{"movimiento que no mueve nada", "inventory_movements_quantity_check", []stmt{q(newMove, s.freeOp, s.shelf, s.mica, nil, "relocation", 0)}},
		{"ajuste sin motivo", "inventory_movements_reason_check", []stmt{q(newMove, s.freeOp, s.shelf, s.mica, nil, "adjustment", -1)}},
		{"faltante con un IMEI que no lo es", "inventory_discrepancies_imei_check", []stmt{q(newMissing, s.freeOp, s.shelf, s.phone, "no se")}},

		// Caja
		{"segundo turno abierto en un cajón", "cash_shifts_one_open_per_register_uidx", []stmt{q(newShift, s.centro, s.register, s.ana)}},
		{"turno nuevo mientras el anterior espera ventas", "cash_shifts_one_open_per_register_uidx", []stmt{
			q("UPDATE cash_shifts SET status = 'closing', counted_minor = 10000 WHERE id = $1", s.shift),
			q(newShift, s.centro, s.register, s.ana),
		}},
		{"turno con el cajón de otra sucursal", "cash_shifts_branch_id_cash_register_id_fkey", []stmt{q("UPDATE cash_shifts SET cash_register_id = $2, status = 'closed', counted_minor = 0, expected_minor = 0, closed_by_id = $3, closed_at = now() WHERE id = $1", s.shift, s.registerNorte, s.ana)}},
		{"cierre sin contar", "cash_shifts_counted_check", []stmt{q("UPDATE cash_shifts SET status = 'closing' WHERE id = $1", s.shift)}},
		{"cierre sin responsable", "cash_shifts_closed_check", []stmt{q("UPDATE cash_shifts SET status = 'closed', counted_minor = 0, expected_minor = 0, closed_at = now() WHERE id = $1", s.shift)}},
		{"cierre sin lo esperado", "cash_shifts_closed_check", []stmt{q("UPDATE cash_shifts SET status = 'closed', counted_minor = 0, closed_by_id = $2, closed_at = now() WHERE id = $1", s.shift, s.ana)}},
		{"venta que resta a la caja", "cash_movements_sign_check", []stmt{q(newCash, s.shift, s.freeOp, "sale", -500)}},
		{"reembolso que suma a la caja", "cash_movements_sign_check", []stmt{q(newCash, s.shift, s.freeOp, "refund", 500)}},
		{"retiro que suma a la caja", "cash_movements_sign_check", []stmt{q(newReasoned, s.shift, s.freeOp, "withdrawal", 500, s.cashReason)}},
		{"retiro sin motivo", "cash_movements_reason_check", []stmt{q(newCash, s.shift, s.freeOp, "withdrawal", -500)}},
		{"asiento de caja repetido", "cash_movements_operation_record_id_kind_key", []stmt{q(newCash, s.shift, s.saleOp, "sale", 8000)}},

		// Ventas y devoluciones
		{"venta con un turno de otra sucursal", "sales_branch_id_cash_shift_id_fkey", []stmt{q(newSale, s.centro, s.shiftNorte, s.pc, s.ana, 435, 65, 500)}},
		{"venta en otra moneda", "sales_currency_check", []stmt{q("UPDATE sales SET currency_code = 'EUR' WHERE id = $1", s.pendingSale)}},
		{"venta de cero", "sales_totals_check", []stmt{q(newSale, s.centro, s.shift, s.pc, s.ana, 0, 0, 0)}},
		{"venta que no suma base e IVA", "sales_totals_check", []stmt{q(newSale, s.centro, s.shift, s.pc, s.ana, 435, 64, 500)}},
		{"venta confirmada sin operación", "sales_confirmed_check", []stmt{q("UPDATE sales SET status = 'confirmed', receipt_number = 'ZZT1-000002' WHERE id = $1", s.pendingSale)}},
		{"venta confirmada sin recibo", "sales_confirmed_check", []stmt{q("UPDATE sales SET status = 'confirmed', operation_record_id = $2 WHERE id = $1", s.pendingSale, s.freeOp)}},
		{"una operación que confirma dos ventas", "sales_operation_record_id_key", []stmt{q("UPDATE sales SET status = 'confirmed', operation_record_id = $2, receipt_number = 'ZZT1-000002' WHERE id = $1", s.pendingSale, s.saleOp)}},
		{"venta con el estado devuelta", "sales_status_check", []stmt{q("UPDATE sales SET status = 'refunded' WHERE id = $1", s.pendingSale)}},
		{"número de recibo repetido", "sales_receipt_number_key", []stmt{q("UPDATE sales SET status = 'confirmed', operation_record_id = $2, receipt_number = 'ZZT1-000001' WHERE id = $1", s.pendingSale, s.freeOp)}},
		{"celular vendido sin IMEI", "sale_lines_imei_check", []stmt{q(newLine, s.pendingSale, 2, s.phone, "unit", s.spareUnit, nil, nil, 0.15, 1, 500, 435, 65, 500)}},
		{"celular vendido con el IMEI vacío", "sale_lines_imei_format_check", []stmt{q(newLine, s.pendingSale, 2, s.phone, "unit", nil, "", nil, 0.15, 1, 500, 435, 65, 500)}},
		{"celular vendido con un IMEI de 14 dígitos", "sale_lines_imei_format_check", []stmt{q(newLine, s.pendingSale, 2, s.phone, "unit", nil, "35600000000003", nil, 0.15, 1, 500, 435, 65, 500)}},
		{"celular vendido con un IMEI de 16 dígitos", "sale_lines_imei_format_check", []stmt{q(newLine, s.pendingSale, 2, s.phone, "unit", nil, "3560000000000370", nil, 0.15, 1, 500, 435, 65, 500)}},
		{"accesorio vendido con IMEI", "sale_lines_imei_check", []stmt{q(newLine, s.pendingSale, 2, s.mica, "quantity", nil, spareIMEI, nil, 0.15, 1, 500, 435, 65, 500)}},
		{"dos celulares con un solo IMEI", "sale_lines_quantity_check", []stmt{q(newLine, s.pendingSale, 2, s.phone, "unit", nil, spareIMEI, nil, 0.15, 2, 500, 870, 130, 1000)}},
		{"celular vendido como accesorio", "sale_lines_product_variant_id_tracking_fkey", []stmt{q(newLine, s.pendingSale, 2, s.phone, "quantity", nil, nil, nil, 0.15, 1, 500, 435, 65, 500)}},
		{"cambiar cómo se cuenta una recarga ya vendida", "sale_lines_product_variant_id_tracking_fkey", []stmt{
			q(newLine, s.pendingSale, 2, s.topUp, "none", nil, nil, nil, 0.15, 1, 500, 435, 65, 500),
			q("UPDATE product_variants SET tracking = 'quantity' WHERE id = $1", s.topUp),
		}},
		{"equipo vendido como otro modelo", "sale_lines_inventory_unit_id_product_variant_id_fkey", []stmt{q(newLine, s.pendingSale, 2, s.otherPhone, "unit", s.spareUnit, spareIMEI, nil, 0.15, 1, 500, 435, 65, 500)}},
		{"rebaja a mano", "sale_lines_no_discount_check", []stmt{q(newLine, s.pendingSale, 2, s.mica, "quantity", nil, nil, nil, 0.15, 1, 500, 391, 59, 450)}},
		{"rebaja a mano por cantidad", "sale_lines_no_discount_check", []stmt{q(newLine, s.pendingSale, 2, s.mica, "quantity", nil, nil, nil, 0.15, 3, 500, 1217, 183, 1400)}},
		{"línea que no suma base e IVA", "sale_lines_totals_check", []stmt{q(newLine, s.pendingSale, 2, s.mica, "quantity", nil, nil, nil, 0.15, 1, 500, 435, 64, 500)}},
		{"devolver más de lo vendido", "sale_lines_returned_quantity_check", []stmt{q("UPDATE sale_lines SET returned_quantity = 2 WHERE sale_id = $1 AND line_no = 2", s.sale)}},
		{"contador de lo devuelto negativo", "sale_lines_returned_quantity_check", []stmt{q("UPDATE sale_lines SET returned_quantity = -1 WHERE sale_id = $1 AND line_no = 2", s.sale)}},
		{"devolución en otra sucursal", "sale_returns_branch_id_sale_id_fkey", []stmt{q(newReturn, s.norte, s.sale, s.shiftNorte, s.freeOp, s.returnReason, s.ana)}},
		{"devolución con el turno de otra sucursal", "sale_returns_branch_id_cash_shift_id_fkey", []stmt{q(newReturn, s.centro, s.sale, s.shiftNorte, s.freeOp, s.returnReason, s.ana)}},
		{"una operación que devuelve dos veces", "sale_returns_operation_record_id_key", []stmt{q(newReturn, s.centro, s.sale, s.shift, s.returnOp, s.returnReason, s.ana)}},
		{"devolución que no suma base e IVA", "sale_returns_totals_check", []stmt{q("UPDATE sale_returns SET net_minor = 434 WHERE id = $1", s.saleReturn)}},
		{"línea devuelta que no suma base e IVA", "sale_return_lines_totals_check", []stmt{q(newReturnLine, s.saleReturn, s.sale, 2, 434, 65)}},
		{"devolución sin quien la aprueba", "", []stmt{q("UPDATE sale_returns SET approved_by_id = NULL WHERE id = $1", s.saleReturn)}},
		{"devolver una línea de otra venta", "sale_return_lines_sale_return_id_sale_id_fkey", []stmt{q(newReturnLine, s.saleReturn, s.pendingSale, 1, 435, 65)}},
		{"devolver una línea que la venta no tiene", "sale_return_lines_sale_id_sale_line_no_fkey", []stmt{q(newReturnLine, s.saleReturn, s.sale, 3, 435, 65)}},
		{"pedido entregado sin su venta", "special_orders_delivered_check", []stmt{q(newOrder, s.centro, s.shift, s.carla, s.ana, s.freeOp, "delivered")}},
		{"pedido que llegó sin apartar el equipo", "special_orders_arrived_check", []stmt{q(newOrder, s.centro, s.shift, s.carla, s.ana, s.freeOp, "arrived")}},
		{"una operación que toma dos pedidos", "special_orders_operation_record_id_key", []stmt{q(newOrder, s.centro, s.shift, s.carla, s.ana, s.orderOp, "requested")}},
		{"una venta que entrega dos pedidos", "special_orders_sale_id_key", []stmt{
			q("UPDATE special_orders SET status = 'delivered', sale_id = $2 WHERE id = $1", s.order, s.pendingSale),
			q(newOrder, s.centro, s.shift, s.carla, s.ana, s.freeOp, "requested"),
			q("UPDATE special_orders SET status = 'delivered', sale_id = $2 WHERE operation_record_id = $1", s.freeOp, s.pendingSale),
		}},
		{"pedido con el turno de otra sucursal", "special_orders_branch_id_cash_shift_id_fkey", []stmt{q(newOrder, s.centro, s.shiftNorte, s.carla, s.ana, s.freeOp, "requested")}},
		{"pedido entregado con una venta de otra sucursal", "special_orders_branch_id_sale_id_fkey", []stmt{
			q(newSale, s.norte, s.shiftNorte, s.pcNorte, s.ana, 435, 65, 500),
			q("UPDATE special_orders SET status = 'delivered', sale_id = (SELECT id FROM sales WHERE branch_id = $2) WHERE id = $1", s.order, s.norte),
		}},

		// Pagos
		{"comprobante bancario usado dos veces", "payments_bank_reference_uidx", []stmt{q("UPDATE payments SET reference = 'ABC123' WHERE id = $1", s.pendingPayment)}},
		{"comprobante en minúsculas", "payments_reference_check", []stmt{q("UPDATE payments SET reference = 'abc123' WHERE id = $1", s.pendingPayment)}},
		{"transferencia sin la cuenta que la recibe", "payments_transfer_check", []stmt{q(newPayment, s.pendingSale, s.transfer, "transfer", 500, nil, nil, "XYZ789")}},
		{"transferencia confirmada sin su número", "payments_confirmed_check", []stmt{q("UPDATE payments SET status = 'confirmed', confirmed_by_id = $2, confirmed_at = now() WHERE id = $1", s.pendingPayment, s.ana)}},
		{"transferencia confirmada sin quien la vio", "payments_confirmed_check", []stmt{q("UPDATE payments SET status = 'confirmed', reference = 'XYZ789', confirmed_at = now() WHERE id = $1", s.pendingPayment)}},
		{"efectivo recibido menor que lo cobrado", "payments_cash_check", []stmt{q("UPDATE payments SET tendered_minor = 7999 WHERE id = $1", s.cashPayment)}},
		{"efectivo sin decir cuánto se recibió", "payments_cash_check", []stmt{q(newPayment, s.pendingSale, s.cash, "cash", 500, nil, nil, nil)}},
		{"pago sin venta ni pedido", "payments_target_check", []stmt{q(newPayment, nil, s.cash, "cash", 500, 500, nil, nil)}},
		{"cambio sin su devolución", "payments_exchange_check", []stmt{q(newExchange, s.pendingSale, nil)}},
		{"una devolución aplicada a dos compras", "payments_sale_return_uidx", []stmt{
			q(newExchange, s.pendingSale, s.saleReturn),
			q(newExchange, s.pendingSale, s.saleReturn),
		}},
		{"reembolso hecho sin responsable", "payment_refunds_completed_check", []stmt{q(newRefund, s.cashPayment, s.saleReturn, nil, s.cash, "cash", 500, "completed", nil, nil)}},
		{"transferencia devuelta sin su número", "payment_refunds_completed_check", []stmt{q(newRefund, s.transferPayment, s.saleReturn, nil, s.transfer, "transfer", 500, "completed", nil, s.ana)}},
		{"transferencia devuelta con un número vacío", "payment_refunds_reference_check", []stmt{q(newRefund, s.transferPayment, s.saleReturn, nil, s.transfer, "transfer", 500, "completed", "", s.ana)}},
		{"reembolso de cero", "payment_refunds_amount_check", []stmt{q(newRefund, s.cashPayment, s.saleReturn, nil, s.cash, "cash", 0, "pending", nil, nil)}},
		{"reembolso sin devolución ni pedido", "payment_refunds_source_check", []stmt{q(newRefund, s.cashPayment, nil, nil, s.cash, "cash", 500, "pending", nil, nil)}},
		{"reembolsar más de lo pagado", "payments_refunded_check", []stmt{q("UPDATE payments SET refunded_minor = 8001 WHERE id = $1", s.cashPayment)}},
		{"pago con el tipo de otro método", "payments_payment_method_id_method_kind_fkey", []stmt{q(newPayment, s.pendingSale, s.transfer, "cash", 500, 500, nil, nil)}},

		// Operaciones, sincronización y eventos
		{"operación repetida", "operations_operation_id_key", []stmt{q("INSERT INTO operations (operation_id, kind, branch_id, employee_id, fingerprint, occurred_at) SELECT operation_id, kind, branch_id, employee_id, sha256('otra'), now() FROM operations WHERE id = $1", s.saleOp)}},
		{"secuencia repetida en un equipo", "sync_messages_device_sequence_uidx", []stmt{q(newSync, s.pc, s.ana, "needs_review")}},
		{"evento entregado dos veces a un destino", "outbox_deliveries_outbox_event_id_destination_key", []stmt{q("INSERT INTO outbox_deliveries (outbox_event_id, destination) VALUES ($1, 'sync')", s.event)}},
		{"operación con un UUID que no es v4", "operations_operation_id_v4_check", []stmt{q(newOp, v1, s.centro, s.pc, s.ana)}},
		{"operación con un UUID nulo", "operations_operation_id_v4_check", []stmt{q(newOp, uuid.Nil, s.centro, s.pc, s.ana)}},
		{"venta con un UUID que no es v4", "sales_public_id_v4_check", []stmt{q("UPDATE sales SET public_id = $2 WHERE id = $1", s.pendingSale, v1)}},
		{"turno con un UUID que no es v4", "cash_shifts_public_id_v4_check", []stmt{q("UPDATE cash_shifts SET public_id = $2 WHERE id = $1", s.shift, v1)}},

		// Borrado con historial. TestConventions exige lo mismo de todas las FK.
		{"borrar una venta con líneas", "sale_lines_sale_id_fkey", []stmt{
			q("DELETE FROM payments WHERE id = $1", s.pendingPayment),
			q("DELETE FROM sales WHERE id = $1", s.pendingSale),
		}},
		{"borrar un cliente con compras", "sales_customer_id_fkey", []stmt{q("DELETE FROM customers WHERE id = $1", s.carla)}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := run(t, tx, tt.stmts)
			var pgErr *pgconn.PgError
			if !errors.As(err, &pgErr) {
				t.Fatalf("error = %v, se esperaba que la base lo rechazara", err)
			}
			if tt.constraint == "" {
				if pgErr.Code != "23502" {
					t.Errorf("rechazado por %s (%s), se esperaba un dato obligatorio", pgErr.Code, pgErr.Message)
				}
				return
			}
			if pgErr.ConstraintName != tt.constraint {
				t.Errorf("rechazado por %q (%s), se esperaba %q", pgErr.ConstraintName, pgErr.Message, tt.constraint)
			}
		})
	}
}

// Lo que sí debe caber: una regla demasiado estricta detendría una venta legítima.
func TestAccepts(t *testing.T) {
	tx := dbtest.Begin(t)
	s := newShop(t, tx)

	tests := []struct {
		name  string
		stmts []stmt
	}{
		{"la misma persona con otro puesto en otra sucursal", []stmt{q(newJob, s.ana, s.norte, s.seller)}},
		{"puesto creado por la tienda", []stmt{q("INSERT INTO roles (name) VALUES ('Esquema Bodeguero')")}},
		{"equipo activo con la huella de su credencial", []stmt{q("UPDATE devices SET status = 'active', credential_hash = sha256('clave') WHERE id = $1", s.pc)}},
		{"el mismo nombre de producto en otra marca", []stmt{
			q("INSERT INTO brands (name) VALUES ('Esquema')"),
			q(newProduct, "Prueba", "Esquema"),
		}},
		{"la misma presentación, nueva y open box", []stmt{q("INSERT INTO product_variants (product_id, sku, name, condition, tracking) VALUES ($1, 'ESQUEMA-OB', 'ESQUEMA-A', 'open_box', 'unit')", s.product)}},
		{"la misma presentación en otro producto", []stmt{
			q(newProduct, "Otra prueba", nil),
			q("INSERT INTO product_variants (product_id, sku, name, tracking) SELECT id, 'ESQUEMA-C', 'ESQUEMA-A', 'unit' FROM products WHERE name = 'Otra prueba'"),
		}},
		{"open box sin garantía", []stmt{q(newVariant, s.product, "ESQUEMA-OB", "open_box", "unit", 0)}},
		{"dos open box iguales con su propio precio", []stmt{
			q(newVariant, s.product, "ESQUEMA-OB", "open_box", "unit", 0),
			q("INSERT INTO inventory_units (product_variant_id, location_id, price_minor) SELECT v.id, $1, p FROM product_variants v, unnest(ARRAY[45000, 52000]) p WHERE v.sku = 'ESQUEMA-OB'", s.shelf),
		}},
		{"precio propio de una sucursal", []stmt{q(newPrice, s.mica, s.norte, "regular", nil, s.ana)}},
		{"oferta con fecha de fin", []stmt{q(newPrice, s.mica, nil, "offer", "2026-12-31", s.ana)}},
		{"el RUC de quien ya tiene ficha por cédula", []stmt{q(newBuyer, "ruc", "1799999999001")}},
		{"vender la última mica", []stmt{q("UPDATE inventory_balances SET on_hand = 0 WHERE location_id = $1", s.shelf)}},
		{"ajustar el conteo con su motivo", []stmt{
			q("INSERT INTO adjustment_reasons (code, name) VALUES ('schema_test', 'Prueba')"),
			q("INSERT INTO inventory_movements (operation_record_id, location_id, product_variant_id, kind, quantity, adjustment_reason_id, occurred_at) SELECT $1, $2, $3, 'adjustment', -1, id, now() FROM adjustment_reasons WHERE code = 'schema_test'", s.freeOp, s.shelf, s.mica),
		}},
		{"volver a apartar un equipo ya liberado", []stmt{
			q("UPDATE stock_reservations SET status = 'released' WHERE inventory_unit_id = $1", s.spareUnit),
			q(newReserve, s.shelf, s.phone, s.spareUnit),
		}},
		{"abrir turno después de cerrar el anterior", []stmt{
			q("UPDATE cash_shifts SET status = 'closed', counted_minor = 9600, expected_minor = 10000, closed_by_id = $2, closed_at = now() WHERE id = $1", s.shift, s.ana),
			q(newShift, s.centro, s.register, s.ana),
		}},
		{"ingreso a la caja con su motivo", []stmt{q(newReasoned, s.shift, s.freeOp, "deposit", 500, s.cashReason)}},
		{"retiro de la caja con su motivo", []stmt{q(newReasoned, s.shift, s.freeOp, "withdrawal", -500, s.cashReason)}},
		{"asiento que llega después del cierre", []stmt{
			q("UPDATE cash_shifts SET status = 'closed', counted_minor = 9600, expected_minor = 10000, closed_by_id = $2, closed_at = now() WHERE id = $1", s.shift, s.ana),
			q(newCash, s.shift, s.freeOp, "sale", 500),
		}},
		{"combo que reparte otro total", []stmt{q(newLine, s.pendingSale, 2, s.mica, "quantity", nil, nil, s.bundle, 0.15, 1, 500, 391, 59, 450)}},
		{"línea sin IVA", []stmt{q(newLine, s.pendingSale, 2, s.mica, "quantity", nil, nil, nil, 0, 1, 500, 500, 0, 500)}},
		{"tres micas en una línea", []stmt{q(newLine, s.pendingSale, 2, s.mica, "quantity", nil, nil, nil, 0.15, 3, 500, 1304, 196, 1500)}},
		{"recarga, que no tiene existencias", []stmt{q(newLine, s.pendingSale, 2, s.topUp, "none", nil, nil, nil, 0.15, 1, 500, 435, 65, 500)}},
		{"dos celulares del mismo modelo en una venta", []stmt{
			q(newLine, s.pendingSale, 2, s.phone, "unit", s.unit, imei1, nil, 0.15, 1, 500, 435, 65, 500),
			q(newLine, s.pendingSale, 3, s.phone, "unit", s.spareUnit, spareIMEI, nil, 0.15, 1, 500, 435, 65, 500),
			q(newMove, s.freeOp, s.shelf, s.phone, s.unit, "sale", -1),
			q(newMove, s.freeOp, s.shelf, s.phone, s.spareUnit, "sale", -1),
		}},
		{"el mismo celular vendido sin conexión en dos equipos", []stmt{
			q(newLine, s.pendingSale, 2, s.phone, "unit", s.unit, imei2, nil, 0.15, 1, 22500, 19565, 2935, 22500),
			q("UPDATE sales SET status = 'confirmed', is_offline = true, operation_record_id = $2, receipt_number = 'ZZT2-000001' WHERE id = $1", s.pendingSale, s.freeOp),
			q(newMissing, s.freeOp, s.shelf, s.phone, imei2),
		}},
		{"equipo vendido sin conexión que el inventario no reconoce", []stmt{q(newLine, s.pendingSale, 2, s.phone, "unit", nil, spareIMEI, nil, 0.15, 1, 500, 435, 65, 500)}},
		{"confirmar una transferencia vista en el banco", []stmt{q("UPDATE payments SET status = 'confirmed', reference = 'XYZ789', confirmed_by_id = $2, confirmed_at = now() WHERE id = $1", s.pendingPayment, s.ana)}},
		{"usar el comprobante de un pago anulado", []stmt{
			q("UPDATE payments SET status = 'cancelled', confirmed_by_id = NULL, confirmed_at = NULL WHERE id = $1", s.transferPayment),
			q("UPDATE payments SET reference = 'ABC123' WHERE id = $1", s.pendingPayment),
		}},
		{"la última mica vendida sin conexión en dos equipos", []stmt{
			q("UPDATE sales SET status = 'confirmed', is_offline = true, operation_record_id = $2, receipt_number = 'ZZT2-000001' WHERE id = $1", s.pendingSale, s.freeOp),
			q(newMissing, s.freeOp, s.shelf, s.mica, nil),
		}},
		{"el mismo número de comprobante en otra cuenta", []stmt{
			q("INSERT INTO bank_accounts (name) VALUES ('Esquema 2')"),
			q("UPDATE payments SET reference = 'ABC123', bank_account_id = (SELECT id FROM bank_accounts WHERE name = 'Esquema 2') WHERE id = $1", s.pendingPayment),
		}},
		{"cambio que se anula y se aplica a otra compra", []stmt{
			q(newExchange, s.pendingSale, s.saleReturn),
			q("UPDATE payments SET status = 'cancelled' WHERE sale_id = $1", s.pendingSale),
			q("UPDATE sales SET status = 'cancelled' WHERE id = $1", s.pendingSale),
			q(newExchange, s.sale, s.saleReturn),
			q("UPDATE payments SET status = 'confirmed', confirmed_by_id = $2, confirmed_at = now() WHERE sale_return_id = $1 AND status = 'pending'", s.saleReturn, s.ana),
		}},
		{"devolver el dinero de una mica", []stmt{
			q(newReturnLine, s.saleReturn, s.sale, 2, 435, 65),
			q("UPDATE sale_lines SET returned_quantity = 1 WHERE sale_id = $1 AND line_no = 2", s.sale),
			q(newRefund, s.cashPayment, s.saleReturn, nil, s.cash, "cash", 500, "completed", nil, s.ana),
			q("UPDATE payments SET refunded_minor = 500 WHERE id = $1", s.cashPayment),
			q(newCash, s.shift, s.returnOp, "refund", -500),
			q(newMove, s.returnOp, s.inspection, s.mica, nil, "sale_return", 1),
		}},
		{"devolver por transferencia el dinero de un pedido cancelado", []stmt{
			q("INSERT INTO payments (special_order_id, payment_method_id, method_kind, amount_minor, bank_account_id, reference) VALUES ($1, $2, 'transfer', 90000, $3, 'PED001')", s.order, s.transfer, s.bank),
			q("UPDATE special_orders SET status = 'cancelled' WHERE id = $1", s.order),
			q("INSERT INTO payment_refunds (payment_id, special_order_id, payment_method_id, method_kind, amount_minor) SELECT id, special_order_id, payment_method_id, method_kind, amount_minor FROM payments WHERE special_order_id = $1", s.order),
			q("UPDATE payment_refunds SET status = 'completed', reference = 'DEV001', completed_by_id = $2, completed_at = now() WHERE special_order_id = $1", s.order, s.ana),
		}},
		{"entregar un pedido con lo que ya se pagó", []stmt{
			q("INSERT INTO payments (special_order_id, payment_method_id, method_kind, amount_minor, tendered_minor) VALUES ($1, $2, 'cash', 90000, 90000)", s.order, s.cash),
			q(newCash, s.shift, s.orderOp, "order_payment", 90000),
			q("UPDATE special_orders SET status = 'arrived', stock_reservation_id = (SELECT id FROM stock_reservations WHERE inventory_unit_id = $2) WHERE id = $1", s.order, s.spareUnit),
			q("UPDATE special_orders SET status = 'delivered', sale_id = $2 WHERE id = $1", s.order, s.pendingSale),
			q("UPDATE payments SET sale_id = $2 WHERE special_order_id = $1", s.order, s.pendingSale),
		}},
		{"guardar el sobre en conflicto como evidencia", []stmt{q(newSync, s.pc, s.ana, "conflict")}},
		{"la misma secuencia en otro equipo", []stmt{q(newSync, s.pcNorte, s.ana, "received")}},
		{"encargar un equipo que no está en el catálogo", []stmt{q(newOrder, s.centro, s.shift, s.carla, s.ana, s.freeOp, "requested")}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if err := run(t, tx, tt.stmts); err != nil {
				t.Errorf("la base lo rechazó: %v", err)
			}
		})
	}
}

// Lo que el rol de la API no puede hacer ni con acceso directo a la base: cambiar el historial o inventar permisos.
func TestForbiddenToTheAPI(t *testing.T) {
	tx := dbtest.Begin(t)
	newShop(t, tx)
	if _, err := tx.Exec(t.Context(), "INSERT INTO audit_log (action, entity_type, outcome) VALUES ('sale.confirm', 'sale', 'succeeded')"); err != nil {
		t.Fatal(err)
	}
	for _, sql := range []string{
		"UPDATE inventory_movements SET note = 'x'", "DELETE FROM inventory_movements", "TRUNCATE inventory_movements",
		"UPDATE cash_movements SET note = 'x'", "DELETE FROM cash_movements", "TRUNCATE cash_movements",
		"UPDATE audit_log SET reason = 'x'", "DELETE FROM audit_log", "TRUNCATE audit_log",
		"INSERT INTO permissions (code) VALUES ('schema.test')", "UPDATE permissions SET code = 'schema.test'", "DELETE FROM permissions", "TRUNCATE permissions",
	} {
		t.Run(sql, func(t *testing.T) {
			var pgErr *pgconn.PgError
			if err := run(t, tx, []stmt{q(sql)}); !errors.As(err, &pgErr) || pgErr.Code != "42501" {
				t.Errorf("error = %v, se esperaba permiso denegado", err)
			}
		})
	}
}

// Reglas que toda tabla nueva debe cumplir, leídas del catálogo de PostgreSQL.
func TestConventions(t *testing.T) {
	tx := dbtest.Begin(t)
	// pg_attribute y no information_schema, que oculta las tablas sin permisos para la API.
	const columns = `
		FROM pg_attribute a JOIN pg_class c ON c.oid = a.attrelid
		WHERE c.relnamespace = 'public'::regnamespace AND c.relkind = 'r' AND a.attnum > 0 AND NOT a.attisdropped`
	tests := []struct{ name, sql string }{
		{"FK con ON DELETE RESTRICT", `
			SELECT count(*), coalesce(string_agg(conname, ', ') FILTER (WHERE confdeltype <> 'r'), '')
			FROM pg_constraint WHERE contype = 'f' AND connamespace = 'public'::regnamespace`},
		{"toda columna _id con su FK", `
			SELECT count(*), coalesce(string_agg(c.relname || '.' || a.attname, ', ') FILTER (WHERE NOT EXISTS (
				SELECT 1 FROM pg_constraint f WHERE f.contype = 'f' AND f.conrelid = c.oid AND a.attnum = ANY (f.conkey))), '')` + columns + `
			AND a.attname LIKE '%\_id' AND a.attname NOT LIKE '%public\_id' AND a.attname NOT IN ('operation_id', 'correlation_id')`},
		{"id con GENERATED ALWAYS", `
			SELECT count(*), coalesce(string_agg(c.relname, ', ') FILTER (WHERE a.atttypid <> 'bigint'::regtype OR a.attidentity <> 'a'), '')` + columns + `
			AND a.attname = 'id'`},
		{"public_id obligatorio, uuid y único", `
			SELECT count(*), coalesce(string_agg(c.relname, ', ') FILTER (WHERE a.atttypid <> 'uuid'::regtype OR NOT a.attnotnull OR NOT EXISTS (
				SELECT 1 FROM pg_index i WHERE i.indrelid = c.oid AND i.indisunique AND i.indpred IS NULL AND i.indnkeyatts = 1 AND i.indkey[0] = a.attnum)), '')` + columns + `
			AND a.attname = 'public_id'`},
		{"importes en bigint", `
			SELECT count(*), coalesce(string_agg(c.relname || '.' || a.attname, ', ') FILTER (WHERE a.atttypid <> 'bigint'::regtype), '')` + columns + `
			AND a.attname LIKE '%\_minor'`},
		{"ninguna columna con decimales inexactos", `
			SELECT count(*), coalesce(string_agg(c.relname || '.' || a.attname, ', ') FILTER (WHERE a.atttypid IN ('real'::regtype, 'double precision'::regtype, 'money'::regtype)), '')` + columns},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var checked int
			var offenders string
			if err := tx.QueryRow(t.Context(), tt.sql).Scan(&checked, &offenders); err != nil {
				t.Fatal(err)
			}
			if checked == 0 || offenders != "" {
				t.Errorf("revisadas %d, no cumplen: %s", checked, offenders)
			}
		})
	}
}

// La migración pasa el puesto de cada persona del texto a su fila. Se ejecuta sobre tablas temporales, porque el
// rol de la API no puede crear otras.
func TestRolesMigration(t *testing.T) {
	files, err := filepath.Glob("../migrations/*_roles_and_sign_in.sql")
	if err != nil || len(files) != 1 {
		t.Fatalf("migración: %v, %v", files, err)
	}
	migration, err := os.ReadFile(files[0])
	if err != nil {
		t.Fatal(err)
	}
	tx := dbtest.Begin(t)
	for _, sql := range []string{
		"SET LOCAL search_path = pg_temp",
		"CREATE TABLE employees (failed_attempts integer NOT NULL, CONSTRAINT employees_failed_attempts_check CHECK (failed_attempts >= 0))",
		"CREATE TABLE employee_branches (employee_id bigint, role text NOT NULL, CONSTRAINT employee_branches_role_check CHECK (role IN ('cashier', 'seller')))",
		"INSERT INTO employees VALUES (3)",
		"INSERT INTO employee_branches VALUES (1, 'cashier'), (2, 'seller'), (3, 'cashier')",
		string(migration),
	} {
		if _, err := tx.Exec(t.Context(), sql); err != nil {
			t.Fatalf("%s: %v", sql, err)
		}
	}
	var got string
	if err := tx.QueryRow(t.Context(), `
		SELECT string_agg(b.employee_id || '=' || r.name, ' ' ORDER BY b.employee_id)
		FROM employee_branches b JOIN roles r ON r.id = b.role_id`).Scan(&got); err != nil {
		t.Fatal(err)
	}
	if want := "1=Cajero 2=Empleado 3=Cajero"; got != want {
		t.Errorf("puestos = %q, se esperaba %q", got, want)
	}
	// Aquí y no en TestRejects: en las tablas reales, la API no puede agregar permisos.
	if _, err := tx.Exec(t.Context(), "GRANT INSERT ON permissions TO CURRENT_USER"); err != nil {
		t.Fatal(err)
	}
	var pgErr *pgconn.PgError
	if err := run(t, tx, []stmt{q("INSERT INTO permissions VALUES ('esquema.valido')"), q("INSERT INTO permissions VALUES ('sin_modulo')")}); !errors.As(err, &pgErr) || pgErr.ConstraintName != "permissions_code_check" {
		t.Errorf("permiso sin módulo: %v", err)
	}
}

// Los permisos con los que nace cada puesto. Las demás pruebas los siembran con dbtest.InitialRoles, y en la base de
// desarrollo alguien pudo cambiarlos: aquí se ejecuta lo que dicen las migraciones, sobre tablas temporales.
func TestInitialPermissions(t *testing.T) {
	files, err := filepath.Glob("../migrations/*.sql")
	if err != nil {
		t.Fatal(err)
	}
	tx := dbtest.Begin(t)
	statements := []string{
		"SET LOCAL search_path = pg_temp",
		"CREATE TABLE roles (id bigint, code text)",
		"CREATE TABLE role_permissions (role_id bigint, permission_code text)",
		"INSERT INTO roles VALUES (1, 'cashier'), (2, 'seller')",
	}
	grants := regexp.MustCompile(`(?mi)^\s*(?:INSERT INTO|UPDATE|DELETE FROM)\s+"?role_permissions\b[^;]*;`)
	for _, file := range files {
		migration, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		statements = append(statements, grants.FindAllString(string(migration), -1)...)
	}
	for _, sql := range statements {
		if _, err := tx.Exec(t.Context(), sql); err != nil {
			t.Fatalf("%s: %v", sql, err)
		}
	}
	const initial = "SELECT string_agg(r.code || '=' || p.permission_code, ' ' ORDER BY r.code, p.permission_code) FROM role_permissions p JOIN roles r ON r.id = p.role_id WHERE r.code IN ('cashier', 'seller')"
	var got string
	if err := tx.QueryRow(t.Context(), initial).Scan(&got); err != nil {
		t.Fatal(err)
	}
	if want := "cashier=catalog.edit cashier=device.revoke"; got != want {
		t.Errorf("permisos iniciales = %q, se esperaba %q", got, want)
	}
	// Lo que siembran las demás pruebas es lo mismo.
	if _, err := tx.Exec(t.Context(), "DROP TABLE pg_temp.roles, pg_temp.role_permissions; SET LOCAL search_path = public"); err != nil {
		t.Fatal(err)
	}
	dbtest.InitialRoles(t, tx)
	var seeded string
	if err := tx.QueryRow(t.Context(), initial).Scan(&seeded); err != nil {
		t.Fatal(err)
	}
	if seeded != got {
		t.Errorf("dbtest.InitialRoles = %q, las migraciones = %q", seeded, got)
	}
}

// Los catálogos con los que la tienda puede cobrar el primer día.
func TestInitialCatalogs(t *testing.T) {
	tx := dbtest.Begin(t)
	var rates, methods, roles string
	if err := tx.QueryRow(t.Context(), `
		SELECT string_agg(c.code || '=' || r.rate, ' ' ORDER BY c.code)
		FROM tax_classes c JOIN tax_rates r ON r.tax_class_id = c.id
		WHERE c.code IN ('standard', 'zero') AND r.valid_from = '2024-04-01'`).Scan(&rates); err != nil {
		t.Fatal(err)
	}
	if want := "standard=0.1500 zero=0.0000"; rates != want {
		t.Errorf("tarifas = %q, se esperaba %q", rates, want)
	}
	if err := tx.QueryRow(t.Context(), `
		SELECT string_agg(code || '=' || kind, ' ' ORDER BY code)
		FROM payment_methods WHERE code IN ('cash', 'transfer', 'exchange')`).Scan(&methods); err != nil {
		t.Fatal(err)
	}
	if want := "cash=cash exchange=exchange transfer=transfer"; methods != want {
		t.Errorf("métodos = %q, se esperaba %q", methods, want)
	}
	if err := tx.QueryRow(t.Context(), `
		SELECT string_agg(code, ' ' ORDER BY code) FROM roles WHERE code IS NOT NULL`).Scan(&roles); err != nil {
		t.Fatal(err)
	}
	if want := "cashier seller"; roles != want {
		t.Errorf("puestos = %q, se esperaba %q", roles, want)
	}
}
