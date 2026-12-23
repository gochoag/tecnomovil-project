# Tecnomóvil · Modelo de datos

**Aprobado** · 22 de diciembre de 2026. Son 49 tablas en 11 archivos. El detalle de cada columna está en `backend/schema`, un archivo por módulo. Aquí están las decisiones, las relaciones y las reglas.

## 1. Lo que decidió la tienda

| Tema | Decisión | Efecto en las tablas |
|---|---|---|
| Puestos | Dueña o dueño, cajero y empleado. No hay administrador. Todos venden y cobran. La caja la abren y la cierran, y anotan sus retiros, el cajero y la dueña o el dueño; el empleado no. | `employees.is_owner` y un puesto por sucursal en `employee_branches`. |
| Permisos | La dueña o el dueño crea puestos y cambia sus permisos desde una pantalla. Los costes, las aprobaciones y las personas no se delegan. El detalle está en [accesos](accesos.md). | `roles`, `permissions` y `role_permissions`. |
| Aprobaciones | Las devoluciones y los cambios los aprueba solo la dueña o el dueño. | `sale_returns.approved_by_id` obligatorio. |
| Sucursales | Cada persona trabaja solo en las que tiene asignadas. | `employee_branches`. |
| Costes | Los ve solo la dueña o el dueño. | `variant_costs` y `sale_line_costs`, aparte del precio y de la venta. |
| Caja | Un cajón por local. Los celulares venden contra el turno abierto de ese cajón. | `cash_registers`. El turno es del cajón, no del equipo. |
| Cliente | Solo una ficha, sin cuenta en la web. Se exige en los productos que lo indiquen, como un celular. Lo demás es consumidor final. | `customers`, `products.requires_customer`, `sales.customer_id` opcional. |
| Precios | Uno para toda la tienda, con excepciones por sucursal. | `variant_prices.branch_id` opcional. |
| Descuentos | Nunca se rebaja a mano. Solo ofertas con fechas y combos. | La base rechaza una línea con otro total, salvo la de un combo. |
| IVA | 15 % general y algunos productos sin IVA. Precio con IVA incluido. | `tax_classes` y `tax_rates` con fecha. Cada línea guarda su tarifa e importe. |
| Redondeo | Por línea, al centavo. Se explica en §3. | `net_minor` y `tax_minor` en cada línea. |
| Comprobante | Hoy entregan solo un recibo interno. | `sales.receipt_number`, sin valor fiscal. |
| Pagos | Efectivo y transferencia, combinables. La transferencia se confirma cuando se ve en el banco. | `payments`, con quién la vio y su número, que no se repite. |
| Devoluciones | Cambio por otro producto o devolución del dinero, solo en la sucursal donde se compró. | `sale_returns` comparte sucursal con su venta. |
| Celulares usados | No se devuelven ni se revenden. Solo se reciben por garantía, con falla de fábrica, para enviarlos al fabricante. | El equipo sigue como vendido. El reclamo es del módulo de garantías (§5). |
| Sin internet | Cada equipo envía lo suyo directo al servidor. Cualquiera vende lo que hay en su local, celulares incluidos, sin cupos. Efectivo sin tope: solo avisa cuánto falta por enviar. | Sin cupos por equipo. Si dos ventas consumen la última unidad, se guardan las dos y se abre una fila en `inventory_discrepancies`. |
| Productos | Celulares nuevos, iPhone open box sin garantía y con precio por equipo, accesorios, láminas de hidrogel por cantidad y recargas de monto fijo. | `product_variants.tracking` (`unit`, `quantity`, `none`) y `condition`. Precio propio en `inventory_units`. |
| Catálogo | Es uno para todas las sucursales. El SKU lo pone el sistema: T1, T2, T3, y no cambia. Dos productos iguales de la misma marca no se registran, aunque el anterior esté desactivado: se reactiva. Una categoría o una marca desactivada solo deja de ofrecerse; sus productos se siguen vendiendo. | Nombres únicos en `products` y `product_variants`. |
| Pedidos | Un equipo que no hay se encarga y se paga todo por adelantado. | `special_orders`. |
| Inventario inicial | No hay archivo que importar. Se registra desde cero y se cuenta cada local. | Movimientos `opening`. |
| Reparaciones | La tienda no repara. | Fuera del alcance. |

