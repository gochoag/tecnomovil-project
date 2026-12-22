# Tecnomóvil · Estándares internos del backend en Go

**Decisión del equipo** · Opción C. El backend será un monolito modular con arquitectura hexagonal selectiva. Un módulo sencillo puede llamar a sqlc directamente. Una regla de negocio independiente vive en Go puro. Una integración sustituible usa un contrato pequeño definido por el consumidor.

Esta guía concreta las convenciones iniciales para los tres desarrolladores. Se aplica a la API y al trabajador. Las rutas bajo `backend/` describen la estructura acordada para implementarlo.

## 1. Cómo decidir dónde escribir código

| Decisión | Criterio de revisión | Ejemplo |
|---|---|---|
| Añadir una operación al servicio | Una validación local y una consulta resuelven el caso | Crear una categoría y traducir un slug duplicado |
| Extraer `domain/` | Podemos describir entradas, reglas y resultado sin almacenamiento, red ni sesión | Calcular el neto de una línea y rechazar descuentos excesivos |
| Añadir un puerto y un adaptador | Hay una dependencia externa o una sustitución concreta que merece probarse | Consultar el estado de una transferencia con dos bancos |
| Crear un caso en `workflows/` | El resultado depende de varios propietarios de datos | Confirmar venta, descontar stock y registrar caja |
| Crear una consulta de lectura | Solo se necesitan datos combinados para visualización o exportación | Resumen de turno con pagos y devoluciones |

Las decisiones se pueden combinar. Un módulo puede tener dominio y adaptadores. La cantidad de archivos o de filas en una tabla no define el nivel. Antes de crear una interfaz de repositorio, explicar en la revisión qué implementación o fallo hay que sustituir. Evitar interfaces que reproduzcan toda la API de sqlc.

## 2. Estructura y dependencias permitidas

```text
backend/
  cmd/api/main.go                      arranque HTTP
  cmd/worker/main.go                   arranque del trabajador
  schema/                              tablas e índices en SQL, por propietario
  migrations/                          revisiones Atlas y atlas.sum
  sqlc.yaml                            salida privada por módulo
  internal/
    bootstrap/                         constructores, configuración y transacciones
    platform/                          pool, reloj, logs y recursos técnicos
    transport/httpapi/                 Huma, DTO y respuestas de error
    workflows/checkout/
      confirm.go                       orquestación de la venta
      refund.go                        devolución
      confirm_test.go                  pruebas del flujo
    modules/
      categories/
        service.go                     alta y normalización
        query.sql
        internal/store/                generado por sqlc
      sales/
        service.go                     entrada y persistencia
        domain/
          price.go                     cálculo puro
          price_test.go
        query.sql
        internal/store/
      payments/
        service.go                     aplicar evidencia ya verificada
        verify.go                      contrato Verifier y validación
        adapters/bank/                 traducción del proveedor
        query.sql
        internal/store/
    shared/                            valores comunes sin dependencias de negocio
```

El árbol muestra los paquetes pertinentes. Para Inventario, Caja, Sincronización y los demás propietarios consultar el [mapa completo](arquitectura-interna-backend.md). Crear cada archivo cuando tenga una responsabilidad concreta. El nombre `categories` identifica el ejemplo. Si la operación pertenece a `catalog`, conservar allí una única implementación.

| Paquete | Puede depender de | Límite |
|---|---|---|
| `cmd` y `bootstrap` | Implementaciones, configuración y constructores | Ensamblar, iniciar y detener. Las políticas pertenecen al negocio. |
| `transport/httpapi` | Caso de uso o servicio autorizado de un módulo | Convertir datos, resolver identidad, validar forma y traducir errores. Sin SQL ni cálculos comerciales. |
| `workflows` | API pública de los módulos, valores compartidos y función de transacción | Ordenar llamadas y decidir el límite atómico. Sin consultas de negocio propias. |
| Servicio de módulo | Dominio propio, consultas propias y contratos que consume | Modifica solo sus tablas. La cooperación con otro módulo pasa por el caso de uso. |
| `domain` | Valores propios, tipos comunes puros y biblioteca estándar apropiada | Sin Huma, pgx, sqlc, HTTP, lectura de entorno, reloj global ni efectos externos. Recibe tiempos y políticas como datos. |
| Adaptador | Contrato del consumidor y biblioteca externa | Traduce errores y formatos. `bootstrap` lo inyecta para evitar ciclos. |
| `shared` | Valores estables sin dependencias de los módulos | Evitar acumular reglas de negocio o helpers sin propietario. |

