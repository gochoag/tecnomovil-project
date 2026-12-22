# Tecnomóvil · Accesos

**Decidido por la tienda** · 22 de diciembre de 2026. Quién puede hacer qué, cuánto dura una sesión y cómo se recupera una clave. Las tablas están en el [modelo de datos](modelo-datos.md#31-sucursales-y-accesos).

## 1. Puestos

La dueña o el dueño puede todo en todas las sucursales. Las demás personas tienen un puesto en cada sucursal donde trabajan. Los puestos y sus permisos se guardan en tablas, y la dueña o el dueño los cambia desde una pantalla. Estos son los permisos al empezar:

| Acción | Dueña o dueño | Cajero | Empleado | ¿Se puede cambiar? |
|---|---|---|---|---|
| Vender y cobrar, en un equipo autorizado | Sí | Su local | Su local | Sí |
| Abrir caja, anotar retiros y cerrar | Sí | Su local | No | Sí |
| Registrar mercadería y corregir conteos | Sí | Su local | No | Sí |
| Ver ventas y pedir una devolución | Sí | Su local | Su local | Sí |
| Ver cuántas unidades hay en otro local | Sí | Sí | Sí | Sí |
| Bloquear un equipo perdido | Sí | Su local | No | Sí |
| Aprobar devoluciones y ver costes | Sí | No | No | No |
| Sucursales, personas, puestos, claves y autorizar equipos | Sí | No | No | No |

- **Lo que no se puede cambiar** no aparece en la pantalla de permisos: nadie se da permisos a sí mismo ni ve los costes por un clic equivocado.
- **Un permiso existe porque el programa lo comprueba.** Cada módulo agrega los suyos en su migración, junto con los puestos iniciales que lo tienen. La API solo puede leer esa lista.
- **Sin permiso** responde `403`. Lo que está **fuera de su sucursal** se oculta, como si no existiera.

| Ejemplo | Resultado |
|---|---|
| Ana, cajera de Norte, bloquea el celular perdido de Luis, de Norte | Permitido |
| Ana bloquea un equipo de Centro | Para ella no existe |
| Luis, empleado de Norte, ve que en Centro quedan dos iPhone | Permitido. No ve las ventas ni la caja de Centro |
| Luis cierra la caja de Norte | Sin permiso |
| Luis busca una venta que hizo Ana en Norte y pide la devolución | Permitido. La aprueba la dueña o el dueño |

## 2. Sesiones

| | Web | POS |
|---|---|---|
| Quién ingresa | Todos, cada uno a lo de sus sucursales | Quien trabaja en la sucursal del equipo |
| Con qué | Usuario y clave | Usuario y clave en un equipo autorizado. Después, el PIN |
| Cuánto dura | 7 días, aunque no se use | 12 horas desde la clave. No se bloquea por inactividad |
| Para qué | Todo, según su puesto | Vender y cobrar. Las sucursales y los equipos se administran solo en la web |

- **PIN**: 4 números, sin repetir uno solo ni ponerlos en orden. Sirve para cambiar de persona en el POS, si esa persona ya ingresó con su clave en ese equipo en las últimas 12 horas. No sirve en la web ni en un equipo sin autorizar, y no alarga esas 12 horas.
- **Dejar el puesto no es cerrar sesión**: si Ana le deja la caja a Luis, vuelve con su PIN. Si cierra su sesión, vuelve con su clave.
- **La sesión del POS deja de servir antes** si bloquean el equipo, y también mientras la sucursal esté desactivada o la persona no trabaje en ella.
- **Huella en Android**: reemplaza al PIN. El celular guarda el PIN cifrado y la huella lo libera. La huella no sale del teléfono y el servidor no cambia.
- **En la web** la sesión va en una cookie `HttpOnly`, `Secure` y `SameSite=Strict`. La web y la API deben compartir dominio, como `tienda.com` y `api.tienda.com`. Un cambio pedido desde otro sitio se rechaza.
- **En el POS** va en la cabecera `Authorization`. Administrar desde ahí se rechaza: si la dueña deja su sesión abierta en la caja, bastaría un PIN de 4 números para autorizar un equipo.
- **Todas se guardan en el servidor** y se pueden cerrar desde ahí. La base guarda la huella del token, nunca el token.

## 3. Claves

- **Largo**: de 10 a 128 caracteres, sin exigir símbolos. La base guarda su huella Argon2id.
- **Cinco fallos seguidos** bloquean la clave 15 minutos. El PIN tiene su propio contador: quien prueba claves desde la web no bloquea a nadie en la caja. Una sesión ya abierta sigue sirviendo.
- **Ingresar con datos incorrectos, un usuario que no existe o una cuenta bloqueada responde lo mismo.** Un PIN incorrecto y uno bloqueado, también. La pantalla debe avisar siempre de la espera de 15 minutos.
- **Clave olvidada**, por dos vías: la dueña o el dueño da una clave temporal, o la persona pide un enlace a su correo.
- **Clave temporal**: vence en 24 horas, cierra las sesiones abiertas y obliga a poner una propia antes de hacer otra cosa.
- **Cambiar la clave** cierra las demás sesiones de esa persona. Cambiar el PIN también pide la clave.

## 4. Equipos

- Quien estrena un equipo ingresa en el POS con su clave y el equipo queda en espera. Lo autoriza solo la dueña o el dueño, que ahí elige su sucursal.
- Cada equipo recibe un código, P1, P2, P3…, que será el prefijo de sus recibos. No se reutiliza aunque el equipo se bloquee.
- Bloquear un equipo cierra sus sesiones al instante. No vuelve a servir: si aparece, se autoriza como nuevo.
- Quien trabaja en dos sucursales puede cambiar de local, desde el POS, el celular que está usando. Una PC solo la mueve la dueña o el dueño, desde la web.
- Quien tiene una clave temporal pone primero la suya, y después estrena un equipo.
- En una sucursal desactivada no ingresa nadie. Por ahora se desactiva sin mirar si tiene la caja abierta o existencias: esa comprobación llega con los módulos de caja e inventario.

## 5. Comandos del servidor

| Comando | Qué hace |
|---|---|
| `admin create-jefa` | Registra a una dueña o un dueño. Pide nombres, correo opcional, usuario y clave |
| `admin reset-password <usuario>` | Pone una clave temporal. Es la salida si la olvida la única dueña o el único dueño |

En desarrollo, `task admin -- create-jefa`. En el VPS, dentro del contenedor `app`: `/app/admin create-jefa`.

## 6. Auditoría

Ingresar, cambiar de persona, cerrar sesión, cambiar clave o PIN, los cambios de sucursales y equipos y los comandos del servidor quedan en `audit_log`, en la misma transacción que el cambio. También los rechazos por falta de permiso, aunque solo se quisiera ver una lista, y por clave o PIN incorrectos de una persona activa. Los intentos contra un usuario bloqueado o que no existe no se anotan: desde fuera se podría llenar el historial.

## 7. Estado

| Entrega | Contenido | Estado |
|---|---|---|
| 1 | Ingreso en la web, clave, PIN, bloqueo y comandos del servidor | Programada |
| 2 | Sucursales, equipos, ingreso en el POS y cambio de persona con PIN. Sin pantallas | Programada |
| 3 | Personas, puestos, permisos y cierre de sesiones de otros | Pendiente |
| 4 | Enlace al correo. Falta elegir el servicio de envío | Pendiente |

**Sin resolver**
- Verificación en dos pasos para la dueña o el dueño (E02).
- Límite de intentos por dirección de red (E03). Sin él, quien sepa un usuario puede bloquear su ingreso en la web una y otra vez.
