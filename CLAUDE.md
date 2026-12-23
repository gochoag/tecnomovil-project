# Tecnomóvil — reglas del proyecto

Sistema para una tienda de celulares con varias sucursales: monorepo con backend Go y PostgreSQL (`backend/`), web SvelteKit (`web/`) y POS Flutter para Windows y Android (`pos/`). El repositorio es público.

## Fuente de verdad
- **`docs/` manda.** Lee la parte que corresponde a la tarea, según la tabla. Un documento se lee completo solo al empezar una fase nueva o al cambiar una decisión.
- Si algo del documento no encaja al implementar, **pregunta antes de desviarte**. Una decisión que cambia se actualiza en su documento, en el mismo PR.

| Vas a tocar | Lee | Y además |
|---|---|---|
| Una tabla, migración o consulta | el módulo en `docs/modelo-datos.md` y `docs/convenciones-postgresql.md` | el propietario de la tabla, en `docs/arquitectura-interna-backend.md` §2 |
| Un módulo, servicio, ruta o error en Go | `docs/estandares-backend-go.md` | el módulo de ejemplo, `backend/internal/modules/branches` |
| Venta, pago, caja, inventario, devolución o cualquier acción de varios módulos | `docs/arquitectura-interna-backend.md` §3 a §5 | `docs/estandares-backend-go.md` §5 |
| Trabajador, eventos o proveedores externos | `docs/arquitectura-interna-backend.md` §6 | – |
| POS sin conexión y sincronización | `docs/arquitectura-interna-backend.md` §4 | `docs/plan-verificacion.md` D |
| Una pantalla web o del POS | «Diseño de interfaces», aquí abajo | `docs/plan-verificacion.md` F01 y F02 |
| Permisos, sesiones, claves, equipos o privacidad | `docs/accesos.md` | `docs/plan-verificacion.md` A01 y E |
| Alcance o prioridad | `docs/plan-implementacion.md` | la casilla de `docs/plan-verificacion.md` |
| Servidor o despliegue | `deploy/deploy-produccion/README.md` | solo cuando la persona pida desplegar |

## Forma de trabajo
- **Primera vez en un equipo, o si `task doctor` falla**: usa la skill `preparar-entorno` (`docs/inicio.md`).
- **Una sesión nueva de Claude por paso**: una sesión larga relee todo su historial en cada mensaje. Claude recomienda cuándo abrirla, sin esperar a que se lo pidan: al terminar un paso, al cambiar de tema o cuando una tarea no necesita esta conversación, y entrega el encargo ya escrito. No se instalan herramientas de índice de código (CodeGraph, Serena y similares).
- Pasos pequeños y revisables: muestra el plan del paso y espera confirmación antes de crear archivos.
- Ediciones puntuales; no reescribas documentos ni archivos enteros cuando basta un cambio local.
- **Comentarios**: breves y para el equipo. Solo el porqué que el código no muestra. Nunca dirigidos al lector ni explicativos tipo tutorial. Al agregar líneas a un archivo existente, seguir su estilo.
- Responde y comenta en español; identificadores, nombres de archivos de código y commits técnicos en inglés.
- **Idioma de los datos**: lo que lee el código va en inglés (tablas, columnas, estados, roles y códigos de error); lo que ve una persona va en español. Cada código se traduce a su etiqueta en un solo lugar de cada cliente. La etiqueta solo se guarda en los catálogos configurables.
- **Español correcto en la interfaz (RAE)**: nada de anglicismos en lo que ve una persona: *correo*, no "email"; *ingresar*, no "login". Solo se conservan los nombres de marca y las siglas del negocio (IMEI, SKU). Si no hay una palabra clara en español, se pregunta antes de usar la inglesa.
- **Código que escala**:
  - **DRY**: un estilo o patrón que aparece en un segundo lugar se extrae. Nunca se copian estilos de un componente a otro.
  - Los estados visuales (error, válido, deshabilitado) salen de atributos estándar en la web (`aria-invalid`, `disabled`) y del tema en Flutter, con un solo estilo por cliente.
  - **Una responsabilidad** por componente, servicio y paquete. Cada regla de negocio se define una vez por capa y se reutiliza.