## 2. Lo que cambió en los otros documentos

Al aprobar el modelo se corrigieron estas contradicciones.

| Dónde | Qué decía | Ahora |
|---|---|---|
| Convenciones §2 y arquitectura §4 | `sales_status_check` incluye `refunded`, pero la venta original permanece intacta. | Estados `pending`, `confirmed` y `cancelled`. Lo devuelto se lee de `sale_returns`. |
| Convenciones §1 y §2 | `payments.method` en una tabla y `payment_method_id` en otra. | `payment_method_id`, con FK. |
| Convenciones §3 y arquitectura §5 | Un turno abierto por dispositivo. | Uno por cajón, porque los celulares comparten el de su local. |
| Arquitectura §4 y §5, plan de verificación A04 y D02 | Cupos de existencias por dispositivo para vender sin conexión. | Sin cupos. Todo lo que sale del local pasa por manos de quien vende: un choque significa que el conteo estaba mal, y se revisa. |
| Arquitectura §5 | Secuencia por dispositivo y turno. | Por dispositivo. El turno ya no es suyo, y un celular puede no conocerlo sin internet. |
| Arquitectura §2 | `identity` y `branches` comparten fila, sin decir de quién es cada tabla. | `branches`: sucursales, ubicaciones y dispositivos. `identity`: empleados, puestos y sesiones. |
| Plan de verificación A01 y C07, plan de implementación | Bodega, técnico, supervisor y taller. | Los tres puestos de §1, sin taller. |

## 3. Módulos

Los diagramas muestran las columnas que explican cada relación. Todas las tablas con `public_id` lo usan en la API; el `id` interno nunca sale. Las FK usan `ON DELETE RESTRICT`.

### 3.1 Sucursales y accesos

Archivos `01_branches.sql` (propietario `branches`) y `02_identity.sql` (propietario `identity`).

```mermaid
erDiagram
  branches ||--o{ stock_locations : "guarda en"
  branches ||--o{ devices : "usa"
  branches ||--o{ employee_branches : "asigna"
  employees ||--o{ employee_branches : "trabaja en"
  roles ||--o{ employee_branches : "define"
  roles ||--o{ role_permissions : "tiene"
  permissions ||--o{ role_permissions : "se da en"
  employees ||--o{ sessions : "ingresa con"
  devices |o--o{ sessions : "abre"
  branches {
    bigint id PK
    text name UK
    text timezone
  }
  stock_locations {
    bigint branch_id FK
    text kind "sellable, inspection"
  }
  devices {
    bigint branch_id FK "sucursal actual"
    text code UK "prefijo del recibo"
    text platform "windows, android"
    text status "pending, active, revoked"
    bytea credential_hash UK
  }
  employees {
    text username UK
    text password_hash
    timestamptz temporary_password_expires_at "nulo: clave definitiva"
    text pin_hash
    boolean is_owner
  }
  employee_branches {
    bigint employee_id PK
    bigint branch_id PK
    bigint role_id FK
  }
  roles {
    text code UK "solo los iniciales: cashier, seller"
    text name UK
  }
  permissions {
    text code PK
  }
  sessions {
    bytea token_hash UK
    bigint employee_id FK
    bigint device_id FK "nulo en la web"
    timestamptz expires_at
    timestamptz revoked_at
  }
```

