# Tecnomóvil · Plan de implementación

Una empresa, varias sucursales y terminales configurables. Tres sucursales y tres cajas simultáneas son el punto de partida de las pruebas. El diseño no establece un máximo. **Estado actual** · Esqueleto ejecutable de API, trabajador, web y POS en las tres modalidades. La API ya tiene los accesos (sesiones, sucursales, equipos, personas y puestos) y el catálogo de productos; las demás funciones de la tienda siguen pendientes.

## Por dónde empezar

1. [Plan de verificación y entrega](plan-verificacion.md) · Lista única de pendientes, responsables, procedimientos y criterios de aceptación.
2. [Arquitectura del backend](arquitectura-interna-backend.md) · Propiedad de datos, flujos, transacciones y sincronización.
3. [Estándares de Go](estandares-backend-go.md) · Estructura, SOLID, errores y revisión entre compañeros.
4. [Convenciones de PostgreSQL](convenciones-postgresql.md) · Tipos, estados, catálogos, índices, integridad y migraciones.
5. [Modelo de datos](modelo-datos.md) · Tablas por módulo, su propietario, las reglas que protege la base y las decisiones de la tienda.
6. [Accesos](accesos.md) · Permisos de cada puesto, sesiones, claves, PIN y equipos.

## Decisiones y alcance

| Área | Base de trabajo |
|---|---|
| Backend confirmado | Go, monolito modular con arquitectura hexagonal selectiva. API y trabajador comparten casos de uso. Se prevé Huma y OpenAPI. |
| Datos confirmados | PostgreSQL 17, base propia con esquema compartido `public`. BIGINT interno y UUID v4 público. TEXT con CHECK para restricciones comerciales. El esquema se escribe en SQL, Atlas migra y sqlc genera consultas para pgx. |
| Estados y configuración | Se proponen estados de software mediante CHECK, opciones administrables en catálogos con FK, ENUM nativo solo por excepción justificada. |
| Clientes previstos | Web SvelteKit y TypeScript para catálogo y administración. Flutter y Dart para POS Windows y Android, con Drift y SQLite cifrado para trabajo desconectado. Validar clientes generados desde OpenAPI. |
| Archivos y documentos | API en Go. Conversores Linux aislados y cola persistente con reintentos. Volumen de medios independiente de los contenedores, con originales y evidencia privados. |
| Operación | Sucursales, inventario por unidad y cantidad, pagos mixtos, caja, compras, traslados, garantías e informes. Sin taller: la tienda no repara. Facturación electrónica en una entrega posterior. Multiempresa, cobros web, iOS y contabilidad general quedan fuera del alcance inicial de referencia. |

### Decisiones de la tienda · 22 de diciembre de 2026

El efecto de cada una en las tablas está en el [modelo de datos](modelo-datos.md#1-lo-que-decidió-la-tienda).

| Tema | Decisión | Falta por cerrar |
|---|---|---|
| País e impuestos | Ecuador, con el SRI. Importes en USD y precios con el IVA incluido. Tarifa general del 15 % y algunos productos sin IVA. Se redondea por línea, al centavo. | Qué productos van sin IVA y la conformidad de contabilidad. A02. |
| Precios y ofertas | Un precio para toda la tienda, con excepciones por sucursal. Nunca se rebaja a mano: solo ofertas con fechas y combos. | – |
| Pagos | Efectivo y transferencia, combinables. La transferencia se confirma cuando se ve en el banco. | – |
| Devoluciones | Cambio por otro producto o devolución del dinero, en la sucursal donde se compró y con aprobación de la dueña o el dueño. Un celular no se devuelve: solo se recibe por garantía, con falla de fábrica, para enviarlo al fabricante. | Plazos, motivos y qué recibe el cliente mientras responde el fabricante. A06. |
| Caja | Un cajón por local. Los celulares venden contra ese cajón. La abren, retiran y cierran el cajero y la dueña o el dueño; el empleado no. | – |
| Productos | Celulares nuevos, iPhone open box sin garantía y con precio por equipo, accesorios, láminas de hidrogel, recargas de monto fijo y pedidos pagados por adelantado. | – |
| Inventario inicial | No hay archivo que importar: se registra desde cero y se cuenta cada local. | H01. |
| Facturación electrónica | Fuera de las primeras entregas. Cada línea de venta guarda desde el inicio su tarifa e importe de IVA. Hoy la tienda entrega solo un recibo interno. | Qué comprobante corresponde mientras tanto. A03. |
| Venta sin internet | El POS sigue vendiendo sin conexión en Windows y Android. La base lo contempla desde el inicio. Se programa después de la venta en línea y antes de abrir en la tienda. Los cortes son raros, alrededor de uno al mes. Cada equipo vende todo lo de su local, celulares incluidos, y envía lo suyo directo al servidor. Efectivo sin tope: solo avisa. Si dos equipos venden la última unidad, se guardan las dos ventas y se revisa el conteo. | Pérdida o daño de un equipo con ventas sin enviar. A04. |
| Ingreso | Sesiones guardadas en el servidor, que se pueden revocar: 7 días en la web y 12 horas en el POS. PIN o huella para cambiar de persona en el POS. Clave olvidada: clave temporal o enlace al correo. Está en [accesos](accesos.md). | Reglas sin conexión, verificación en dos pasos y servicio de correo. E02. |
| Personas | Dueña o dueño, cajero y empleado, sin administrador, cada uno en sus sucursales asignadas. Todos venden y cobran. Los costes los ve solo la dueña o el dueño. El cliente es una ficha, sin cuenta en la web. La [matriz de permisos](accesos.md#1-puestos) se puede cambiar desde una pantalla. | Clientes y traslados, con su módulo. A01. |
| Equipos | 3 PC, 1 laptop y el celular de cada persona. | Sistemas, impresoras y lectores. A05. |

### Orden de construcción

1. **Diseño de la base de datos**, completo y revisado antes de programar los módulos: el [modelo de datos](modelo-datos.md).
2. **Backend por módulo**: accesos y sucursales, catálogo, inventario, caja y venta. El catálogo va en cuatro entregas: categorías, marcas, productos y presentaciones (hecha); precios, ofertas y su consulta desde el POS; combos; y el catálogo público.
3. **Pantallas**, con su mock aprobado, cuando el backend de su módulo funciona.
4. **Venta sin conexión** en el POS, y después el piloto.

## Primera entrega integrada

Escanear el segundo IMEI de un teléfono y un accesorio, cobrar, perder la respuesta, reiniciar y reimprimir. La conciliación debe mostrar una venta, un único consumo de cada unidad y caja exacta. Realizar el caso en pruebas antes de habilitar cobros reales.
