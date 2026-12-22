# Despliegue de Tecnomóvil en el VPS

Sigue la guía de `infra-vps-tecnomovil`. Forma: web estática + API, con un par de puertos.

- **Imagen**: una sola, de `backend/Dockerfile`. La usan `app` (API pública), `worker` (interno, sin puerto) y `migrate`.
- **Web**: los archivos de `web/build`, que sirve nginx. `API_URL` se fija al compilar con el dominio de la API.
- **Salud**: `GET /health` en `app` y `worker`, sin base de datos. `GET /ready` en `app` comprueba también PostgreSQL.
- **Migraciones**: `atlas migrate apply` en el servicio `migrate`, una vez por despliegue y compatibles con la versión anterior.
- **Conexiones**: 4 de la API y 2 del trabajador por versión. Son 12 con azul y verde a la vez, de las 20 del rol.

## Variables (`.env` en el VPS)

| Variable | Para qué | Quién la da |
|---|---|---|
| `DATABASE_URL` | Conexión de `app` y `worker` con el rol `tecnomovil_app`, sin DDL. Las migraciones le dan los permisos por ese nombre | Administrador (guía 02, 2.8). El rol debe existir antes de migrar |
| `MIGRATIONS_DATABASE_URL` | Conexión de `migrate` con el dueño de la base. Debe terminar en `?sslmode=disable`: Atlas exige TLS si no se indica y la red interna del VPS no lo usa | Administrador (`vps-new-db`) |
| `WEB_ORIGIN` | Origen de la web, como `https://dominio`. Es el único que la API acepta desde un navegador | Dominio de la web |

## Falta para el primer despliegue

1. Dominios de la web y de la API, con su DNS en Cloudflare. Deben compartir el dominio principal, como `tienda.com` y `api.tienda.com`: si no, el navegador no envía la cookie de la sesión.
2. Alta de `tecnomovil` en `projects.yml` y entrega al administrador (guía 03).
3. `.github/workflows/deploy.yml` desde la plantilla de la guía, con `env_prueba` para `DATABASE_URL` y `WEB_ORIGIN`. No se añade antes: cada merge a `main` intentaría desplegar.
4. Primera dueña o primer dueño, después de migrar: `docker exec -it <contenedor de app> /app/admin create-jefa`.