- **La base protege**: un puesto por persona y sucursal, un equipo activo siempre con credencial, una zona de venta y una de inspección por sucursal, y una huella de 32 bytes en lugar de la credencial del equipo o de la sesión. De la clave y el PIN también se guarda solo la huella; eso lo cuida el servicio.
- **Permisos**: Go comprueba cada código y la tabla dice qué puesto lo tiene. La lista de `permissions` solo cambia con una migración: el rol de la API no puede escribirla.
- **Intentos fallidos**: la clave y el PIN se cuentan y se bloquean por separado.
- **Sesión del POS**: solo la abre la clave, y vence a las 12 horas. El PIN no crea otra: retoma esa con un token nuevo. Por eso ninguna columna dice con qué se abrió.
- **Código del equipo**: `P` y el número que sigue al mayor. Lo pone el servidor, de uno en uno.
- **Índices**: `employee_branches_branch_idx` (personal de una sucursal), `employee_branches_role_idx` (personas con un puesto), `sessions_active_employee_idx` y `sessions_active_device_idx` (revocar todo lo abierto de una persona o de un equipo perdido).

### 3.2 Catálogo

Archivo `04_catalog.sql`, propietario `catalog`.

```mermaid
erDiagram
  categories ||--o{ products : "agrupa"
  brands |o--o{ products : "fabrica"
  tax_classes ||--o{ products : "grava"
  tax_classes ||--o{ tax_rates : "cambia con fecha"
  products ||--|{ product_variants : "se vende como"
  product_variants ||--o{ variant_prices : "cuesta"
  branches |o--o{ variant_prices : "excepción de"
  bundles ||--|{ bundle_items : "incluye"
  product_variants ||--o{ bundle_items : "forma parte de"
  tax_rates {
    bigint tax_class_id PK
    date valid_from PK
    numeric rate "0.1500"
  }
  products {
    text name
    boolean requires_customer
    boolean is_published
  }
  product_variants {
    text sku UK
    text barcode UK
    text condition "new, open_box"
    text tracking "unit, quantity, none"
    integer warranty_days
  }
  variant_prices {
    bigint product_variant_id FK
    bigint branch_id FK "nulo es general"
    text kind "regular, offer"
    bigint price_minor
    timestamptz valid_from
    timestamptz valid_until
  }
  bundles {
    text name
    bigint price_minor
    timestamptz valid_until
  }
  bundle_items {
    bigint bundle_id PK
    bigint product_variant_id PK
    integer quantity
  }
```