**Frontera técnica.** El segundo `internal/` de `sales/internal/store` hace privadas las consultas de Ventas según las [reglas de paquetes Go](https://go.dev/doc/modules/layout). Evitar que las firmas públicas devuelvan filas de sqlc. Los tipos de transporte y los de persistencia se convierten en sus respectivos límites. Revisar también el SQL escrito a mano, las funciones y las cascadas. Una barrera de importación no impide un `UPDATE` contra una tabla ajena.

## 3. Convenciones de programación

| Tema | Regla del equipo |
|---|---|
| Formato | `gofmt`, UTF-8, finales LF y nombres de archivo en minúsculas con `_`. Mantener la misma versión de Go y generadores en Windows, Linux, macOS y CI. |
| Nombres | Identificadores y contratos en inglés. Documentación interna en español. Usar `OperationID`, `SKU`, `HTTP`, `NetMinor`, `Confirm` y `Reserve`. Paquetes cortos como `sales` y `cash`. Evitar `utils`, `Manager` y `BaseRepository` sin responsabilidad definida. |
| API pública | Exportar lo necesario, documentar el contrato y sus efectos. Usar `New` para construcción y `Bind(tx)` para un servicio que usa la transacción actual. Inyectar dependencias en `bootstrap`. |
| Parámetros | `ctx context.Context` primero cuando haya E/S o cancelación. Pasar explícitamente actor, comando y dependencias. Agrupar varios ID o importes del mismo tipo en estructuras con campos nombrados. |
| Identidad | El UUID de operación se conserva en reintentos. Distinguir ID de operación, venta, turno y referencia bancaria. El cliente envía la intención. El servidor determina permisos, sucursal, política y precio desde fuentes autorizadas. |
| Dinero y tiempo | Enteros `int64` en unidad menor para importes finales, con moneda explícita en la operación. Validar rango, signo, moneda y desbordamiento. Decimales exactos para tasas y costes. Registrar instante UTC, zona de sucursal y día operativo por separado. |
| Errores | Devolver errores de negocio identificables. Usar `errors.Is` o `errors.As` y `%w` para preservar una causa que el llamador deba reconocer. Traducir errores técnicos en el límite correspondiente. Reservar `panic` para fallos irrecuperables de programación. |
| Concurrencia | Propagar plazos y cancelación. Cada goroutine debe tener propietario y finalización. Ejecutar las llamadas que comparten `pgx.Tx` en serie. El trabajo que debe sobrevivir a una caída se persiste. |
| Observabilidad | Registrar un fallo una vez en el límite responsable. Incluir correlación, operación, módulo, duración y código estable. Separar auditoría comercial de diagnóstico. Omitir credenciales, evidencias bancarias, documentos y cuerpos completos. |
| Generación | Versionar migraciones y código sqlc. Modificar la fuente, regenerar y revisar el diff. Conservar las migraciones ya publicadas. |

Referencias para resolver dudas de estilo y semántica en las revisiones del equipo incluyen las [convenciones de Go](https://go.dev/wiki/CodeReviewComments) y la [guía de errores de Go](https://go.dev/blog/go1.13-errors).

## 4. SOLID aplicado al mostrador

| Principio | Cómo se aplica | Qué pedir en revisión |
|---|---|---|
| **S · Responsabilidad única** | `checkout.Confirm` coordina, Ventas calcula el neto, Pagos distribuye el cobro y Caja registra efectivo. | Si cambia el redondeo, identificar una única política responsable y su prueba. |
| **O · Abierto a extensión** | Se añade un adaptador bancario que cumple `Verifier` y se registra en `bootstrap`. | El proveedor nuevo no requiere modificar el cálculo de descuentos ni el flujo de Caja. Si cambia la regla comercial, sí se cambia el dominio. |
| **L · Sustitución de Liskov** | Un banco que responde con texto y otro con códigos numéricos deben coincidir sobre qué significa «confirmado». | Correr la misma prueba de contrato en cada adaptador. Un estado pendiente jamás puede producir éxito, aunque la firma de Go coincida. |
| **I · Segregación de interfaces** | El conciliador necesita verificar por referencia. Un proceso autorizado de reembolso puede requerir otro puerto. | Evitar exigir `Refund` o `Charge` a un lector de transferencias. |
| **D · Inversión de dependencias** | Pagos define `Verifier` en su propio paquete. El adaptador implementa el contrato y `bootstrap` selecciona la implementación. | El consumidor desconoce el SDK del banco. El adaptador traduce sus datos a valores de Pagos. |

### Categorías · Servicio directo

Al crear la categoría Micas, `categories.Service.Create` recorta el nombre, normaliza el slug y valida el formato. La restricción única decide el conflicto entre dos altas concurrentes. Ejemplo con catálogo compartido y slug global, sujeto a la política de publicación que se adopte.

```sql
-- name: InsertCategory :one
INSERT INTO categories (name, slug)
VALUES ($1, $2)
ON CONFLICT (slug) DO NOTHING
RETURNING id;
```

Si sqlc devuelve `pgx.ErrNoRows` en **esta consulta**, el servicio devuelve `categories.ErrTaken`. El adaptador HTTP responde con `409 category_slug_taken`. Otra consulta podría interpretar la ausencia de fila de otra manera. Un cambio de orden visual puede resolverse en este servicio. Mover ramas de un árbol con prevención de ciclos ya merece una política y una prueba de concurrencia específicas.

### Ventas · Regla pura

Un teléfono cotizado en USD 250 recibe un descuento de USD 20. El límite ficticio para esta prueba es USD 20. Ventas recibe los tres importes en centavos de la misma moneda. El cajero solicita el descuento y el servidor resuelve el límite. El código probado se ejecuta sin base de datos.

```go
func NetMinor(price, discount, limit int64) (int64, error) {
    if price <= 0 || discount < 0 || discount >= price || discount > limit {
        return 0, ErrDiscount
    }
    return price - discount, nil
}
```

`NetMinor(25000, 2000, 2000)` devuelve `23000`. Con `2001` centavos de descuento se obtiene `ErrDiscount`. El test de tabla también cubre descuentos negativos y líneas gratuitas. Estos límites ilustran la técnica. La política comercial definitiva y las reglas de redondeo siguen abiertas.

### Pagos · Puerto del consumidor

El banco confirma USD 150, se reciben USD 100 en efectivo y se devuelven USD 20. El asiento neto de Caja es USD 80. La suma del pago aplicado es USD 230.

```go
type Verifier interface {
    Verify(ctx context.Context, reference string) (Transfer, error)
}
```

El consumidor compara referencia, operación, moneda e importe con la intención persistida. La prueba de contrato usa dos adaptadores simulados y cubre confirmación, espera, datos incompatibles y cancelación. En producción, seleccionar la cuenta de proveedor autorizada para la sucursal, verificar la evidencia y mantener estados separados para rechazo definitivo, pendiente y resultado incierto.

## 5. Cómo escribir un caso de uso transaccional

Para la venta anterior, el punto de entrada HTTP y la sincronización autorizada delegan en el mismo coordinador. Cada vía valida sus requisitos. En desconexión total el alcance inicial permite efectivo con cupo.

1. **Antes del cobro**, autenticar, autorizar el recurso, validar el comando y conservar la identidad de la operación. La reserva y la intención de cobro se persisten en una transacción propia. Consultar al banco fuera de la transacción de venta y guardar la evidencia verificada.
2. **Dentro de `Within`**, reclamar la clave idempotente y comprobar el alcance y la huella. Si la operación es nueva, validar permisos mutables, turno, cotización y reservas. Obtener cada servicio mediante `Bind(tx)` con el mismo `pgx.Tx`. Ventas calcula el neto, consume existencias, guarda líneas, aplica el pago y registra caja, auditoría, evento y resultado.
3. **Al salir**, `Within` confirma todo una vez o revierte los efectos locales. Si el resultado del commit es desconocido, recuperar el estado por el identificador original. Si ya hubo cobro externo, conservar la intención para conciliación. El trabajador procesa el evento confirmado con deduplicación.
4. **Al reenviar**, comprobar de nuevo la autorización para ver el resultado. El mismo ID y contenido devuelve el resultado guardado. Un cambio de importe genera conflicto. Aplicar el mismo control de objeto y sucursal en lecturas, escritura y sincronización, según la [guía de autorización de OWASP](https://cheatsheetseries.owasp.org/cheatsheets/Authorization_Cheat_Sheet.html).

| Situación | Responsable de traducirla | Respuesta propuesta |
|---|---|---|
| Slug ya ocupado | Categorías | `409 category_slug_taken` |
| Descuento fuera de política | Ventas | `422 invalid_discount` |
| Última unidad ya agotada | Inventario | `409 insufficient_stock` |
| ID repetido con otra carga | Operaciones | `409 operation_conflict` |
| Acción sin permiso | Autorización | `403 forbidden` con ocultación de recursos fuera del alcance |
| Pago incierto | Pagos | Estado pendiente de conciliación, sin iniciar otro cobro |
| Fallo inesperado | Adaptador HTTP | `500 internal_error` con correlación, sin SQL ni datos internos |

Los códigos son una propuesta para el contrato HTTP. Los módulos devuelven resultados y errores Go. La [guía de transacciones](arquitectura-interna-backend.md) detalla el orden de bloqueos, cierres, devoluciones y reintentos.

## 6. Cómo colaborar entre tres desarrolladores

Ejemplo de una entrega que incorpora descuentos autorizados y pagos mixtos. La distribución es rotativa. Antes de dividir el trabajo, acordar una cotización, un comando, errores, evento y resultado esperado. Compartir el escenario USD 250 − 20 = 230, cubierto con 150 de transferencia y 80 de efectivo neto.

| Frente de trabajo | Entrega del cambio | Revisión cruzada |
|---|---|---|
| Dev 1 · Catálogo y Ventas | Precio versionado, neto, descuento permitido y prueba del centavo adicional | Revisa que Caja use el efectivo aplicado |
| Dev 2 · Inventario, Pagos y Caja | Consumo condicional, comprobación de evidencia, asiento y restricciones | Revisa que el coordinador utilice una transacción |
| Dev 3 · Flujo y contrato | Integración HTTP y sincronización, deduplicación, auditoría y pruebas de fallo | Revisa la regla de descuento y que el cliente no elija el límite |

Los tres pueden trabajar desde Windows, Linux o macOS. Cada uno usa su base aislada. Las modalidades de desarrollo por terminales o `task dev` deben cambiar el arranque, manteniendo los mismos contratos. Los comandos están en el [README](../README.md#tres-modalidades-de-ejecución).

**Cambios de esquema en paralelo.** Integrar primero la revisión aceptada. Quien tenga un borrador desactualizado incorpora la rama principal, revisa el modelo conjunto y regenera únicamente su borrador inédito. Revisar DDL, índices y funciones antes de actualizar `atlas.sum`. Publicar en el mismo cambio el esquema, la revisión Atlas, las consultas y la salida sqlc. Ver las [convenciones de migración](convenciones-postgresql.md).

**Rendimiento desde la primera consulta.** Documentar el filtro, el orden, la cardinalidad y el índice que soporta cada acceso importante. Justificar un índice nuevo o la reutilización de uno existente. Para la última unidad, revisar la clave por ubicación y SKU y la escritura condicional. Para reportes, comprobar que las líneas y los pagos se agreguen antes de unirlos. Comparar planes en bases desechables con datos crecientes y desiguales. Medir llamadas por venta, p95, p99, bloqueos y tiempo de espera por conexión. Un recorrido secuencial puede ser válido si se lee gran parte de la tabla.

## 7. Lista para revisar una solicitud de cambios

Marcar lo que corresponda al cambio y explicar cualquier excepción con su riesgo y prueba alternativa.

- [ ] Está claro qué módulo es dueño de cada escritura y qué caso de uso controla la transacción.
- [ ] Cada interfaz tiene consumidor y motivo. Los cambios de contrato incluyen a la API, trabajador y terminales afectados.
- [ ] Se comprueban permisos y alcance de sucursal y objeto. Los errores y logs omiten información sensible.
- [ ] Hay pruebas de éxito y fallo. Las reglas monetarias cubren límites. Cada adaptador cumple el contrato común.
- [ ] Para dinero o stock, probar reenvío, concurrencia, fallo tardío y recuperación contra PostgreSQL real. Comprobar también resultados de auditoría y outbox.
- [ ] Se revisaron las consultas, índices, restricciones, funciones y planes afectados. La regeneración de sqlc deja el árbol sin diferencias.
- [ ] Una migración funciona desde cero y desde la versión anterior con datos, admite los lectores activos y se aplica una sola vez por despliegue.
- [ ] Formato, análisis estático y pruebas pasan en los entornos correspondientes. Otro integrante revisó los efectos sobre su módulo.

La [lista de verificación](plan-verificacion.md) recoge los controles de CI y las pruebas de integración pendientes.
