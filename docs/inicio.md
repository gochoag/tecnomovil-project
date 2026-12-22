# Inicio: preparar el equipo y trabajar en Tecnomóvil

Guía para quien se suma al proyecto y para su IA (Claude Code). Sirve igual en Windows, macOS y Linux. Las reglas del proyecto están en [`CLAUDE.md`](../CLAUDE.md) y las formas de ejecutarlo en el [README](../README.md).

Con Claude Code, la primera vez basta con pedirle que use la skill `preparar-entorno`: recorre esta guía contigo. Instalar programas lo haces tú o lo autorizas tú.

## 1. Herramientas

| Herramienta | Versión | Windows ([scoop](https://scoop.sh)) | macOS ([Homebrew](https://brew.sh)) | Linux |
|---|---|---|---|---|
| Git | cualquiera reciente | `scoop install git` | viene con las herramientas de Xcode | la de tu distribución |
| GitHub CLI (`gh`) | cualquiera reciente; se ingresa una vez con `gh auth login` | `scoop install gh` | `brew install gh` | [cli.github.com](https://cli.github.com) |
| Task | la de `version` en `Taskfile.yml` o posterior | `scoop install task` | `brew install go-task` | [taskfile.dev](https://taskfile.dev/docs/installation) |
| Go | 1.21 o posterior; baja sola la de `backend/go.mod` | `scoop install go` | `brew install go` | [go.dev/dl](https://go.dev/dl) |
| Node | la 26, como `engines` en `web/package.json` | `scoop install nodejs-lts` | `brew install node@26` | [nodejs.org](https://nodejs.org/en/download) |
| pnpm | la 11; dentro de `web/` cambia sola a la de `packageManager` | `scoop install pnpm` | `brew install pnpm` | `curl -fsSL https://get.pnpm.io/install.sh \| sh -` |
| Flutter | 3.41.6, la del CI; `pos/pubspec.yaml` admite posteriores | [archivo de versiones](https://docs.flutter.dev/install/archive) | igual que en Windows | igual que en Windows |
| Docker con `docker compose` | cualquiera reciente | Docker Desktop (o Docker en WSL) | Docker Desktop, OrbStack o colima | Docker Engine con el plugin compose |
| Python 3 | opcional: solo lo usan los scripts de la skill `ui-ux-pro-max` | `scoop install python` | `brew install python` | `python3` de tu distribución |

Para ejecutar el POS hace falta además lo que indique `flutter doctor`: Visual Studio con C++ para Windows, o el SDK de Android. En macOS y Linux el POS solo se ejecuta en Android. `task check` no necesita ninguno de los dos.

Air, sqlc, Atlas y lefthook no se instalan a mano: llegan solos, con la versión fijada en `Taskfile.yml`.

Con eso instalado, desde la raíz del repo:

```sh
task doctor
```

Revisa cada herramienta y su versión, que Docker responda, los `.env`, las dependencias y los hooks de git. No instala ni cambia nada, y de los `.env` solo mira si existen. En un clon nuevo todavía pide `task setup`, que es la sección 3.

## 2. Claude Code: plugins y skills

`.claude/settings.json` registra los plugins del proyecto:

| Plugin | Para qué |
|---|---|
| `impeccable@impeccable` | diseño de pantallas: contexto, brief y piso de calidad |
| `emil@emilkowalski` | interacción y movimiento (skill `emil-design-eng`) |
| `ui-ux-pro-max@ui-ux-pro-max-skill` | pautas de UX y accesibilidad, también para Flutter (skill `ui-ux-pro-max`) |
| `ponytail@ponytail` | al programar: el cambio más chico que resuelve todo |

Los plugins no se descargan solos. Una vez por equipo se registra cada marketplace (si ya estaba, no cambia nada):

```sh
claude plugin marketplace add pbakaus/impeccable
claude plugin marketplace add emilkowalski/skills
claude plugin marketplace add nextlevelbuilder/ui-ux-pro-max-skill
claude plugin marketplace add DietrichGebert/ponytail
```

Y una vez por clon se instalan los plugins:

```sh
claude plugin install impeccable@impeccable --scope project
claude plugin install emil@emilkowalski --scope project
claude plugin install ui-ux-pro-max@ui-ux-pro-max-skill --scope project
claude plugin install ponytail@ponytail --scope project
```

Después se reinicia Claude Code y se acepta confiar en la carpeta del repo. Las skills propias del proyecto están en `.claude/skills/` y se cargan solas, como `preparar-entorno`.

## 3. Preparar el clon

```sh
task setup
```

- Crea `backend/.env` y `deploy/deploy-dev/.env` desde sus `.env.example`, si no existen. Sus claves son de desarrollo y solo sirven en tu equipo. Ningún `.env` se sube a git.
- Instala las dependencias de las tres partes.
- Instala los hooks de git: `gofmt` al hacer commit, Conventional Commits en el mensaje y `task check` de la parte que cambió al hacer push. Si en una parte solo se borran archivos, lefthook no la revisa: corre `task check` a mano.

Al terminar, `task doctor` debe decir «Todo listo».

## 4. Primera corrida

```sh
task dev
```

Levanta PostgreSQL y Mailpit en Docker, aplica las migraciones y arranca la API y la web con recarga. Las direcciones, el POS y las otras dos modalidades están en el [README](../README.md#tres-modalidades-de-ejecución).

## 5. Mocks

Primero el prototipo: ninguna pantalla se programa sin un mock aprobado. Las reglas están en [`CLAUDE.md`](../CLAUDE.md#primero-el-prototipo).

```text
design/                                  no se sube a git
  web/WEB-001-2026-12-22-catalogo/       catálogo y administración
    +page.svelte
  pos/POS-001-2026-12-22-venta/          punto de venta
    +page.svelte
```

Cada carpeta lleva el identificador, la fecha de creación y el nombre de la pantalla. Dentro van páginas de Svelte que importan los componentes reales con `#lib/…`.

```sh
task mock
```

Crea `design/` si falta y enciende los dos servidores temporales. La dirección de un mock es la de su carpeta:

| Servidor | Dirección de ejemplo |
|---|---|
| Vista completa | http://localhost:4500/web/WEB-001-2026-12-22-catalogo |
| Varias pantallas a la vez | http://localhost:4501/web/WEB-001-2026-12-22-catalogo |

Los cambios se ven al guardar, sin reiniciar. Para usar datos reales, `API_URL` apunta a la API local, que debe estar encendida (`task dev`). Los servidores se apagan con Ctrl+C, solo cuando el mock queda aprobado.

## 6. Cómo se trabaja

Cada paso del proyecto (una pantalla, una ruta, un arreglo) sigue este orden:

1. **Sesión nueva de Claude Code por paso.** Una sesión larga relee todo su historial en cada mensaje.
2. **Rama desde `develop`**, que crea la persona: `feat/…`, `fix/…`, `refactor/…` o `chore/…`.
3. **Plan y confirmación.** La IA lee la parte de `docs/` que indica la tabla de `CLAUDE.md`, revisa el catálogo antes de crear algo y muestra el plan del paso. No crea archivos hasta que la persona lo confirma.
4. **Mock, si es una pantalla.** Antes del plan carga las skills `impeccable`, `emil-design-eng` y `ui-ux-pro-max`, arma el mock y lo muestra en sus dos servidores (sección 5). Aplica los cambios con los servidores encendidos y vuelve a preguntar, hasta que la persona lo aprueba. Entonces los apaga y pasa el mock al proyecto.
5. **Código.** Si toca una tabla, primero su archivo de `backend/schema`, luego `task migrate:diff -- nombre_del_cambio` y luego la consulta con `task gen`. El contrato OpenAPI sale del código. Rige `ponytail`.
6. **Pruebas y jurado.** Toda prueba nueva o modificada la audita un subagente independiente, hasta que no queden hallazgos.
7. **`task check`.**
8. **La persona lo prueba en local**, con los pasos que le da la IA.
9. **La persona hace commit, push y el PR a `develop`.** La IA solo corre comandos de git de lectura y le da los demás con su explicación. Commits en Conventional Commits y sin ninguna firma ni mención de una IA. Al hacer push, lefthook corre `task check` en la parte que cambió; el CI lo confirma en el PR.

De `develop` se pasa a `main` con otro PR, solo cuando se decida desplegar.
