---
name: preparar-entorno
description: Prepara el equipo de quien se suma a Tecnomóvil la primera vez (o cuando task doctor falla) - revisa herramientas con task doctor, guía lo que falta, plugins de Claude Code, task setup, y confirma que task dev y task check pasan. Úsala la primera vez en un equipo nuevo, si task doctor falla o si la persona pide preparar el entorno.
---

# Preparar el entorno de Tecnomóvil

La guía es `docs/inicio.md`: léela entera antes de empezar y síguela en su orden. Esta skill dice cómo recorrerla con la persona. Habla en español y explica cada paso en una o dos frases.

## Reglas

- **Instalar lo hace la persona**, o tú con su permiso explícito para cada programa. Nunca cambies la configuración del sistema (PATH, servicios) por tu cuenta.
- **Claves y `.env`**: `task setup` los crea desde sus `.env.example`, que ya funcionan en local. No los leas ni los muestres, y nunca inventes ni escribas credenciales.
- **Git**: solo comandos de lectura. Lo que cambia algo (rama, commit, push, `gh pr create`) lo corre la persona; dale el comando exacto y qué hace.
- No detengas un `task dev` que ya esté corriendo ni levantes un segundo: mira antes si 5173 y 8090 responden.
- Nada de parches de entorno: si algo falla por cómo está instalado, se arregla la instalación.

## Pasos

1. **`task doctor`** desde la raíz del repo. Si Task o Go faltan, no corre: empieza por instalarlos. Por cada herramienta con `FALTA`, dile a la persona el comando de su sistema (sección 1 de la guía) y espera a que la instale; vuelve a correrlo. En un clon nuevo, `Preparación` sigue en `FALTA` hasta el paso 3. Los `aviso` se explican, no bloquean. Doctor no revisa GitHub CLI: compruébalo con `gh auth status`; si falta, ofrece instalarlo, y el `gh auth login` lo hace la persona.
2. **Plugins de Claude Code** (sección 2): confirma que registró los cuatro marketplaces con `claude plugin marketplace add …` y que instaló los cuatro plugins con `claude plugin install … --scope project`. Hace falta reiniciar Claude Code para que carguen.
3. **`task setup`** (sección 3): avisa de que también instala los hooks de git de este clon y espera su visto bueno. Después, `task doctor` debe decir «Todo listo».
4. **Primera corrida** (sección 4): la persona corre `task dev` en su consola. Comprueba que respondan http://localhost:8090/ready y http://localhost:5173. Si va a trabajar en el POS, revisa con `flutter doctor` lo que falta para su plataforma.
5. **`task check`**: debe pasar en verde. Si falla, muestra la salida y busca la causa con la persona; no lo saltes.
6. **El flujo de trabajo** (sección 6): explícaselo en un resumen corto, con énfasis en una sesión nueva por paso, plan y confirmación antes de crear archivos, el jurado de pruebas y que commit, push y PR los hace la persona.

Al terminar, resume qué quedó listo y qué quedó pendiente (por ejemplo, un `aviso` de doctor).
