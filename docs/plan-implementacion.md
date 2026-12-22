# Tecnomóvil · Plan de implementación

Una empresa, varias sucursales y terminales configurables. Tres sucursales y tres cajas simultáneas son el punto de partida de las pruebas. El diseño no establece un máximo. **Estado actual** · Esqueleto ejecutable de API, trabajador, web y POS en las tres modalidades. Las funciones de la tienda siguen pendientes de implementación.

## Por dónde empezar

1. [Plan de verificación y entrega](plan-verificacion.md) · Lista única de pendientes, responsables, procedimientos y criterios de aceptación.
2. [Arquitectura del backend](arquitectura-interna-backend.md) · Propiedad de datos, flujos, transacciones y sincronización.
3. [Estándares de Go](estandares-backend-go.md) · Estructura, SOLID, errores y revisión entre compañeros.
4. [Convenciones de PostgreSQL](convenciones-postgresql.md) · Tipos, estados, catálogos, índices, integridad y migraciones.

## Decisiones y alcance

| Área | Base de trabajo |
|---|---|
| Backend confirmado | Go, monolito modular con arquitectura hexagonal selectiva. API y trabajador comparten casos de uso. Se prevé Huma y OpenAPI. |
| Datos confirmados | PostgreSQL 17, base propia con esquema compartido `public`. BIGINT interno y UUID v4 público. TEXT con CHECK para restricciones comerciales. El esquema se escribe en SQL, Atlas migra y sqlc genera consultas para pgx. |
| Estados y configuración | Se proponen estados de software mediante CHECK, opciones administrables en catálogos con FK, ENUM nativo solo por excepción justificada. |
| Clientes previstos | Web SvelteKit y TypeScript para catálogo y administración. Flutter y Dart para POS Windows y Android, con Drift y SQLite cifrado para trabajo desconectado. Validar clientes generados desde OpenAPI. |
| Archivos y documentos | API en Go. Conversores Linux aislados y cola persistente con reintentos. Volumen de medios independiente de los contenedores, con originales y evidencia privados. |
| Operación | Sucursales, inventario por unidad y cantidad, pagos mixtos, caja, compras, traslados, garantías, reparaciones e informes. Facturación electrónica en una entrega posterior. Multiempresa, cobros web, iOS y contabilidad general quedan fuera del alcance inicial de referencia. |

### Decisiones de la tienda · 22 de diciembre de 2026

| Tema | Decisión | Falta por cerrar |
|---|---|---|
| País e impuestos | Ecuador, con el SRI. Importes en USD y precios con el IVA incluido. | Tarifas, redondeo y descuentos. A02. |
| Facturación electrónica | Fuera de las primeras entregas. Cada línea de venta guarda desde el inicio su tarifa e importe de IVA. | Cómo se emiten los comprobantes mientras tanto. A03. |
| Venta sin internet | El POS sigue vendiendo sin conexión en Windows y Android. La base lo contempla desde el inicio. Se programa después de la venta en línea y antes de abrir en la tienda. Los cortes son raros, alrededor de uno al mes. | Efectivo máximo, cupos e IMEI de alto valor. A04. |
| Ingreso | Sesiones guardadas en el servidor, que se pueden revocar. PIN para cambiar de cajero en el POS. | Duración, recuperación y reglas sin conexión. E02. |
| Personas | Dueña o dueño, empleados, cajeros y clientes. | Permisos por rol, quién ve los costes y si el cliente tiene cuenta. A01. |
| Equipos | 3 PC, 1 laptop y el celular de cada persona. | Sistemas, impresoras y lectores. A05. |

### Orden de construcción

1. **Diseño de la base de datos**, completo y revisado antes de programar los módulos.
2. **Backend por módulo**: accesos y sucursales, catálogo, inventario, caja y venta.
3. **Pantallas**, con su mock aprobado, cuando el backend de su módulo funciona.
4. **Venta sin conexión** en el POS, y después el piloto.

## Primera entrega integrada

Escanear el segundo IMEI de un teléfono y un accesorio, cobrar, perder la respuesta, reiniciar y reimprimir. La conciliación debe mostrar una venta, un único consumo de cada unidad y caja exacta. Realizar el caso en pruebas antes de habilitar cobros reales.
