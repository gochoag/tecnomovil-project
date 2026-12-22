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
| Datos confirmados | PostgreSQL 17, base propia con esquema compartido `public`. BIGINT interno y UUID v4 público. TEXT con CHECK para restricciones comerciales. Ent describe el modelo, Atlas migra y sqlc genera consultas para pgx. |
| Estados y configuración | Se proponen estados de software mediante CHECK, opciones administrables en catálogos con FK, ENUM nativo solo por excepción justificada. |
| Clientes previstos | Web SvelteKit y TypeScript para catálogo y administración. Flutter y Dart para POS Windows y Android, con Drift y SQLite cifrado para trabajo desconectado. Validar clientes generados desde OpenAPI. |
| Archivos y documentos | API en Go. Conversores Linux aislados y cola persistente con reintentos. Volumen de medios independiente de los contenedores, con originales y evidencia privados. |
| Operación | Sucursales, inventario por unidad y cantidad, pagos mixtos, caja, compras, traslados, garantías, reparaciones e informes. Integración fiscal sujeta a jurisdicción y pruebas. Multiempresa, cobros web, iOS y contabilidad general quedan fuera del alcance inicial de referencia. |

## Primera entrega integrada

Escanear el segundo IMEI de un teléfono y un accesorio, cobrar, perder la respuesta, reiniciar y reimprimir. La conciliación debe mostrar una venta, un único consumo de cada unidad y caja exacta. Realizar el caso en pruebas antes de habilitar cobros reales.
