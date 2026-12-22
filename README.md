# Tecnomóvil

Sistema para una tienda de celulares con varias sucursales: API en Go, web de catálogo y administración en SvelteKit, y punto de venta (POS) en Flutter para Windows y Android.

## Requisitos

Git, [Task](https://taskfile.dev/docs/installation) 3.55, Go, Node 26, pnpm 11, Flutter 3.41.6 y Docker con `docker compose`. Cómo instalarlos en cada sistema: [docs/inicio.md](docs/inicio.md).

Go descarga solo la versión exacta del proyecto. Air, sqlc, Atlas y lefthook también llegan solos, con la versión fijada en `Taskfile.yml`.

## Puesta en marcha

```sh
task setup
task doctor
task dev
```

`task setup` crea los `.env` que falten e instala las dependencias y los hooks de git. `task doctor` dice qué falta en tu equipo. `task dev` arranca la API y la web.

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

## Direcciones

| Dirección | Qué hay |
|---|---|
| http://localhost:5173 | Web |
| http://localhost:8090/docs | API y su contrato OpenAPI |
| http://localhost:8026 | Mailpit, bandeja de correo de prueba. SMTP en el 1026 |

## Comandos

`task` sin argumentos los muestra todos.

| Comando | Qué hace |
|---|---|
| `task doctor` | Revisa herramientas, versiones, Docker, `.env` y hooks |
| `task migrate:diff -- nombre_del_cambio` | Crea la migración de lo que cambió en `backend/schema` |
| `task migrate` | Aplica las migraciones pendientes. `task dev` y `task api` ya lo hacen al arrancar |
| `task gen` | Regenera el código de sqlc desde los `query.sql` |
| `task admin -- create-jefa` | Registra a la primera dueña o al primer dueño, para poder ingresar |
| `task mock` | Enciende los dos servidores de los mocks: vista completa y varias pantallas |
| `task check` | Formato, análisis, pruebas y compilación de las tres partes. Obligatorio antes de un PR |

`backend/internal/modules/branches` sirve de ejemplo del recorrido completo. Un módulo nuevo añade su bloque en `backend/sqlc.yaml`.

## Estructura

```text
backend/   API y trabajador en Go, esquema SQL, migraciones Atlas y consultas sqlc
web/       SvelteKit y TypeScript, compilado a archivos estáticos
pos/       Flutter para Windows y Android
deploy/    deploy-dev para tu equipo y deploy-produccion para el VPS
docs/      inicio, planes, arquitectura, estándares y convenciones
```

## Documentación

- [Inicio](docs/inicio.md): preparar el equipo y forma de trabajo.
- [Plan de implementación](docs/plan-implementacion.md) y [plan de verificación](docs/plan-verificacion.md).
- [Arquitectura del backend](docs/arquitectura-interna-backend.md), [estándares de Go](docs/estandares-backend-go.md), [convenciones de PostgreSQL](docs/convenciones-postgresql.md) y [modelo de datos](docs/modelo-datos.md).
- [Despliegue en el VPS](deploy/deploy-produccion/README.md).