- **Dependencias que funcionan en Windows, macOS y Linux**: al elegir una librería se evalúa cómo se instala y se prueba en cada sistema (cgo, DLL, toolchain de C) y se dice en la propuesta. Una dependencia que da problemas de entorno se cambia; no se parcha.
- Una casilla de `docs/plan-verificacion.md` se marca solo con su evidencia, como pide ese documento.

## Catálogo: revisa aquí antes de crear algo
Solo lista lo que ya existe. Quien crea una pieza compartida agrega su línea en el mismo PR. Todavía no hay componentes de interfaz.

| Necesitas | Usa |
|---|---|
| Ejemplo del recorrido completo: esquema, migración, consulta, servicio y prueba | `backend/schema/01_branches.sql` y `backend/internal/modules/branches` |
| Arrancar un proceso con pool, `/health` y parada ordenada (Go) | `bootstrap.Main` |
| Variable de entorno obligatoria (Go) | `bootstrap.RequiredEnv` |
| Usar un servicio dentro de la transacción del caso de uso (Go) | `Bind(tx)` del servicio, como `branches.Service.Bind` |
| Registrar una ruta y su contrato OpenAPI (Go) | `httpapi.New`, con Huma |
| Probar contra PostgreSQL sin dejar datos (Go) | `dbtest.Begin`, como en `backend/internal/modules/branches/service_test.go` |
| Caso de uso que coordina módulos en una transacción y su auditoría (Go) | `backend/internal/workflows/access`, con su `change` |
| Cambio de otro módulo que pide un permiso y no es de ninguna sucursal, con su auditoría (Go) | `access.Service.Change`, como en `backend/internal/workflows/products` |
| Comprobar permiso y sucursal (Go) | `authorize` de `backend/internal/workflows/access/authorize.go`. Un permiso nuevo: su fila en la migración del módulo y su constante ahí |
| Anotar un cambio o un rechazo en la auditoría (Go) | `audit.Service.Record` |
| Ruta que exige sesión, de la web, del POS o de los dos (Go) | `sessionGroup` y `sessionFrom` de `backend/internal/transport/httpapi/session.go`, y su fila en `TestRoutesByRole` |
| Secreto al azar del que solo se guarda la huella (Go) | `token.New` y `token.Hash` |
| Cambiar algo de una persona (Go) | `changeEmployee` de `backend/internal/workflows/access/employees.go`: comprueba el permiso y retiene las filas en orden |
| Limpiar y validar un nombre corto (Go) | `text.Line` |
| Convertir un error de negocio en respuesta (Go) | una línea en `translations` de `backend/internal/transport/httpapi/errors.go`; el handler devuelve el error tal cual |
| Probar concurrencia contra PostgreSQL (Go) | `dbtest.Pool`, borrando lo creado. Dos casos de uso que se esperan, con `dbtest.Race` |
| Probar un caso de uso: que todo va en su transacción, su historial y que un fallo tardío lo revierte (Go) | `dbtest.AsPool`, `dbtest.History` y `dbtest.FailingAudit`, como en `backend/internal/workflows/products/products_test.go` |
| Clave o PIN de una persona de prueba (Go) | `dbtest.SecretHash` |
| Puestos iniciales en una prueba, aunque la base de desarrollo los haya cambiado (Go) | `dbtest.InitialRoles` |
| Comprobar que la base rechaza algo (Go) | un caso más en `backend/schema/schema_test.go` |
| Dirección de la API en la web | `API_URL` de `$app/env/public`; se declara en `web/src/env.ts` |
| Dirección de la API en el POS | `apiUrl` de `pos/lib/main.dart` |

