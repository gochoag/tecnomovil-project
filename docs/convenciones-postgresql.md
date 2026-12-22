# Tecnomóvil · Convenciones de PostgreSQL 17

**Decisión confirmada** · Un único esquema de aplicación compartido, `public`, en la base de datos propia de Tecnomóvil. Se mantiene BIGINT interno y UUID v4 público.

## Alcance del esquema compartido

Todos los módulos y sucursales usan las mismas tablas de la empresa. El servidor PostgreSQL del VPS puede alojar otras bases de datos. Cada entorno de Tecnomóvil tiene su propia base y cada desarrollador trabaja en una copia aislada con la misma estructura.

- **Propiedad.** Ventas escribe en `public.sales` y `public.sale_lines`. Pagos escribe en `public.payments`. Los informes autorizados pueden unirlas por `sale_id`. El coordinador llama a cada módulo dentro de la misma transacción.
- **Sucursales.** Las tablas operativas identifican la sucursal mediante `branch_id` o una relación inequívoca con su padre. Validar en cada operación el alcance del usuario y del dispositivo. El catálogo común puede compartirse sin duplicar productos por sucursal.
- **Migraciones.** Ent describe las entidades. Atlas mantiene un historial lineal para la base y un único paso de migración por despliegue. sqlc conserva las consultas y el código generado privados de cada módulo. Revisar nombres de tablas, índices y vistas entre módulos antes de integrar.
- **Permisos.** Reservar la creación y modificación de objetos al rol de migraciones. La API y el trabajador usan roles de ejecución sin propiedad de las tablas ni permiso de creación en el esquema. Verificar que `public` sea el esquema de aplicación efectivo y que ningún rol no confiable pueda crear objetos en la [ruta de búsqueda de PostgreSQL](https://www.postgresql.org/docs/17/ddl-schemas.html#DDL-SCHEMAS-PATH). El nombre del esquema no concede acceso público a los datos.

## 1. Cómo nombrar una nueva tabla

1. Elegir el propietario en el [mapa de módulos](arquitectura-interna-backend.md). Usar el nombre del concepto en inglés, plural y `snake_case`.
2. Usar letras ASCII minúsculas, dígitos y guion bajo. Empezar con una letra. Evitar nombres que exijan comillas, palabras reservadas, `tbl_`, sufijos de años y nombres de sucursal. [PostgreSQL limita los identificadores a 63 bytes por defecto](https://www.postgresql.org/docs/17/sql-syntax-lexical.html). Si el nombre crece, usar una frase corta que siga identificando la relación o regla. Evitar truncarlo automáticamente.
3. Elegir una PK interna, decidir si la entidad necesita referencia externa y declarar qué datos son obligatorios. Añadir las restricciones de integridad y los índices justificados por consultas o referencias antes de entregar la migración.

| Entidad Go | Tabla | Ejemplos de columnas | Propietario |
|---|---|---|---|
| `Branch` | `branches` | `id`, `public_id`, `name` | Sucursales |
| `Device` | `devices` | `branch_id`, `public_id` | Sucursales e instalaciones |
| `CashShift` | `cash_shifts` | `branch_id`, `device_id`, `opened_at`, `closed_at` | Caja |
| `ProductVariant` | `product_variants` | `id`, `sku` | Catálogo |
| `Sale` | `sales` | `branch_id`, `shift_id`, `occurred_at`, `total_minor` | Ventas |
| `SaleLine` | `sale_lines` | `sale_id`, `line_no`, `product_variant_id`, `quantity` | Ventas |
| `Payment` | `payments` | `sale_id`, `method`, `amount_minor` | Pagos |
| `InventoryBalance` | `inventory_balances` | `location_id`, `product_variant_id`, `on_hand` | Inventario |

`sales` contiene cabeceras. `sale_lines` utiliza el padre en singular como modificador. Una asociación pura como `role_permissions` puede tener PK `(role_id, permission_id)`. Si el permiso se busca en sentido inverso, evaluar un índice por `(permission_id, role_id)`. Cuando el vínculo adquiere identidad, historial o estados, nombrar el proceso de negocio, por ejemplo `stock_transfers`.

## 2. Columnas y tipos

| Significado | Convención | Aplicación |
|---|---|---|
| PK central | `id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY` | Usar `int64` en Go. Las tablas de detalle pueden usar una PK compuesta si tienen una posición estable. |
| Identidad pública | `public_id uuid NOT NULL DEFAULT gen_random_uuid() UNIQUE` | ID en URL y respuesta. Conservar el v4 recibido de una terminal autorizada al sincronizar. |
| Referencia interna | Nombre singular o rol seguido de `_id`, del mismo tipo que la clave referenciada | `sale_id`, `shift_id`, `approved_by_id`, `source_branch_id`, `destination_branch_id`. |
| Operación | `operation_id uuid` para la clave de idempotencia del comando | Es una identidad de protocolo, distinta del recurso. Si se referencia la fila interna, usar `operation_record_id bigint`. |
| Códigos | `text` con alcance de unicidad explícito | `sku` es el código de la variante. `product_variant_id` es su FK. IMEI y números comerciales se conservan como texto. |
| Importe final | `bigint` y sufijo `_minor` | `total_minor = 23000` con `currency_code = 'USD'`. La moneda puede heredarse de la cabecera si el modelo garantiza una sola moneda. |
| Coste y tasa | `numeric(p,s)` con precisión, escala y unidad documentadas | `unit_cost`, `tax_rate`. Acordar límites y redondeo con negocio. Evitar tipos flotantes para dinero. |
| Cantidad y orden | `quantity`, `line_no`, `sequence` | Enteros con `CHECK` de rango. `sequence` identifica el orden dentro del dispositivo y turno. |
| Instante | `timestamptz` y sufijo `_at` | `occurred_at` representa el hecho. `created_at` registra la creación central. `closed_at` puede ser nulo mientras el turno está abierto. |
| Día de negocio | `date` y sufijo `_date` | `business_date` se determina con la zona y la política de cierre de la sucursal. |
| Estado y booleanos | `status`, `is_active`, `has_warranty` | Modelar estados mutuamente excluyentes con un estado válido. Evitar banderas que se contradigan. |

Usar `NOT NULL` para datos obligatorios. Reservar `NULL` para ausencia con significado. Evitar `0` como FK inexistente y fechas ficticias. Añadir `updated_at` solo si se mantiene al cambiar la fila. `DEFAULT now()` inicializa la columna al insertar. Auditar ajustes, anulaciones y devoluciones con registros vinculados. No aplicar `deleted_at` indiscriminadamente a movimientos financieros.

`uuid` comprueba el formato del dato. [`gen_random_uuid()` genera v4](https://www.postgresql.org/docs/17/functions-uuid.html), pero un valor proporcionado explícitamente sustituye al predeterminado. Validar versión y variante en las entradas offline. `sales_public_id_v4_check` muestra una segunda comprobación en PostgreSQL. Un UUID público requiere la misma autorización de objeto y sucursal que cualquier otra referencia.

### Texto y validación · Decisión confirmada

Usar `text` y restricciones `CHECK` con nombre para reglas comerciales. Aplicar `NOT NULL` donde el dato sea obligatorio y `UNIQUE` en el ámbito adecuado. Una descripción libre no necesita un límite arbitrario de 255 caracteres. Fijar topes de carga en la API y el POS. Para nombres, normalizar según la política acordada y comprobar contenido significativo. Para códigos, preservar ceros y rechazar excesos. `char_length` mide caracteres y `octet_length` mide bytes. En Go validar UTF-8 y aplicar la misma unidad.

En el ensayo de Ent 0.14.5 con Atlas 1.4.7, `MaxLen` contó bytes y `MaxRuneLen` puntos de código. Ninguno impuso el límite de la columna en el DDL obtenido. Como el ejecutable usa sqlc y pgx, declarar las reglas persistentes con `entsql.Checks` y probar una escritura SQL directa. Cada restricción tiene un nombre estable para traducir el SQLSTATE 23514.

### Estados y catálogos · Criterio recomendado para implementar

| Tipo de dato | Elección | Ejemplos |
|---|---|---|
| Lista de valores controlada por el código | `text NOT NULL` con `CHECK` | Estado de venta, cobro, documento fiscal, reparación, reintento y movimiento de inventario |
| Opción configurable con nombre, vigencia o disponibilidad | Tabla de referencia con PK bigint y código estable único | Métodos de pago, motivos de devolución y tipos de incidencia configurables |
| Vocabulario técnico cerrado con beneficio medido | Excepción documentada con `ENUM` nativo | Sin candidatos obligatorios en el primer alcance |

**Ventas.** Ejemplo reducido de un conjunto de estados. Cada uno de los flujos de venta, pago, impresión y facturación tiene su propio estado. Los abonos y reembolsos parciales se conservan como operaciones vinculadas. El estado no sustituye sus importes.

```sql
CONSTRAINT sales_status_check
    CHECK (status IN ('pending', 'confirmed', 'cancelled', 'refunded'))
```

El dominio define las transiciones y quién puede solicitarlas. El UPDATE verifica el origen esperado en la misma transacción que los movimientos y la auditoría.

```sql
UPDATE sales SET status = 'confirmed'
WHERE id = $1 AND branch_id = $2 AND status = 'pending'
RETURNING id;
```

Si no hay fila, consultar el resultado idempotente autorizado o devolver conflicto según el caso. Evitar que un segundo intento genere otro asiento. Un CHECK de pertenencia por sí solo admitió el retroceso de `refunded` a `pending` durante el ensayo.

**Pagos.** `payment_methods` guarda `id`, `code UNIQUE`, `name` e `is_active`. Usar `public_id` si sale del servidor. `payments.payment_method_id` referencia la PK con `ON DELETE RESTRICT` y cobertura de índice. Nunca reutilizar un código con otro significado. Para etiquetas históricas inmutables guardar una instantánea o una versión. Añadir configuración por sucursal cuando la política lo requiera. El ejemplo utiliza un método global.

```sql
SELECT id FROM payment_methods
WHERE code = $1 AND is_active
FOR UPDATE;
```

Ejecutar la comprobación y el alta local en la misma transacción breve. La prueba utilizó `INSERT ... SELECT ... FOR UPDATE`. Con alta concurrencia evaluar `FOR SHARE` para permitir lectores concurrentes y bloquear la desactivación hasta confirmar. Una FK solo exige existencia. Desactivar impide nuevas operaciones y conserva la consulta histórica. Una venta offline anterior a la baja se concilia contra la autorización y versión vigentes al vender. Una etiqueta nueva que requiere integración bancaria también necesita soporte explícito del adaptador.

**Índices.** Para la cola de pendientes por sucursal, comparar un índice general por `(status, branch_id, occurred_at DESC, id DESC)` y uno parcial por `(branch_id, occurred_at DESC, id DESC) WHERE status = 'pending'`. Elegir con los planes de la consulta preparada real. En la muestra de 30.000 filas, el parcial ocupó 80 KiB y el general de texto 2.600 KiB. Al coexistir se usó el general. Una copia con solo el parcial sí lo usó. Para el historial sin filtro de estado conservar el índice específico por sucursal. No crear índices por cada estado automáticamente.

**Evolución compatible.** Publicar lectores que toleren el valor nuevo en la API, los trabajos, informes y terminales. Ampliar la restricción antes de habilitar escritores. Retirar valores solo tras migrar los históricos, revisar colas y retirar lectores incompatibles. En tablas grandes ensayar el patrón `ADD CONSTRAINT ... NOT VALID` y `VALIDATE CONSTRAINT` en fases. Revisar el orden de sustitución y los bloqueos del SQL propuesto por Atlas. En la [documentación de PostgreSQL](https://www.postgresql.org/docs/17/sql-altertable.html) se explican los efectos de estas operaciones.

**Resultado de la comparación.** En PostgreSQL 17.12, con 30.000 ventas, tres sucursales, 5 % pendientes y seis rondas medidas, los tres modelos aprovecharon su índice compuesto. Medianas de los lotes, 337 ms para ENUM, 304 ms para CHECK y 519 ms para FK. Las duraciones se solaparon y el orden cambió entre ensayos. El ENUM ocupó menos espacio. La FK añadió un JOIN al informe por código. Los resultados respaldan elegir por comportamiento y evolución. No dimensionan el VPS.

**Compatibilidad.** `field.Enum` de Ent generó `character varying` sin validar el conjunto en PostgreSQL y sqlc aceptó una cadena ajena. Usar `field.Text` y `entsql.Checks`. La prueba de ENUM nativo utilizó SQL versionado separado con Atlas Community. sqlc produjo un tipo Go y constantes. La vía declarativa [documentada por Ent](https://entgo.io/docs/migration/enum-types/) con `composite_schema` requiere Atlas Pro. Para [añadir un valor ENUM](https://www.postgresql.org/docs/17/sql-altertype.html) confirmar la revisión antes de utilizarlo. [Retirarlo o reordenarlo](https://www.postgresql.org/docs/17/datatype-enum.html) exige recrear el tipo.

## 3. Restricciones e índices

Usar sufijos consistentes. En tablas y columnas sencillas se aceptan los nombres convencionales que genera PostgreSQL cuando coinciden con la tabla. Nombrar explícitamente reglas compuestas, chequeos, índices y cualquier restricción utilizada al traducir errores en Go. Revisar el nombre físico que realmente entrega Atlas.

| Objeto | Patrón | Ejemplo |
|---|---|---|
| Clave primaria | `<tabla>_pkey` | `sale_lines_pkey` |
| Clave foránea | `<tabla>_<columnas>_fkey` | `payments_sale_id_fkey` |
| Restricción única | `<tabla>_<columnas>_key` | `sales_public_id_key` |
| Regla de validación | `<tabla>_<regla>_check` | `cash_shifts_chronology_check` |
| Índice de consulta | `<tabla>_<acceso>_idx` | `sales_branch_history_idx` |
| Índice único parcial o de expresión | `<tabla>_<regla>_uidx` | `cash_shifts_one_open_per_device_uidx` |

Los índices comparten espacio de nombres con otras relaciones del esquema. Incluir siempre el nombre de la tabla. Usar `UNIQUE` para una regla incondicional de columnas normales. Usar un [índice único parcial](https://www.postgresql.org/docs/17/indexes-partial.html) para condiciones sobre un subconjunto.

```sql
CREATE UNIQUE INDEX cash_shifts_one_open_per_device_uidx
    ON cash_shifts (device_id)
    WHERE closed_at IS NULL;
```

El ejemplo supone una instalación de caja por dispositivo y considera cerrado el turno al completar el cierre definitivo. Si una terminal puede cambiar de equipo o hay cierres provisionales, revisar la clave estable y el predicado con el flujo de Caja.

### Evitar duplicados y huecos

Las [PK y restricciones únicas](https://www.postgresql.org/docs/17/ddl-constraints.html) crean sus propios índices. Una FK no crea automáticamente un índice en la tabla hija. Revisar su cobertura al declarar la FK. Considerar el [orden de columnas en índices B-tree](https://www.postgresql.org/docs/17/indexes-multicolumn.html).

| Operación | Índice que se utiliza o se propone | Decisión |
|---|---|---|
| Consultar venta por URL | `sales_public_id_key` | El UUID ya identifica una sola venta. Filtrar la sucursal autorizada en la consulta. |
| Listar líneas de una venta | `sale_lines_pkey (sale_id, line_no)` | Ya empieza por `sale_id`. Evitar un índice adicional equivalente. |
| Consultar pagos de una venta | `payments_sale_idx (sale_id)` | La PK propia de Pagos solo contiene `id`. |
| Revisar ventas de una variante | `sale_lines_variant_sales_idx (product_variant_id, sale_id)` | La PK de la línea tampoco empieza por la variante. |
| Arqueo por sucursal y turno | `sales_shift_idx (branch_id, shift_id)` | Usar ambos filtros. El historial por fecha no cubre esta pareja. |
| Historial de sucursal | `sales_branch_history_idx (branch_id, occurred_at DESC, id DESC)` | Orden estable aunque varias ventas tengan el mismo instante. |

Para la siguiente página del historial usar `(occurred_at, id) < ($2, $3)` y el mismo orden del índice. La API transforma la posición en un cursor opaco y devuelve el UUID como identidad pública. Este cursor de navegación es independiente del cursor de entrega de cambios offline.

## 4. Una FK que protege la sucursal

Si existen la sucursal Norte y el turno 1 de Centro, dos FK simples pueden aceptar la combinación errónea. Exigir que el par completo exista en Caja.

```sql
ALTER TABLE cash_shifts
    ADD CONSTRAINT cash_shifts_branch_id_id_key UNIQUE (branch_id, id);

ALTER TABLE sales
    ADD CONSTRAINT sales_branch_id_shift_id_fkey
    FOREIGN KEY (branch_id, shift_id)
    REFERENCES cash_shifts (branch_id, id) ON DELETE RESTRICT;
```

Este fragmento explica la regla que se debe declarar al crear las tablas. El par único cuesta un índice adicional aunque `id` ya sea único. Permite referenciar la pareja y realizar consultas por sucursal. Si la filial se infiere siempre de un único padre, como en `sale_lines → sales`, se puede omitir `branch_id` en la hija. Evitar duplicar la sucursal en cada tabla sin una consulta o restricción que lo justifique.

**Acciones de borrado.** Preferir `ON DELETE RESTRICT` para ventas, turnos, pagos y cualquier dato con valor histórico. Autorizar `CASCADE` solo en dependientes que carecen de vida propia y que es correcto eliminar junto con el padre, por ejemplo líneas de un carrito temporal. Usar `SET NULL` si el vínculo es opcional y la fila conserva significado sin él. Mantener claves internas estables y el comportamiento predeterminado `ON UPDATE NO ACTION`. Una FK no comprueba que el turno esté abierto ni que el empleado esté autorizado. Esas comprobaciones corresponden al caso de uso de la venta.

## 5. Entrega entre Windows, Linux y macOS

1. **Autor.** Definir el modelo Ent en singular, por ejemplo `SaleLine`. Fijar la [tabla mediante anotación](https://entgo.io/docs/schema-annotations/) cuando corresponda, el índice mediante [`StorageKey`](https://entgo.io/docs/schema-indexes/) y el nombre de una FK simple mediante [`edge.Symbol`](https://entgo.io/docs/schema-edges/). Evitar nombres inferidos que cambien al renombrar una relación Go.
2. **Revisor de datos.** Revisar el SQL de Atlas, tipos, nulabilidad, nombres, política de borrado y coste de índices. Para reglas compuestas o parciales verificar el DDL real y una segunda comparación tras aplicar la migración. Si el modelo no representa alguna regla, documentar y preservar su SQL en el historial antes de aceptar otra diferencia de Atlas.
3. **Revisor de aplicación.** Compilar las consultas sqlc y validarlas en una base efímera migrada. Comprobar el informe, los errores y los planes. En pgx discriminar por SQLSTATE y nombre de restricción estable, sin analizar frases del mensaje. Por ejemplo `23505` puede representar un turno duplicado o un UUID ya usado. Los dos conflictos requieren respuestas distintas.

Rotar los papeles. La base auxiliar de comparación, la base de cada desarrollador y la base de integración son independientes. Atlas mantiene un historial lineal, con prefijos de versión únicos, revisión de funciones SQL y `atlas.sum`. Regenerar solo borradores propios que nunca se hayan publicado. Corregir las revisiones publicadas con una nueva migración. sqlc lee las mismas revisiones. Validar tanto una instalación limpia como la actualización de datos antiguos y la repetición sin cambios. Seguir el [plan de verificación](plan-verificacion.md).
