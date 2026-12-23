# Tecnomóvil · Arquitectura interna del backend

**Decisión confirmada** · Monolito modular en Go con arquitectura hexagonal selectiva, [estándares internos](estandares-backend-go.md) y [SQL, Atlas, sqlc y pgx](convenciones-postgresql.md) sobre PostgreSQL. La API y el trabajador comparten módulos de Go y pueden ejecutarse en procesos distintos. Todas las sucursales de la empresa y todos los módulos utilizan el [esquema compartido `public`](convenciones-postgresql.md#alcance-del-esquema-compartido) de la base propia del proyecto.

Cada acción de negocio tiene **un responsable de coordinarla**. Si confirma una venta, `checkout` necesita que Inventario, Ventas, Pagos y Caja acepten la misma operación. Los llama directamente en Go con una sola transacción. Si hay que enviar un documento, persiste el encargo y libera la conexión antes de contactar al proveedor.

## 1. Qué se comunica con qué

```mermaid
flowchart TD
  H["HTTP · Huma / OpenAPI"] --> A["Identidad y alcance"]
  S["Sincronización del POS"] --> A
  A --> W["Caso de uso · checkout.Confirm o SyncSale"]
  W --> T["Una transacción pgx"]
  T --> M["Operaciones · Caja · Inventario · Ventas · Pagos"]
  T --> E["Auditoría · Eventos pendientes"]
  M --> DB[("PostgreSQL")]
  E --> DB
  DB --> J["Trabajador · solo datos confirmados"]
  J --> F["Facturación · notificaciones · descargas de cambios"]
  A --> R["Consultas de solo lectura"]
  R --> DB
```

| Necesidad | Mecanismo | Ejemplo |
|---|---|---|
| Una regla pertenece a un módulo | Método de su servicio | Catálogo publica una versión de precios. |
| Un fallo invalida toda la acción local | Un caso de uso llama a los servicios en orden dentro de `within` | Si falla Caja, se deshacen también venta y consumo de inventario. |
| El trabajo puede completarse después | Evento duradero en `outbox` y trabajador con reintentos | Crear y enviar un documento vinculado a una venta ya confirmada. |
| Hace falta leer varias áreas | SQL parametrizado de lectura en `reporting` | Resumen del turno con ventas, líneas y pagos agregados por separado. |
| Hay un proveedor externo | Adaptador con referencia estable y estado persistido | Preguntar por un pago de resultado incierto antes de decidir la siguiente acción. |

Las llamadas internas son funciones Go. Un evento describe un hecho ya confirmado, por ejemplo `sale.confirmed.v1`. El saldo que permite vender una unidad se actualiza de inmediato. Una caída del trabajador solo retrasa los efectos diferidos.

## 2. Paquetes y propiedad

```text
backend/
  cmd/api/                       servidor HTTP
  cmd/worker/                    tareas persistentes
  schema/                        tablas e índices en SQL, un archivo por módulo
  migrations/                    una historia Atlas y atlas.sum
  sqlc.yaml                      una salida por módulo
  internal/
    bootstrap/                   conecta pool, servicios, rutas y casos de uso
    platform/                    configuración, autenticación técnica y métricas
    transport/httpapi/           rutas Huma, validación y traducción de errores
    workflows/
      checkout/                  confirmar venta y devolver
      shifts/                    cierre y conciliación
      receiving/                 recibir una compra
    modules/
      inventory/
        service.go               operaciones que los demás pueden solicitar
        domain/                  reglas puras si hay suficiente complejidad
        query.sql                consultas de Inventario
        internal/store/          Go generado por sqlc, privado de Inventario
      sales/  payments/  cash/   mismo patrón según su complejidad
      ...
    shared/                      dinero, identificadores y tipos mínimos comunes
```

El adaptador HTTP transforma la petición en un comando tipado. El caso de uso decide el orden. Los módulos deciden si una operación es válida y son los únicos que escriben sus tablas. El dominio puro trabaja con valores y errores de negocio. `bootstrap` conoce las implementaciones y construye los servicios. Los módulos no importan casos de uso, rutas ni otros módulos de negocio. Si dos módulos necesitan colaborar, el caso de uso pasa identificadores o resultados entre ellos.

| Propietario | Responsabilidad y operaciones públicas ilustrativas |
|---|---|
| `identity`, `branches` | `identity`: empleados, puestos y sesiones. `branches`: sucursales, ubicaciones de existencias y dispositivos. Resolver alcance y autorizar una acción concreta. |
| `catalog`, `customers` | Cotizar una variante con su precio vigente, ofertas y combos. Resolver el cliente autorizado. Ventas conserva los datos históricos necesarios. |
| `inventory` | Saldos por ubicación, unidad física, IMEI, reservas, movimientos, tránsitos y faltantes por revisar. `Reserve`, `Consume`, `Receive`, `Quarantine`. |
| `purchasing` | Proveedores, pedidos, cantidades pendientes y recepciones documentadas. `AcceptReceipt`. |
| `sales` | Cabecera, líneas, precio pactado y devoluciones contra líneas originales. `Record`, `AcceptReturn`. |
| `payments` | Intenciones, confirmaciones, aplicaciones por método, conciliación y reversos. `Apply`, `RequestRefund`. |
| `cash` | Turnos, arqueos y asientos de efectivo. `LockOpen`, `Post`, `Close`. |
| `warranties` | Diagnóstico, cobertura y sustituciones. Un teléfono de cliente nunca aumenta la mercancía disponible. |
| `billing`, `media` | Estado fiscal y referencias al documento. Archivos, evidencia privada y derivados. Los procesadores de archivos quedan fuera de la transacción. |
| `operations`, `sync` | Identidad de la operación, huella y resultado. Sobres recibidos, secuencias, cursores y revisión de discrepancias. |
| `audit`, `outbox` | Evidencia del cambio y eventos para entrega posterior. El historial de auditoría se conserva aunque la entrega termine. |
| `reporting` | Consultas autorizadas entre tablas. Sin mutaciones ni decisiones de disponibilidad basadas en una proyección atrasada. |

**Límites verificables.** El segundo `internal/` de cada módulo impide importar su paquete de consultas desde fuera del módulo, como se comprobó en el ensayo. Es una [regla de paquetes Go](https://go.dev/doc/modules/layout). El compilador no analiza a qué tablas apunta el SQL. Incorporar a CI una prueba de dependencias con `go list -deps -json ./...` y revisar los `Imports` directos. Para SQL, mantener un mapa de tablas y funciones por propietario, analizar sentencias, incluidas CTE de escritura, y rechazar cambios ajenos. Revisar explícitamente funciones, disparadores y cascadas. Usar permisos de solo lectura en informes y un rol separado para migrar.

## 3. Quién abre y cierra la transacción

El caso de uso elige el límite. Su función `within`, sobre `pgx.BeginFunc`, abre la transacción, construye los servicios de ese flujo y ejecuta la función recibida (ejemplo: `backend/internal/workflows/access`). Cada `Bind(tx)` usa `store.New(tx)` con **el mismo** `pgx.Tx`. La conexión procede de un único pool por proceso. Los servicios reciben consultas tipadas, sin acceso al pool ni a `Commit`.

En la confirmación de venta, Catálogo resuelve una cotización versionada, Ventas calcula y conserva las líneas y sus importes, e Inventario devuelve las unidades y movimientos consumidos. Modelar importes finales en unidades menores con moneda explícita, tasas y costes con decimales exactos. Compartir ejemplos de redondeo entre Go y Dart.

**Contrato de ejecución**

1. Antes de abrir la transacción, autenticar y validar la estructura, el tamaño y la versión. Resolver empleado, dispositivo y sucursal desde la sesión y la autorización comprobada. Comprobar acceso a la operación también en cada reenvío y consulta de estado, conforme a la [guía de autorización de OWASP](https://cheatsheetseries.owasp.org/cheatsheets/Authorization_Cheat_Sheet.html).
2. Dentro, reclamar la clave de operación. Si ya existe, comprobar alcance y huella. Un duplicado válido devuelve el resultado original aunque el turno se haya cerrado después. Si es nueva, comprobar reglas mutables de acceso, turno, precios, existencias y pago con los bloqueos necesarios.
3. Ejecutar las llamadas en serie. El contexto transmite cancelación y plazo. La transacción se pasa explícitamente al construir los servicios. Quedan prohibidos los `BEGIN` anidados, las consultas por otra conexión y las goroutines que compartan la transacción. Reutilizar funciones internas que acepten los servicios del flujo cuando se compongan casos.
4. Persistir auditoría, eventos y resultado. Solo `within` hace `COMMIT` al terminar correctamente. Ante error o pánico, intentar `ROLLBACK` con un plazo de limpieza independiente. El resultado se entrega al cliente únicamente tras confirmar. Los intentos fallidos que deban auditarse se registran aparte, con su estado real.
5. Si se corta la conexión durante `COMMIT`, tratar el resultado como desconocido. Consultar por el ID original y, cuando proceda, repetir exactamente el comando. Mantener bloqueado el intento local y evitar un segundo cobro.

## 4. Casos de tienda y puntos de fallo

### Venta mixta de USD 230

**Preparar.** La caja guarda un UUID antes del primer envío. Una transacción breve reserva la unidad y crea una intención por USD 150 vinculada a la operación. Se confirma la transferencia fuera de PostgreSQL. Tras recibir evidencia verificada se guarda su referencia única y el importe. Si la respuesta es ambigua, la reserva queda retenida para conciliación.

**Confirmar.** Una segunda transacción de negocio usa la referencia guardada. Las fases `prepare` y `confirm` tienen claves de comando distintas vinculadas al mismo intento de venta. El registro idempotente de confirmación es independiente de la intención. La reserva se consume una vez.

| Paso | Efecto que debe quedar confirmado |
|---|---|
| Operaciones y Caja | Reclamar la confirmación y comprobar turno, terminal, empleado y sucursal. |
| Catálogo y Ventas | Validar la versión pactada. Guardar líneas que suman 23 000 centavos. |
| Inventario | Consumir la reserva, registrar salida y vincular la unidad física a la línea. |
| Pagos | Aplicar 15 000 de transferencia verificada y 8 000 de efectivo. Rechazar referencias usadas, de otro intento o con importe incompatible. |
| Caja | Guardar 10 000 recibidos, 2 000 de vuelto y un asiento neto de +8 000. |
| Auditoría, outbox y Operaciones | Conservar la evidencia, programar los efectos y guardar la respuesta estable con el identificador de venta. |

**Si falla el último paso**, se revierten todos los cambios de la confirmación. La intención y la evidencia previa permanecen. Un conciliador busca periódicamente pagos confirmados pendientes de aplicación, incluso si la API se cayó antes de registrar una incidencia. La dueña o el dueño puede completar el mismo intento o autorizar la devolución por referencia. Un fallo de impresión tras el commit permite reimprimir la misma venta con auditoría.

### Dos cajas y la última unidad

Para stock por cantidad, el módulo ejecuta una escritura condicional. Lo reservado no se vende. Validar cantidades positivas y agrupar líneas repetidas antes de actualizar.

```sql
UPDATE inventory_balances
SET on_hand = on_hand - $3
WHERE location_id = $1 AND product_variant_id = $2
  AND $3 > 0
  AND on_hand - reserved >= $3
RETURNING on_hand;
```

Con [Read Committed de PostgreSQL 17](https://www.postgresql.org/docs/17/transaction-iso.html), si otra caja modifica esa fila, la escritura espera y vuelve a evaluar la condición sobre la versión actualizada. Cero filas significa que la venta no puede consumir ese saldo. Una venta que usa una reserva propia consume a la vez el físico y su reserva, con comprobación del propietario. Para un teléfono con dos IMEI la unidad física es única. Verificar estado y ubicación en la misma escritura.

### Devolver una compra

Una devolución lleva su propio ID de operación. Ventas bloquea las líneas originales, verifica que la cantidad acumulada no exceda la vendida y registra el vínculo. Para un accesorio revendible de USD 30 pagado en efectivo, Inventario registra +1, Pagos registra −3 000 y Caja registra −3 000 en el turno autorizado actual. La venta original permanece intacta.

Un accesorio devuelto pasa a inspección antes de volver a estar disponible. Un celular no se devuelve: con falla de fábrica se recibe por garantía y se envía al fabricante. Para un reembolso externo, guardar solicitud y trabajo pendiente, comprobar la respuesta por referencia y confirmar el resultado en otra transacción. En un pago mixto limitar la devolución por método a lo efectivamente aplicado y aún no devuelto. La parte bancaria nunca genera una salida de efectivo automática. Solicitar la corrección fiscal correspondiente mediante un trabajo trazable.

### Vender una mica offline y cerrar el turno

1. La terminal conoce las existencias y el precio de su sucursal, USD 5, desde su última descarga. En una transacción local guarda venta, efectivo, secuencia 41 y mensaje pendiente. En desconexión total se cobra solo en efectivo. No hay cupo por dispositivo ni tope: la terminal avisa cuánto falta por enviar.
2. `sync` valida el sobre, la identidad del dispositivo y la evidencia del momento de venta. Entrega a `checkout` el mismo comando de negocio con su precio pactado. Cada dispositivo envía lo suyo directo al servidor.
3. El servidor procesa cada operación del lote en su propia transacción. Verifica duplicados antes de avanzar, bloquea el progreso del dispositivo y exige la secuencia siguiente. Si falta la 40, conserva la 41 pendiente y solicita la 40. Si corresponde, descuenta las existencias, registra venta y caja y avanza el progreso con el resultado. Si no alcanzan porque otro dispositivo vendió la misma unidad, la venta y su dinero se guardan igual, el saldo no baja de cero y el faltante queda en `inventory_discrepancies` para revisar el conteo.
4. Si se pierde la respuesta, el reenvío devuelve la misma venta. El POS aplica cambios y cursor juntos y sustituye el efecto provisional por el confirmado. La publicación para descarga asigna posiciones después del commit para evitar saltarse cambios.
5. Un cierre provisional declara la última secuencia. El cierre definitivo bloquea el turno para actualización, exige que no falten operaciones y concilia el efectivo. Los casos dudosos y los dispositivos revocados pasan a revisión con su evidencia. Una venta que llega tarde se anota en su turno aunque esté cerrado: lo contado y lo esperado al cerrar no cambian.

### Otros procesos

| Flujo | Límite de una transacción | Qué espera a otra acción |
|---|---|---|
| Compra parcial de 10 baterías | Compras acepta 6 contra el comprobante e Inventario recibe 6. Un duplicado no aumenta el saldo. | Recibir las 4 pendientes con otra recepción. |
| Traslado entre sucursales | Despachar retira del origen y deja en tránsito. | Recibir acredita solo las unidades aceptadas y documenta diferencias. |
| Garantía | Validar línea y unidad, registrar diagnóstico y vincular la sustitución al equipo original. | Notificar al cliente y generar documentos tras confirmar. |

## 5. Concurrencia, índices y reintentos

**Orden de acceso compartido.** Reclamo de operación → progreso de sincronización cuando aplique → turno → documento original → reservas → saldos y unidades → evidencia de pago → asientos y eventos. Ordenar cada conjunto por claves estables, por ejemplo ubicación, SKU y unidad. Un cierre que necesite progreso y turno sigue el mismo orden. La venta usa `FOR SHARE` en el turno y el cierre `FOR UPDATE` antes de leer los totales en la siguiente sentencia. Así se coordina el [bloqueo de filas](https://www.postgresql.org/docs/17/explicit-locking.html) sin mantener el turno bloqueado durante el conteo humano.

En accesos: equipo → persona → puesto → sesiones. Quien cambia a una persona retiene también su propia fila, y las dos en orden de ID: dos dueños que se dan de baja a la vez esperan en lugar de trabarse. Una fila que mencionan otras tablas, como un equipo, se retiene con `FOR NO KEY UPDATE`. `FOR UPDATE` choca con la clave foránea de cada alta que la menciona, incluida la auditoría, y puede causar un interbloqueo.

En el catálogo: producto o presentación → turno del SKU → índices únicos. El turno es un bloqueo consultivo de la transacción, y quien registra una presentación espera a quien registra otra: así dos altas a la vez no calculan el mismo número. Cada corrección retiene una sola fila.

Usar `Read Committed` con restricciones, escrituras condicionales y bloqueos concretos. Para reglas entre varias filas sin una fila común que bloquear, diseñar una fila de control o evaluar `Serializable` con pruebas de conflicto. En `40001` o `40P01`, permitir inicialmente dos reintentos adicionales con espera aleatoria y plazo global, repitiendo la [transacción completa](https://www.postgresql.org/docs/17/mvcc-serialization-failure-handling.html) con la misma identidad. No repetir automáticamente cobros externos ni errores de negocio.

| Acceso o garantía | Diseño inicial para las migraciones |
|---|---|
| Reenvío y colisión | `UNIQUE(operation_id)` y `UNIQUE(device_id, sequence)` para comandos secuenciados. Huella del contenido canónico versionado, sin campos de transporte. |
| Venta de inventario | PK `(location_id, product_variant_id)`, cantidades no negativas, reservas dentro del físico. Unicidad del IMEI y un índice único parcial por unidad con reserva activa. |
| Turnos y arqueo | Índice único parcial por cajón para turno abierto. Asientos por `(cash_shift_id, id)` y origen de asiento único por efecto. |
| Pagos y devoluciones | Referencia única por proveedor y cuenta. Índices por venta, línea original y operación. Una devolución parcial requiere controlar el acumulado bajo bloqueo. |
| Historial | Ventas por `(branch_id, occurred_at DESC, id DESC)`, líneas y pagos por `sale_id`. Paginar por cursor, agregar cada relación antes del JOIN. |
| Trabajos | Clave única de efecto, índice parcial de pendientes por `(next_attempt_at, id)` y otro de reservas vencidas. |

Diseñar también los índices de las claves foráneas según sus consultas y evitar duplicar PK o índices únicos. Revisar planes con `EXPLAIN (ANALYZE, BUFFERS)` sobre datos sintéticos crecientes y sesgados. Medir p95, p99, consultas por operación, espera de conexión, bloqueos, reintentos y antigüedad de la cola. Incluir informes y reconexiones durante ventas. Procesar varias líneas por lotes para evitar una consulta de precio o disponibilidad por producto.

**Errores públicos propuestos.** Una repetición idéntica y autorizada devuelve el resultado persistido. Una huella alterada o secuencia ocupada devuelve `409 operation_conflict`. Stock insuficiente devuelve `409 insufficient_stock`. Una acción sin permiso devuelve `403` y una referencia fuera del alcance se oculta. La respuesta contiene un código estable, el ID de correlación y una indicación de recuperación, sin exponer SQL ni datos de otra sucursal.

## 6. Después de confirmar y durante el despliegue

La misma transacción guarda el evento con ID, tipo, versión, sucursal, referencia y datos mínimos. El trabajador transforma cada evento en entregas con clave única por evento y destino. Crear las entregas y marcar el evento procesado en una transacción corta. Un trabajador reclama tareas con `FOR UPDATE SKIP LOCKED`, confirma su reserva y ejecuta el efecto fuera de PostgreSQL. Al terminar, actualiza el estado solo si conserva el token de reserva. Una reserva vencida permite recuperar el trabajo.

Asumir entrega **al menos una vez**. Si el proveedor recibió el mensaje y el trabajador murió antes de guardar el resultado, consultar por referencia o reutilizar una clave idempotente aceptada por el proveedor. Si ninguna es posible y repetir causaría un perjuicio, enviar a revisión. Separar los estados de venta, pago, impresión y documento fiscal.

Mantener el presupuesto inicial de conexiones de cuatro por API y dos por trabajador en cada versión. Son doce durante la coexistencia de dos versiones, sujeto al límite efectivo del rol y del servidor compartido. Los informes se limitan dentro de ese presupuesto. El módulo de negocio no depende de cómo se inició el proceso. Las consolas independientes, `task dev` y el VPS ensamblan los mismos casos de uso.

**Trabajo de tres desarrolladores.** Si una persona modifica Inventario, otra Pagos y otra el flujo de venta, acuerdan primero firmas, errores e invariantes del escenario común. Cada una prueba con una base aislada. `backend/schema` declara tablas e índices, Atlas produce un historial lineal revisado y sqlc genera por módulo leyendo esas migraciones. Al integrar, actualizar la rama y regenerar solo las revisiones propias aún no compartidas. Validar el historial, reconstruir desde cero y probar actualización desde la versión anterior. Un único paso de despliegue aplica migraciones compatibles con ambas versiones. Retirar columnas o contratos después de drenar la versión anterior y resolver las colas antiguas de terminales.

## 7. Aceptación

Los casos de control, responsables y criterios para el piloto están en el [plan de verificación](plan-verificacion.md). Los resultados de ensayos aislados sirven para diseñar las pruebas de integración del producto.