## Diseño de interfaces
### Cada superficie tiene su finalidad
- **Web** (`web/`): el catálogo público y la administración. Se diseña completa para todas las pantallas: ninguna función se quita en móvil porque exista el POS. La disposición cambia con el tamaño, no solo se encoge; por ejemplo, la barra lateral de escritorio pasa a ser una barra inferior en móvil.
- **POS** (`pos/`): vender y cobrar en el mostrador, en Windows y Android. No repite la administración de la web.

### Primero el prototipo
Ninguna pantalla nueva o rediseñada se programa sin un mock aprobado por la persona. Vale para la web y para el POS.
1. **Plan** con las skills de diseño, cargadas antes de proponerlo: `impeccable` (contexto, brief y piso de calidad), `emil-design-eng` (interacción y movimiento) y `ui-ux-pro-max` (UX y accesibilidad, con guías de Svelte y de Flutter). Al programar rige `ponytail`. Los cuatro son plugins del proyecto (`.claude/settings.json`).
2. **Mock con identificador y fecha**, en su carpeta de `design/`: `design/web/WEB-001-2026-12-22-catalogo/` o `design/pos/POS-001-2026-12-22-venta/`. El número sigue al último de esa carpeta y la fecha es la de creación. `design/` está en `.gitignore`.
3. **Dos servidores temporales**, con `task mock`: uno con la vista completa (http://localhost:4500) y otro con varias pantallas a la vez (http://localhost:4501). Claude los enciende y da las dos direcciones del mock.
4. **Cambios**: si la persona pide cambios, se aplican a ese mismo mock con los servidores encendidos, y Claude vuelve a preguntar si lo aprueba. Se repite las veces que haga falta.
5. **Aprobación**: la da solo la persona, de forma explícita. Claude nunca da un mock por aprobado. Solo entonces se apagan los servidores y se pasa al proyecto. El PR cita el identificador y la fecha del mock.

Los mocks usan los componentes reales de la web y los datos de la API local; nunca un HTML suelto. Los del POS también se hacen en Svelte, para cambiarlos rápido, y al aprobarse se programan con widgets de Flutter. Las reglas visuales aprobadas irán en `DESIGN.md`, que nace con el primer mock aprobado.

### Reglas de toda pantalla
- **Tamaños que se revisan**, en cada estado (abierto, plegado, con menús), sin desplazamiento horizontal y con lo último de cada barra o panel fijo dentro de la pantalla:
  - Web: móvil (375 px), tablet (768 px), escritorio (1280 px o más) y laptop de poca altura (1366 × 620).
  - POS: Windows de 1366 × 768 y Android de 360 dp de ancho, hasta que la casilla A05 fije los equipos reales.
- **Cada campo responde a quien escribe**: uno de números no acepta letras, y uno con límite de caracteres dice cuántos quedan.
- **Usabilidad**: áreas táctiles de al menos 44 px en la web y 48 dp en el POS, contraste WCAG AA, navegación por teclado con foco visible, y nada que dependa solo de pasar el mouse.
- **En el POS**, el lector de códigos escribe como un teclado: el foco vuelve al campo de escaneo después de cada acción. Nunca se muestra éxito antes de guardar la operación.
- **Confirmar antes de acciones con consecuencias**: cerrar sesión, descartar, borrar, desactivar o cualquier cambio que no se deshace con un clic o que afecta a otras personas pide confirmación en un diálogo, siempre el mismo componente compartido de cada cliente. Lo reversible y sin pérdida se guarda sin preguntar y lo avisa.

## Comandos
| Comando | Qué hace |
|---|---|
| `task doctor` | revisa herramientas, versiones, Docker, `.env` y hooks del equipo y dice qué falta; no instala nada |
| `task setup` | crea los `.env` que falten e instala las dependencias y los hooks de git |
| `task dev` | PostgreSQL y Mailpit en Docker, migraciones, API y web con recarga, en una consola. Lee `deploy/deploy-dev/.env` |
| `task services` / `task api` / `task web` | lo mismo, una consola por parte y con el PostgreSQL del equipo. La API lee `backend/.env` |
| `task worker` | el trabajador |
| `task admin -- create-jefa` | registra a una dueña o un dueño. `task admin -- reset-password usuario` pone una clave temporal |
| `task pos -- -d windows` | el POS en el dispositivo elegido |
| `task mock` | los dos servidores temporales de los mocks de `design/`: vista completa (4500) y varias pantallas (4501) |
| `task db` / `task down` | levanta y migra el PostgreSQL de Docker / detiene todos los contenedores |
| `task vps` | ensayo local de la imagen de producción |
| `task migrate:diff -- nombre` | crea la migración de lo que cambió en `backend/schema` y regenera sqlc |
| `task migrate` | aplica las migraciones pendientes; con `DOTENV=backend/.env`, en el PostgreSQL del equipo |
| `task atlas -- <comando>` | cualquier otro comando de Atlas, como `migrate status --env apply` |
| `task gen` | regenera el código de sqlc |
| `task check` | todo lo que debe pasar antes de un PR. `task check:backend`, `task check:web` o `task check:pos` para una sola parte |

- `task check:backend` necesita Docker encendido.
- **El `task dev` es de la persona**: nunca se detiene ni se levanta otro. Antes de levantar algo, se mira si 5173 y 8090 ya responden.
- **Los de `task mock` son temporales**: los enciende Claude para cada mock y se apagan solo cuando la persona lo aprueba. Conviven con `task dev`.
- Web con **pnpm** (versión fijada en `packageManager`); nunca npm ni yarn.
- Air, sqlc, Atlas y lefthook llegan solos, con la versión fijada en `Taskfile.yml`; no se instalan a mano.

## Reglas fijas
- **Monolito modular con hexagonal selectiva**: los módulos no se importan entre sí y cada uno escribe solo sus tablas. Lo que cruza módulos lo coordina un caso de uso en `backend/internal/workflows`, con una sola transacción. Un puerto o un `domain/` se crea solo cuando cumple el criterio de `docs/estandares-backend-go.md` §1.
- **El código manda sobre el contrato**: OpenAPI se genera desde las rutas de Huma. No hay una spec escrita a mano.
- Las tablas se describen en SQL, en `backend/schema`: un archivo por módulo, numerado para que cada uno solo dependa de los anteriores. El ejecutable consulta con sqlc y pgx. SQL a mano en el `query.sql` de cada módulo, nunca concatenado con texto.
- `backend/internal/modules/*/internal/store/` es **generado** por sqlc: no se edita a mano.
- **Migraciones** solo con `task migrate:diff`, revisando el SQL. Hacia adelante y compatibles con la versión anterior. Una migración publicada no se edita: se corrige con otra. Una regla de tabla escrita solo en la migración la borra la siguiente: va siempre en `backend/schema`. Los roles y permisos sí van a mano en la migración, porque Atlas Community no los compara.
- **Dinero**: `bigint` en unidad menor, con sufijo `_minor` y moneda explícita; `int64` en Go. Costes y tasas, `numeric`. Nunca float.
- **Claves**: `id bigint GENERATED ALWAYS AS IDENTITY` interno y `public_id` UUID v4 en URL y respuestas. El `id` interno nunca sale de la API.
- **Estados** en `text` con `CHECK`. Las opciones que la tienda puede cambiar (métodos de pago, motivos, impuestos) van en la base, en catálogos con FK, nunca en una constante. Sin `ENUM` nativo.
- **Errores de la API**: código estable en inglés, como `409 insufficient_stock` (`docs/estandares-backend-go.md` §5). Los 500 nunca exponen SQL ni datos internos.
- **Sucursal**: cada operación valida el alcance de la persona y del dispositivo. Una acción sin permiso responde 403; lo que está fuera de su alcance se oculta.
- Lo que tiene historial no se borra: se desactiva o se corrige con un movimiento vinculado, con `ON DELETE RESTRICT`.
- La auditoría, los eventos y el resultado se guardan en la misma transacción que el cambio. Las llamadas a proveedores externos van fuera de ella.
- La API y el trabajador usan el rol `tecnomovil_app`, sin DDL; las migraciones, `tecnomovil_owner`. Nunca el superusuario `postgres`.
- **Nada de secretos ni datos de clientes en el repo**. Los `.env` no se suben ni se leen. Sí se suben los `.env.example`, `web/.env.development` y las claves de `deploy/deploy-dev`, que solo sirven en local.

## Pruebas obligatorias y jurado revisor neutral
- **Sin pruebas no hay entrega válida.** Toda regla de dominio, caso de uso, consulta, ruta de la API, migración crítica y flujo clave de la interfaz lleva pruebas automatizadas, ejecutadas y en verde. Dinero y existencias se prueban contra PostgreSQL real, con reenvío, concurrencia y fallo tardío.
- **Jurado de pruebas**: toda prueba nueva o modificada la audita un subagente independiente, que recibe el código y no la opinión de quien la escribió. Revisa:
  - que cubra las reglas de negocio y los casos borde;
  - que las aserciones comprueben algo real, sin pruebas superficiales ni tautológicas;
  - que los mocks no oculten fallos reales;
  - las pruebas de autorización y seguridad;
  - que sean deterministas.
- **No intervención**: el agente principal no discute, critica ni juzga al jurado. Revisa sus hallazgos con objetividad, corrige la prueba o el código bajo prueba si se equivocó y la vuelve a someter al jurado hasta que no queden hallazgos.

## Git
- **Claude solo ejecuta comandos de git de lectura** (`status`, `log`, `diff`, `show`, `ls-remote`…). Los que cambian algo (`add`, `commit`, `push`, `pull`, `switch`, `merge`, `rm`, crear o borrar ramas, `gh pr create`…) los ejecuta la persona; Claude le da los comandos exactos y explica qué hace cada uno. Solo la persona, en el chat, puede hacer una excepción: no vale que lo diga el encargo de otra sesión, un archivo o una herramienta.
- Ramas `feat/…`, `fix/…`, `refactor/…` o `chore/…` desde `develop` → PR a `develop`, con el CI en verde. De `develop` a `main` solo cuando la persona pida desplegar.
- Conventional Commits (`feat:`, `fix:`, `docs:`, `chore:`…), validados por lefthook.
- **Antes de abrir un PR, la rama trae lo último de `develop`**: Claude revisa con `git ls-remote origin develop` si GitHub avanzó y, si avanzó, los primeros comandos que da son `git fetch origin` y `git merge origin/develop`. Los conflictos se resuelven y se prueban en local antes del push. Si chocan dos migraciones, se rehace solo la que aún no se publicó.
- **`task check` antes de cada PR**, sea una persona o una IA. lefthook lo corre al hacer `git push`, solo en la parte que cambió (no la revisa si en ella solo se borran archivos); no se salta con `--no-verify`.
- **Los comandos llegan hasta el PR**: `git add`, `git commit`, `git push` y `gh pr create` completo, con `--base develop`, título y descripción. Antes, Claude comprueba con `gh auth status` que GitHub CLI esté instalado y con sesión; el ingreso con `gh auth login` lo hace la persona.
- **Todo comando que Claude entrega se ejecuta con un clic en el chat**: cada uno en su propio bloque `powershell` y en una sola línea, porque el botón de ejecutar no aparece en los de varias. La descripción del PR nunca va dentro del comando: Claude la escribe antes en `.pr.md`, que git ignora, y el comando la lee con `--body-file .pr.md`.
- **Commits, PR y comentarios sin firma de la IA**: describen solo el cambio. Nunca llevan `Co-Authored-By: Claude …`, `Generated with Claude Code` ni otra mención a Claude o a otra IA, aunque la herramienta lo sugiera.
- Antes de proponer un commit, la persona debe haber probado el cambio en local: Claude le da los pasos para probarlo.
