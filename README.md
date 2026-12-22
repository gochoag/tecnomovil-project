# Tecnomóvil · Plan de implementación

Una empresa, varias sucursales y terminales configurables. Tres sucursales y tres cajas simultáneas son el punto de partida de las pruebas. El diseño no establece un máximo. **Estado actual** · Esqueleto ejecutable de API, trabajador, web y POS en las tres modalidades. Las funciones de la tienda siguen pendientes de implementación.

## Por dónde empezar

1. [Plan de verificación y entrega](docs/plan-verificacion.md) · Lista única de pendientes, responsables, procedimientos y criterios de aceptación.
2. [Arquitectura del backend](docs/arquitectura-interna-backend.md) · Propiedad de datos, flujos, transacciones y sincronización.
3. [Estándares de Go](docs/estandares-backend-go.md) · Estructura, SOLID, errores y revisión entre compañeros.
4. [Convenciones de PostgreSQL](docs/convenciones-postgresql.md) · Tipos, estados, catálogos, índices, integridad y migraciones.

## Decisiones y alcance

| Área | Base de trabajo |
|---|---|
| Backend confirmado | Go, monolito modular con arquitectura hexagonal selectiva. API y trabajador comparten casos de uso. Se prevé Huma y OpenAPI. |
| Datos confirmados | PostgreSQL 17, base propia con esquema compartido `public`. BIGINT interno y UUID v4 público. TEXT con CHECK para restricciones comerciales. Ent describe el modelo, Atlas migra y sqlc genera consultas para pgx. |
| Estados y configuración | Se proponen estados de software mediante CHECK, opciones administrables en catálogos con FK, ENUM nativo solo por excepción justificada. |
| Clientes previstos | Web SvelteKit y TypeScript para catálogo y administración. Flutter y Dart para POS Windows y Android, con Drift y SQLite cifrado para trabajo desconectado. Validar clientes generados desde OpenAPI. |
| Archivos y documentos | API en Go. Conversores Linux aislados y cola persistente con reintentos. Volumen de medios independiente de los contenedores, con originales y evidencia privados. |
| Operación | Sucursales, inventario por unidad y cantidad, pagos mixtos, caja, compras, traslados, garantías, reparaciones e informes. Integración fiscal sujeta a jurisdicción y pruebas. Multiempresa, cobros web, iOS y contabilidad general quedan fuera del alcance inicial de referencia. |

## Puesta en marcha

Instalar una vez: [Task](https://taskfile.dev/installation/), Go, Node 26, pnpm 11, Flutter 3.41.6 y Docker. Go descarga solo la versión exacta del proyecto. Air, sqlc y Atlas también llegan solos, con la versión fijada en `Taskfile.yml`.

```
task setup
```

Crea los `.env` que falten e instala las dependencias. `task` sin argumentos muestra todos los comandos.

## Tres modalidades de ejecución

Los comandos son iguales en Windows, Linux y macOS. Las tres usan los mismos puertos para la API y la web, así que se ejecuta una a la vez.

| | Consolas separadas | Desarrollo coordinado | VPS |
|---|---|---|---|
| Comando | `task services`, `task api` y `task web`, cada uno en su consola | `task dev` | `task vps` ensaya en tu equipo la imagen de producción |
| PostgreSQL | El 17 de tu equipo, puerto 5432 | Docker, puerto 5434 | Docker en el ensayo, el compartido en el VPS |
| Configuración | `backend/.env` | `deploy/deploy-dev/.env` | `/srv/apps/tecnomovil/.env`, solo en el servidor |
| Cambios de código | Recarga API y web | Recarga API y web | Repetir `task vps` |

- **PostgreSQL local.** Solo para la primera modalidad y una sola vez, crear los roles y la base: `psql -U postgres -f deploy/deploy-dev/postgres/init.sql`. Después, `task api` aplica las migraciones al arrancar.
- **POS.** En otra consola, con cualquier modalidad: `task pos -- -d windows`. En Android, antes `adb reverse tcp:8090 tcp:8090` para que el equipo llegue a la API.
- **Trabajador.** `task worker`. Todavía no tiene trabajos que ejecutar.
- **Terminar.** Ctrl+C detiene los procesos y `task down` los contenedores. Los datos se conservan. Si Docker avisa de que el puerto 8090 está ocupado justo después de un Ctrl+C, repetir a los pocos segundos.
- **Despliegue real.** Lo gestiona la infraestructura del VPS. Ver [deploy/deploy-produccion](deploy/deploy-produccion/README.md).

| Dirección | Qué hay |
|---|---|
| http://localhost:5173 | Web |
| http://localhost:8090/docs | API y su contrato OpenAPI |
| http://localhost:8026 | Mailpit, bandeja de correo de prueba. SMTP en el 1026 |

## Trabajo diario

- **Cambiar una tabla.** Editar `backend/ent/schema`, ejecutar `task migrate:diff -- nombre_del_cambio` y revisar el SQL generado. `task dev` y `task api` aplican lo pendiente al arrancar. También `task migrate`.
- **Añadir consultas.** Editar el `query.sql` del módulo y ejecutar `task gen`. Un módulo nuevo añade su bloque en `backend/sqlc.yaml`. `internal/modules/branches` sirve de ejemplo del recorrido completo.
- **Antes de un PR.** `task check` ejecuta formato, análisis, pruebas y compilación de las tres partes.

```text
backend/   API y trabajador en Go, esquema Ent, migraciones Atlas y consultas sqlc
web/       SvelteKit y TypeScript, compilado a archivos estáticos
pos/       Flutter para Windows y Android
deploy/    deploy-dev para tu equipo y deploy-produccion para el VPS
docs/      arquitectura, estándares, convenciones y plan de verificación
```

**Primera entrega integrada** · Escanear el segundo IMEI de un teléfono y un accesorio, cobrar, perder la respuesta, reiniciar y reimprimir. La conciliación debe mostrar una venta, un único consumo de cada unidad y caja exacta. Realizar el caso en pruebas antes de habilitar cobros reales.