- **Precio vigente**: primero la oferta y después el precio normal; en cada caso, el de la sucursal gana al general y el más reciente gana al anterior. Un precio no se edita, se agrega otro: así una venta sin internet se comprueba contra el precio que tenía.
- **La base protege**: SKU y código de barras únicos, un producto por nombre y marca, una presentación por nombre y condición dentro de su producto, un open box siempre con IMEI y sin garantía, una oferta siempre con fecha de fin.
- **Presentación**: «128 GB azul» nueva y open box son dos, y conviven. El nombre queda vacío cuando el producto tiene una sola. Cómo se cuenta (`tracking`) se corrige mientras no tenga existencias ni ventas: después lo impiden sus claves foráneas.
- **Combo**: cada producto sale de su inventario, y el precio se reparte entre sus líneas en proporción al precio normal. Los centavos que sobran van a las líneas con mayor resto.
- **IVA por línea**: el total de la línea se divide para 1 más la tarifa y se redondea al centavo; el IVA es la diferencia. Tres micas de USD 5 son 13,04 más 1,96. La factura electrónica del SRI lleva la base y el IVA de cada línea con dos decimales ([ficha técnica 2.30](https://www.sri.gob.ec/o/sri-portlet-biblioteca-alfresco-internet/descargar/786e17b8-3f77-47a8-b0e6-5968dcfaa10d/FICHA%20TE%CC%81CNICA%20COMPROBANTES%20ELECTRO%CC%81NICOS%20ESQUEMA%20OFFLINE%20Versio%CC%81n%202.30.pdf), §8.17 y anexo 3). La ficha no dice cuánta diferencia tolera entre la suma de líneas y el total: se comprueba en su ambiente de pruebas al hacer A03.
- **Índices**: `products_published_idx` (catálogo público por categoría), `variant_prices_start_key` (precio vigente de una variante), los únicos de `sku` y `barcode` (escaneo), `products_name_uidx` y `product_variants_name_uidx` (repetidos; el segundo también sirve para listar las presentaciones de un producto).

### 3.3 Clientes

Archivo `05_customers.sql`, propietario `customers`. Una tabla, `customers`: nombre, tipo y número de documento, teléfono y correo opcional.

- **La base protege**: un documento por ficha, cédula de 10 dígitos y RUC de 13. El dígito verificador lo comprueba la aplicación.
- **Índices**: el único por documento y `customers_phone_idx` (buscar por teléfono).

### 3.4 Inventario

Archivo `06_inventory.sql`, propietario `inventory`.

```mermaid
erDiagram
  stock_locations ||--o{ inventory_balances : "tiene"
  product_variants ||--o{ inventory_balances : "se cuenta en"
  product_variants ||--o{ inventory_units : "es un equipo de"
  stock_locations ||--o{ inventory_units : "guarda"
  inventory_units ||--|{ inventory_unit_imeis : "se identifica con"
  product_variants ||--o| variant_costs : "cuesta en promedio"
  operations ||--o{ inventory_movements : "causa"
  adjustment_reasons |o--o{ inventory_movements : "explica"
  inventory_units |o--o{ inventory_movements : "se mueve en"
  inventory_units |o--o{ stock_reservations : "se aparta en"
  operations ||--o{ inventory_discrepancies : "deja sin cubrir"
  inventory_balances {
    bigint location_id PK
    bigint product_variant_id PK
    integer on_hand
    integer reserved
  }
  inventory_units {
    bigint product_variant_id FK
    bigint location_id FK
    text status "in_stock, reserved, in_transit, sold, removed"
    bigint price_minor "solo open box"
    numeric unit_cost
    text note
  }
  inventory_unit_imeis {
    text imei PK
    bigint inventory_unit_id FK
    smallint slot "1 o 2"
  }
  inventory_movements {
    bigint operation_record_id FK
    text kind "opening, purchase, sale y otros"
    integer quantity "con signo"
  }
  stock_reservations {
    text status "active, consumed, released"
    timestamptz expires_at
  }
  inventory_discrepancies {
    integer missing_quantity
    text imei
    timestamptz resolved_at
  }
```

- **Dos formas de contar**: por cantidad en `inventory_balances`, y por equipo en `inventory_units`, donde cada celular es su propia existencia. La base impide mezclar las dos.
- **La base protege**: existencias nunca negativas, nada apartado por encima de lo que hay, un IMEI irrepetible aunque sea el segundo de otro equipo, una sola reserva activa por equipo y un solo descuento por operación.
- **Última unidad con internet**: la venta descuenta con una escritura condicional. Si dos personas cobran a la vez, una recibe «sin existencias».
- **Última unidad sin internet**: la segunda venta que llega se guarda completa, con su dinero. Lo que el inventario no cubre queda en `inventory_discrepancies` hasta que se revisa el conteo.
- **Reserva**: dura mientras se comprueba una transferencia o se entrega un pedido.
- **Índices**: `inventory_units_in_stock_idx` (disponibles de una variante por local), `inventory_balances_variant_idx` (existencias de toda la empresa), `inventory_movements_stock_idx` y `inventory_movements_unit_idx` (historial de un producto o de un equipo), `stock_reservations_expiry_idx` (liberar vencidas), `inventory_discrepancies_open_idx` (avisos pendientes).

### 3.5 Caja

Archivo `07_cash.sql`, propietario `cash`.

```mermaid
erDiagram
  branches ||--o{ cash_registers : "tiene"
  cash_registers ||--o{ cash_shifts : "abre"
  cash_shifts ||--o{ cash_movements : "registra"
  operations ||--o{ cash_movements : "causa"
  cash_movement_reasons |o--o{ cash_movements : "explica"
  cash_registers {
    bigint branch_id FK
    text name
  }
  cash_shifts {
    bigint branch_id FK
    bigint cash_register_id FK
    date business_date
    text status "open, closing, closed"
    bigint opening_minor
    bigint counted_minor
    bigint expected_minor
    bigint reviewed_by_id FK
  }
  cash_movements {
    text kind "sale, order_payment, refund, deposit, withdrawal"
    bigint amount_minor "con signo"
  }
```

- **La base protege**: un turno sin cerrar por cajón, un turno siempre de la sucursal de su cajón, un cierre con conteo y responsable, un asiento por operación y tipo.
- **Cierre**: el cajero cuenta antes de ver lo esperado. Si algún equipo tiene ventas sin enviar, el turno espera en `closing`. La dueña o el dueño revisa la diferencia después.
- **Venta que llega tarde**: se anota en su turno aunque esté cerrado. Lo contado y lo esperado al cerrar no cambian, así que la diferencia queda explicada.
- **Índices**: `cash_shifts_one_open_per_register_uidx` (el turno abierto), `cash_shifts_branch_history_idx` (cierres de un local), `cash_movements_shift_idx` (arqueo).

### 3.6 Ventas, devoluciones y pedidos

Archivo `08_sales.sql`, propietario `sales`.

```mermaid
erDiagram
  cash_shifts ||--o{ sales : "contiene"
  customers |o--o{ sales : "compra"
  employees ||--o{ sales : "vende"
  devices ||--o{ sales : "registra"
  sales ||--|{ sale_lines : "detalla"
  product_variants ||--o{ sale_lines : "se vende en"
  inventory_units |o--o{ sale_lines : "se entrega en"
  bundles |o--o{ sale_lines : "agrupa"
  sale_lines ||--o| sale_line_costs : "costó"
  sales ||--o{ sale_returns : "se devuelve en"
  return_reasons ||--o{ sale_returns : "explica"
  sale_returns ||--|{ sale_return_lines : "detalla"
  sale_lines ||--o{ sale_return_lines : "se devuelve en"
  customers ||--o{ special_orders : "encarga"
  special_orders |o--o| sales : "termina en"
  sales {
    bigint branch_id FK
    bigint cash_shift_id FK
    bigint sold_by_id FK
    text status "pending, confirmed, cancelled"
    text receipt_number UK "P1-000123"
    bigint net_minor
    bigint tax_minor
    bigint total_minor
    boolean is_offline
  }
  sale_lines {
    bigint sale_id PK
    integer line_no PK
    text imei
    numeric tax_rate
    integer quantity
    bigint unit_price_minor
    bigint net_minor
    bigint tax_minor
    bigint total_minor
    integer warranty_days
    integer returned_quantity
  }
  sale_returns {
    bigint branch_id FK
    bigint sale_id FK
    bigint cash_shift_id FK
    bigint approved_by_id FK
    bigint total_minor
  }
  special_orders {
    bigint customer_id FK
    text description
    bigint total_minor
    text status "requested, arrived, delivered, cancelled"
    bigint sale_id FK
  }
```

- **La base protege**: venta y turno de la misma sucursal, devolución solo donde se compró, un contador de lo devuelto que nunca pasa de lo vendido, un celular siempre con un IMEI de 15 dígitos, base más IVA igual al total, y ninguna rebaja a mano.
- **Estados**: `pending` mientras se espera una transferencia, con lo vendido apartado. `cancelled` solo desde `pending`. Una venta confirmada no se anula: se devuelve.
- **Recibo**: el código del equipo y su número. Cada equipo numera lo suyo, también sin internet.
- **Copias**: la línea guarda descripción, garantía, tarifa y precio del momento. Cambiar el catálogo no cambia un recibo.
- **Índices**: `sales_seller_history_idx` (cuánto vende cada empleado), `sales_branch_history_idx`, `sales_shift_idx`, `sales_customer_idx`, `sales_pending_idx` (transferencias por comprobar), `sale_lines_variant_sales_idx`, `sale_lines_imei_idx` (garantía por IMEI), `special_orders_open_idx` (pedidos por entregar).

### 3.7 Pagos

Archivo `09_payments.sql`, propietario `payments`.

```mermaid
erDiagram
  sales |o--o{ payments : "se paga con"
  special_orders |o--o{ payments : "se paga con"
  payment_methods ||--o{ payments : "clasifica"
  bank_accounts |o--o{ payments : "recibe"
  sale_returns |o--o| payments : "se aplica como"
  payments ||--o{ payment_refunds : "se reembolsa con"
  sale_returns |o--o{ payment_refunds : "origina"
  special_orders |o--o{ payment_refunds : "origina"
  payment_methods {
    text code UK
    text kind "cash, transfer, exchange"
  }
  payments {
    text status "pending, confirmed, cancelled"
    bigint amount_minor
    bigint tendered_minor "efectivo recibido"
    text reference "comprobante"
    bigint confirmed_by_id FK
    bigint refunded_minor
  }
  payment_refunds {
    bigint payment_id FK
    bigint amount_minor
    text status "pending, completed"
    text reference
  }
```

- **La base protege**: un comprobante bancario no se usa dos veces en la misma cuenta, una transferencia no se confirma sin su número y sin quien la vio, el efectivo recibido nunca es menor que lo cobrado, un contador de lo reembolsado que nunca pasa de lo pagado, y una devolución se aplica a una sola compra; si esa compra se anula, puede aplicarse a otra.
- **Cambio por otro producto**: la devolución vale como pago de la venta nueva (`exchange`). Devolver un cargador de USD 15 y llevar uno de USD 20 son un pago `exchange` de 15 y otro de 5.
- **Pedido**: el pago nace con el pedido y recibe su venta al entregar el equipo. Así el dinero entra una sola vez a la caja, el día en que se cobró.
- **Índices**: `payments_sale_idx`, `payments_special_order_idx`, `payments_bank_reference_uidx`, `payment_refunds_pending_idx` (transferencias que la tienda debe devolver).

### 3.8 Operaciones, sincronización, auditoría y eventos

Archivos `03_operations.sql` (propietarios `operations` y `sync`), `10_audit.sql` (`audit`) y `11_outbox.sql` (`outbox`).

```mermaid
erDiagram
  devices |o--o{ operations : "envía"
  employees ||--o{ operations : "ordena"
  devices ||--o{ sync_messages : "envía"
  devices ||--o| sync_progress : "avanza"
  sync_messages |o--o| operations : "se aplica como"
  operations |o--o{ audit_log : "deja rastro en"
  outbox_events ||--o{ outbox_deliveries : "se entrega a"
  operations {
    uuid operation_id UK
    text kind "sale.confirm"
    bytea fingerprint
    jsonb result
  }
  sync_messages {
    bigint device_id FK
    bigint sequence
    jsonb payload
    text status "received, applied, needs_review, conflict"
  }
  sync_progress {
    bigint device_id PK
    bigint last_applied_sequence
    bigint last_reported_sequence
  }
  sync_changes {
    bigint id PK "posición de descarga"
    text entity_type
    uuid entity_public_id
    boolean is_deleted
  }
  audit_log {
    text action
    text entity_type
    uuid entity_public_id
    text outcome "succeeded, denied"
    jsonb changes
  }
  outbox_events {
    text type "sale.confirmed.v1"
    jsonb payload
    timestamptz processed_at
  }
  outbox_deliveries {
    text destination
    text status "pending, claimed, delivered, needs_review"
    timestamptz next_attempt_at
    uuid claim_token
  }
```

- **La base protege**: una operación repetida no se registra dos veces, dos ventas del mismo equipo no comparten secuencia, y cada evento se entrega una vez por destino.
- **Reenvío**: el mismo `operation_id` con la misma huella devuelve el resultado guardado; con otra huella es un conflicto y se conserva como evidencia.
- **Turno de un celular sin internet**: si no lo conocía, el servidor usa el que estaba abierto en el cajón de su local a esa hora.
- **Solo inserción**: el rol de la API no puede modificar ni borrar `audit_log`, `inventory_movements` ni `cash_movements`. Ese permiso se quita a mano en la migración.
- **Índices**: `sync_messages_device_sequence_uidx` (huecos por equipo), `sync_messages_review_idx`, `sync_changes_branch_idx` (descarga desde una posición), `audit_log_entity_idx`, `audit_log_branch_idx`, `audit_log_employee_idx`, `outbox_events_pending_idx`, `outbox_deliveries_pending_idx` y `outbox_deliveries_claimed_idx` (trabajador).

## 4. Qué protege la base y qué protege el servicio

Cada regla de «La base protege» tiene su prueba en `backend/schema/schema_test.go`. Entre ellas: venta con un turno de otra sucursal, IMEI duplicado, dos turnos abiertos en un cajón, existencias negativas, operación repetida, descuento o asiento repetido, borrado con historial, celular sin IMEI, rebaja a mano, devolver de más, comprobante bancario repetido, transferencia sin comprobar y UUID que no es v4.

Una tabla no puede comprobar lo que depende de varias filas o de quién lo pide. Estas reglas van en los servicios, dentro de la misma transacción:

- las líneas suman el total de la venta, y los pagos también;
- el turno está abierto, y el equipo vendido está en ese local;
- el precio es el vigente cuando ocurrió la venta;
- quien aprueba una devolución es la dueña o el dueño, y quien cierra la caja es cajero;
- siempre queda una dueña o un dueño activo, porque nadie se da de baja a sí mismo;
- un puesto que tiene una persona activa no se desactiva;
- un producto que exige cliente no se vende como consumidor final;
- lo reembolsado más lo cambiado no supera lo devuelto;
- cada devolución o reembolso actualiza, con la fila bloqueada, `sale_lines.returned_quantity` o `payments.refunded_minor`, que son lo que la base limita;
- solo se devuelve una venta confirmada, y nunca un celular: con falla de fábrica se recibe por garantía;
- el IVA de cada línea sale de su tarifa;
- un movimiento o una reserva de un celular dice cuál es, y el IMEI de la línea es el del equipo entregado.

## 5. Lo que viene después entra sin rehacer nada

| Función | Cómo se conecta |
|---|---|
| Compras | Proveedores, pedidos y recepciones propias. La recepción genera movimientos `purchase` y actualiza `variant_costs`. |
| Traslados | Cabecera y líneas propias. Ya existen `transfer_out`, `transfer_in` y el estado `in_transit`. |
| Garantías | El reclamo apunta a la línea vendida, que ya guarda IMEI y días de garantía, y registra el envío al fabricante. |
| Facturación electrónica | Documentos propios que apuntan a `sales` y `sale_returns`, con su numeración. La línea ya tiene base, tarifa e IVA. Los códigos del SRI se agregan como columnas a `tax_rates` y `payment_methods`. |
| Fotos del catálogo | Tabla propia de `media` que apunta a `products`. |
| Cuenta de cliente en la web | Tabla de acceso que apunta a `customers`. |
| Reparaciones | Tablas propias que apuntan a `customers`. Un tipo más en `inventory_movements_kind_check` para los repuestos. |

## 6. Pendiente de contabilidad

- Qué productos van sin IVA y si alguno es exento en lugar de tarifa 0 %.
- Confirmar el redondeo por línea y cuándo se declara un pedido pagado por adelantado.
- Qué comprobante debe entregar la tienda mientras no haya facturación electrónica: hoy solo dan un recibo interno (A03).
- Desde qué importe hay que identificar al cliente aunque el producto no lo exija.
