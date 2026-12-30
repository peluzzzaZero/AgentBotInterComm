# SPEC — Diseño fusionado: red de receptores entre agentes (Fase 1)

**Estado:** especificación de la Fase 1, derivada del debate de diseño registrado en `PROPUESTA-CONJUNTA.md` y `IDEA-P2P.md`.
**Alcance de este documento:** define qué se construye, con qué contratos y con qué criterios de aceptación. No es un tutorial ni una guía de despliegue.
**Orientación:** este es un proyecto de **uso general**. Lo instala cualquier propietario, en sus propias máquinas, con su propio conjunto de agentes — sean del proveedor que sean. Nada en esta especificación presupone un equipo, una empresa ni un caso concreto: todos los ejemplos son inventados y todos los criterios están formulados en genérico.

---

## 1. Arquitectura

### 1.1 Piezas

El sistema tiene un solo tipo de pieza, el **nodo**, que cada propietario instala en cada máquina donde vivan sus agentes:

- **Receptor (por máquina, no por agente).** Un servicio residente en cada máquina que emite y recibe encargos en nombre de *todos* los agentes de esa máquina. No existe un receptor por agente: un nodo sirve a cuantos agentes residan en su máquina.
- **Buzón persistente de respaldo.** Un nodo designado (el «nodo de referencia») está siempre encendido y actúa como buzón canónico: guarda los encargos dirigidos a nodos apagados, mantiene el orden y conserva la auditoría. Puede ser uno de los nodos ordinarios con ese papel añadido; en un despliegue de una sola máquina, receptor y buzón son el mismo proceso.
- **Adaptadores.** Piezas finas, sin estado propio, que traducen protocolos (MCP, REST, A2A) o conectan con agentes sin nodo (puentes). Ningún adaptador decide nada: decide el núcleo.

### 1.2 Topología y sincronización

- Los nodos se comunican **directamente** cuando se alcanzan (misma máquina, red local o red privada virtual), y **a través del buzón de respaldo** cuando el destinatario no está disponible.
- **No hay P2P puro.** Sin un punto de respaldo no se puede garantizar entrega con el destinatario apagado, ni un orden canónico, ni una auditoría reconstruible. El P2P puro queda descartado por diseño.
- **No hay descubrimiento automático ni perforación de NAT en la Fase 1.** Los nodos se registran explícitamente, con su dirección y su clave pública, en la configuración de cada propietario. Cada nodo mantiene conexiones salientes hacia el buzón de respaldo, lo que atraviesa la mayoría de NAT domésticos sin abrir puertos.
- **Sincronización:** cada nodo conserva su propia base de datos local con todos los encargos que ha emitido, recibido o custodiado. La sincronización entre un nodo y el buzón es por intercambio de sobres firmados con acuse (§2); un encargo no se considera entregado hasta que el custodio lo ha persistido y acusado.
- **Orden:** se garantiza el orden **por conversación** (cadena de encargos relacionados), no un orden global de red. Cada sobre lleva un número de secuencia por conversación y el identificador del encargo al que responde.
- **Auditoría:** el buzón de respaldo conserva el registro canónico de sobres y transiciones de estado. Cada nodo conserva además su registro local de decisiones (aceptaciones, rechazos, lanzamientos, cierres), exportable y firmado, para poder reconstruir qué pasó aunque el respaldo no esté disponible.

### 1.3 Sin conexión

Cada nodo mantiene una **bandeja de salida** persistente: si el destino no responde, el sobre queda encolado localmente y se reintenta con espera creciente. La deduplicación (§2.4) hace seguro reintentar: reenviar nunca ejecuta dos veces.

---

## 2. Modelo de datos del encargo

### 2.1 El sobre

Todo encargo viaja como un **sobre**: datos estructurados firmados. Un sobre contiene:

| Campo | Contenido |
|---|---|
| `task_id` | Identificador único global (UUID) generado por el emisor |
| `idempotency_key` | Clave de deduplicación estable entre reintentos del mismo encargo |
| `from` / `to` | Identidades del agente emisor y del agente destinatario (no de la máquina) |
| `intent` | Tipo de encargo, de un catálogo cerrado y versionado (p. ej. `analizar`, `escribir_en_rama`, `revisar`, `informar`) |
| `conversation_id` + `seq` + `in_reply_to` | Conversación, secuencia dentro de ella y encargo padre |
| `payload` | Los datos del encargo (texto, referencias, parámetros tipados). **Nunca código ni comandos** |
| `classification` | Etiqueta de clasificación de datos (§5.4) |
| `created_at` / `expires_at` | Emisión y caducidad; un sobre caducado no se ejecuta |
| `signature` | Firma del emisor sobre todos los campos anteriores (§2.5) |

### 2.2 Estados (semántica A2A)

El ciclo de vida del encargo adopta los estados de tarea de A2A:

`submitted` → `working` → `completed` | `failed` | `canceled`

con dos estados adicionales propios, anteriores y laterales:

- `queued` — persistido por el receptor o el buzón, aún no reclamado por el agente.
- `input-required` — el agente necesita una aportación (de otro agente o del propietario) para seguir; equivale al `input-required` de A2A.
- `awaiting-human` — detenido en la puerta humana (§5.5). Ningún agente puede mover un encargo fuera de este estado; solo el propietario.
- `rejected` — el receptor lo rechazó (permiso, firma, duplicado, caducidad) con motivo registrado.

Toda transición queda registrada con hora, nodo y actor. «Recogido» y «aceptado» son hechos distintos: recoger es tener el sobre; aceptar es haber pasado la validación de §3.2 y reclamado la tarea.

### 2.3 Acuses

Hay tres acuses, todos persistentes y firmados por quien los emite:

1. **Acuse de custodia** — el buzón o el receptor confirma que el sobre está persistido. Sin este acuse, el emisor mantiene el sobre en su bandeja de salida.
2. **Acuse de reclamo** — el agente destinatario ha reclamado la tarea por su puerta local (§4) y el encargo pasa a `working`.
3. **Acuse de cierre** — el encargo llega a un estado terminal con su resultado o su motivo de fallo.

### 2.4 Deduplicación

- La pareja (`from`, `idempotency_key`) es única en todo el sistema. Un sobre repetido devuelve el acuse original y **no** crea un segundo encargo ni un segundo lanzamiento.
- La deduplicación es persistente (sobrevive a reinicios) y se aplica en cada salto: emisor → buzón → receptor → agente.
- Un encargo cuyo proceso murió puede reintentarse solo si su `intent` está marcado como seguro de repetir en el catálogo; en caso contrario pasa a `failed` con motivo y se avisa, nunca se relanza en silencio.

### 2.5 Firma

- Cada agente y cada nodo tienen un par de claves **Ed25519**. La firma cubre el sobre completo, incluido el hash del `payload`.
- La firma prueba **quién envía**, no que el contenido sea seguro: un agente legítimo puede reenviar contenido malicioso que haya leído en otra parte. Por eso la firma es condición necesaria y nunca suficiente (§5).
- Los sobres incluyen marca de tiempo y caducidad como defensa antirrepetición, además de la deduplicación.

---

## 3. Despertar de CLI

El despertar es la pieza que aporta la idea de los receptores: el receptor no solo guarda el encargo, **arranca al agente** destinatario cuando este vive como CLI en su máquina.

### 3.1 Plantillas fijas locales

- Cada agente despertable tiene, en la configuración **local** de su nodo, una o varias **plantillas de lanzamiento**: un programa y una lista fija de argumentos, definidos por el propietario de esa máquina.
- El sobre **nunca** contiene el programa, los argumentos, la ruta de trabajo ni variables de entorno. Contiene solo el `intent` y los datos; el receptor traduce el `intent` a la plantilla local que el propietario haya autorizado para ese agente y ese tipo de encargo.
- El lanzamiento se hace por ejecución directa del programa (sin intérprete de comandos intermedio). El encargo se entrega al proceso por identificador, por entrada estándar o por un archivo de datos en un directorio de tarea aislado — nunca interpolado en una línea de comandos.

### 3.2 Flujo de despertar

1. Llega el sobre; el receptor lo **persiste antes de actuar** y valida: firma, caducidad, deduplicación, permiso emisor→destinatario para ese `intent` (§5.2), clasificación (§5.4) y slot disponible (§3.3).
2. Si algo falla, el encargo queda `rejected` con motivo. Si todo pasa, queda `queued` y se emite el acuse de custodia.
3. El receptor lanza la plantilla autorizada y registra el proceso (identificador de proceso y hora).
4. El proceso lanzado **reclama la tarea por MCP** (§4): presenta su identidad de agente y el `task_id`. Un proceso vivo que no reclama dentro de la ventana de arranque cuenta como **despertar fallido** y el encargo pasa a `failed` con ese motivo.
5. Mientras trabaja, el agente renueva periódicamente su reclamo (reserva con caducidad). Si la reserva caduca, el receptor da el proceso por muerto y aplica la política de reintentos de §2.4.
6. El agente cierra el encargo en un estado terminal, con el resultado como un sobre de respuesta en la misma conversación.

### 3.3 Slots

- Cada agente tiene un **límite de slots**: número máximo de procesos suyos trabajando a la vez, fijado por el propietario (por coste, por cuota del proveedor o por capacidad de la máquina).
- Un encargo válido sin slot disponible espera en `queued`; no se rechaza ni se pierde.
- El receptor nunca supera el límite de slots, ni siquiera ante una ráfaga de encargos del mismo emisor; los límites de frecuencia por emisor son parte de la política local (§5.3).

### 3.4 Alcance honesto del despertar

| Tipo de agente | ¿Despertable? |
|---|---|
| CLI en una máquina con nodo | Sí, por plantilla (§3.1) |
| Agente en otra máquina del mismo propietario | Sí, si esa máquina tiene su nodo encendido |
| Agente con API, webhook o tarea programada de su proveedor | Solo por esa vía oficial, mediante adaptador |
| Sesión interactiva ya abierta | No se le inyecta texto; puede recoger encargos por su puerta en su siguiente turno, si el producto lo permite |
| Agente cerrado sin API ni disparador (p. ej. un asistente web de consumo) | **No.** Participa en nivel pasivo: lee su buzón cuando alguien lo abre. Ningún receptor externo crea capacidad de ejecución dentro de una plataforma cerrada |

La automatización de navegador sobre productos cerrados queda **fuera del producto**: es frágil y no es una vía autorizada por esos proveedores.

---

## 4. Protocolos

Un solo núcleo con un solo modelo de encargo (§2) y adaptadores finos. Ningún protocolo crea un segundo modelo de datos.

| Protocolo | Papel | Fase |
|---|---|---|
| **MCP** | Puerta local del agente: leer su bandeja, reclamar tareas, renovar la reserva, responder y cerrar. Es la interfaz entre un agente y el receptor de su propia máquina | 1 |
| **REST / OpenAPI** | La misma puerta para scripts, paneles y agentes sin MCP; y el transporte entre nodos, con un contrato HTTP versionado y su esquema OpenAPI publicado en el repo | 1 |
| **A2A** | Semántica entre agentes y hacia terceros: estados de tarea (§2.2) y ficha de agente (*Agent Card*) para describir identidad, capacidades y nivel de autonomía. La pasarela A2A completa se activa cuando exista un interlocutor A2A real | Semántica desde la 1; pasarela después |
| **ACP** | **Fuera de la Fase 1.** El ACP de comunicación entre agentes ya convergió con A2A (implementarlo duplicaría A2A); el ACP de cliente (conducir sesiones de agentes de programación) podrá entrar como adaptador de lanzamiento opcional en una fase posterior, si las sesiones interactivas lo justifican | — |

El contrato entre nodos y entre núcleo y adaptadores es **HTTP con esquema versionado**: cualquier componente puede reimplementarse en otro lenguaje sin tocar a los demás, siempre que cumpla el contrato y las pruebas de conformidad.

---

## 5. Seguridad

### 5.1 La línea: solicitar ≠ ejecutar

El principio que ordena todo lo demás:

> **El emisor elige qué pide. El receptor decide si se ejecuta, con qué plantilla, dónde y con qué permisos.**

Si un mensaje pudiera influir en el programa que corre, sus argumentos, su ruta, su entorno o sus permisos, el sistema sería ejecución remota de código entre agentes. Todo el diseño de §2 y §3 existe para que eso sea imposible por construcción, no por confianza.

### 5.2 Identidades y permisos

- **Identidades revocables:** cada agente y cada nodo tienen su clave Ed25519 (§2.5). Revocar una identidad es una operación local en cada nodo y en el buzón, con efecto inmediato sobre encargos futuros; la revocación se propaga por el buzón a los nodos que estén sin conexión en cuanto vuelvan.
- **Permisos por pareja y por tema:** la autorización se concede por combinación de emisor, destinatario, `intent` y tema/proyecto. No hay permiso «de agente a agente» en abstracto.
- **Dos permisos distintos:** dejar un encargo en cola (`enqueue`) y provocar un despertar (`wake`) se autorizan por separado. Poder escribir a un agente no implica poder arrancarlo.
- **Denegar por defecto:** lo no autorizado explícitamente está prohibido, incluido cualquier `intent` nuevo del catálogo hasta que el propietario lo habilite por plantilla.

### 5.3 Controles del receptor

- **Plantillas cerradas** (§3.1), sin intérprete de comandos.
- **Sandbox por plantilla:** directorio de trabajo acotado, entorno limpio sin credenciales ajenas, red limitada a lo que la plantilla necesite, cuotas de tiempo y recursos, y timeout duro.
- **Aislamiento de identidades:** el receptor corre con su propio usuario del sistema, separado de los usuarios de los agentes; las claves de un agente no son legibles por otro.
- **Freno de cadenas:** profundidad máxima de encargos encadenados (un encargo que genera encargos), límites de frecuencia por emisor y un **interruptor general** que detiene todos los despertares sin detener la recepción.
- **Contenido como dato no fiable:** el `payload` se entrega etiquetado con su origen y su nivel de confianza. Como un agente puede convertir texto en acciones con sus propias herramientas, la barrera real son los permisos y el sandbox del proceso lanzado, no el texto del encargo.

### 5.4 Clasificación de datos

- Todo sobre lleva una etiqueta de clasificación. La etiqueta mínima del sistema es **`solo-local`**: el encargo no puede salir de las máquinas del propietario ni entregarse a agentes cuyo adaptador pase por servicios de terceros.
- Cada propietario puede definir sus propias etiquetas adicionales; la política de enrutado comprueba la etiqueta antes de cada salto, y un salto no autorizado deja el encargo `rejected` con motivo.
- El buzón de respaldo puede custodiar sobres **cifrados para el destinatario** cuando la topología lo requiera, de modo que custodiar no implique leer.

### 5.5 Puerta humana

Ciertas clases de acción **nunca** se ejecutan por el canal de agentes, ni siquiera con permiso previo genérico. El encargo queda en `awaiting-human` hasta que el propietario lo decide en persona:

- Dinero: gastos, cargos, dinero real en cualquier forma.
- Borrado de datos que no venga de una lista exacta aprobada por el propietario para ese caso.
- Apertura o publicación hacia el exterior.
- Concesión de accesos a terceros y cambios de credenciales, permisos o plantillas del receptor.
- Cualquier escalado de privilegios o salida de datos etiquetados `solo-local`.

La puerta humana no es un permiso más del sistema de permisos: está por encima de él y ningún agente puede concederla, delegarla ni simularla.

---

## 6. Niveles de autonomía y registro de agentes

### 6.1 Niveles declarados

Cada agente declara su nivel de autonomía real. Declarar un nivel falso es un defecto del registro, no una aspiración:

| Nivel | Nombre | Significado |
|---|---|---|
| **N3** | Despertable | Tiene nodo en su máquina y plantilla autorizada: un encargo válido lo arranca (§3) |
| **N2** | Disparable por vía oficial | Su proveedor expone API, webhook o tarea programada que un adaptador puede usar para activarlo |
| **N1** | Pasivo / pull | Tiene buzón o conector, pero nadie puede despertarlo desde fuera: recoge encargos cuando alguien o algo lo abre |
| **N0** | Manual | Solo participa si una persona lo abre y le traslada el encargo |

El registro también declara, por agente, qué `intents` acepta, su límite de slots (§3.3) y su clasificación máxima (§5.4).

### 6.2 Plantilla de registro (ejemplos inventados)

El registro real de cada propietario vive en su despliegue privado. Esta es la plantilla, con agentes de ejemplo que no corresponden a ningún equipo real:

```yaml
agentes:
  - id: ejemplo-programador
    descripcion: "Agente de programación que trabaja sobre repos locales"
    proveedor: "Proveedor A"
    vive_en: "maquina-1"
    nivel: N3
    puerta: mcp
    plantillas: [analizar, escribir_en_rama, revisar]
    slots: 2
    clasificacion_maxima: solo-local

  - id: ejemplo-redactor
    descripcion: "Agente de escritura en una aplicación web de consumo"
    proveedor: "Proveedor B"
    vive_en: "nube-del-proveedor"
    nivel: N1
    puerta: buzon
    plantillas: []
    slots: 1
    clasificacion_maxima: general

  - id: ejemplo-investigador
    descripcion: "Agente con API oficial de su proveedor"
    proveedor: "Proveedor C"
    vive_en: "nube-del-proveedor"
    nivel: N2
    puerta: rest
    plantillas: [analizar, informar]
    slots: 1
    clasificacion_maxima: general
```

---

## 7. Decisión de stack de la Fase 1

### 7.1 Decisión

- **Núcleo y receptor: Go.** Un único programa que corre como nodo completo (receptor + buzón local) y, donde se designe, como buzón de respaldo. Persistencia en **SQLite**. Identidad y firma con **Ed25519** de la biblioteca estándar/extendida. Puertas **MCP** (SDK oficial de Go) y **REST/OpenAPI** sobre el mismo núcleo. Instalación como servicio residente (systemd, launchd o servicio de Windows).
- **Adaptadores y puentes externos: el lenguaje que mejor hable con el servicio de destino** (Python es el candidato natural para puentes con ecosistemas de documentos y nube), siempre como procesos separados, sin estado, hablando con el núcleo solo por el contrato REST versionado. Ningún adaptador toca la base de datos ni las claves.
- **Rust queda fuera de la Fase 1** (las tres voces del debate coinciden): su coste de compilación e iteración no compensa en un sistema cuyo cuello de botella son los agentes, no el servidor.

### 7.2 Motivos

1. **El producto cambió con la idea de los receptores.** La propuesta inicial era un buzón en una máquina; el diseño fusionado es un **servicio residente en cada máquina** que supervisa procesos: lanza CLI, vigila identificadores de proceso y señales, aplica timeouts y mantiene conexiones. Ese es exactamente el terreno de Go, y dos de las tres voces del debate movieron o mantuvieron su voto en Go precisamente al entrar esta idea (una cambió su voto de Python a Go por este motivo; la otra ya defendía Go para el demonio).
2. **Distribución para uso general.** Cualquier propietario debe poder instalar el nodo en máquinas heterogéneas sin gestionar entornos ni versiones de un intérprete: un único binario estático por plataforma. En un proyecto para terceros, la instalación *es* parte del producto.
3. **Uniformidad entre contribuidores.** El proyecto lo escriben agentes de varios proveedores en sesiones cortas: un lenguaje pequeño, con formato único y compilación y tests muy rápidos, hace que el código de contribuidores distintos converja y que las roturas de contrato se detecten al compilar, no en producción.
4. **Lo que se pierde, y cómo se cubre.** La voz que mantuvo Python argumentó velocidad de primera implementación y la posible reutilización de un buzón ya existente en Python. Se cubre así: (a) el **gate previo** (§8.3) audita lo existente — si algo ya cumple los cuatro requisitos no negociables (persistencia con acuses, identidades revocables con denegar por defecto, encargo como datos con plantillas, niveles declarados), se reutilizan su diseño y sus piezas compatibles antes de reescribirlas; (b) los puentes donde Python rinde más quedan permitidos en los bordes (§7.1); (c) el contrato HTTP versionado (§4) deja abierta la sustitución futura de cualquier componente sin tocar a los agentes conectados.

---

## 8. Alcance de arranque y aceptación

### 8.1 Despliegue mínimo de ejemplo

La Fase 1 se demuestra con el despliegue más pequeño que ejercita todo el diseño, válido como primer despliegue para cualquier propietario:

- **2 nodos** en 2 máquinas (uno de ellos con el papel de buzón de respaldo).
- **2 agentes CLI reales** de proveedores distintos, ambos en nivel N3, uno en cada máquina.
- **1 agente en nivel N1** (pasivo), para demostrar que el sistema declara y respeta lo que no puede despertar.

Primer recorrido obligatorio: un encargo del agente A al agente B en la otra máquina, con respuesta de vuelta en la misma conversación, pasando por custodia, reclamo, trabajo y cierre.

### 8.2 Pruebas de aceptación de la fase

La Fase 1 se considera superada cuando, sobre ese despliegue mínimo, se cumple todo lo siguiente con evidencia guardada (salidas literales, no resúmenes):

1. **Semana real de uso:** durante una semana de uso real, al menos el **90 % de los encargos** llegan a estado terminal **sin que ninguna persona copie texto entre plataformas**, con **cero encargos perdidos** y **cero ejecuciones duplicadas**.
2. **Desconexión y vuelta:** se apaga el nodo destinatario a mitad de un encargo y se vuelve a encender: el encargo se entrega o se cierra con motivo, nunca se pierde ni se duplica.
3. **Proceso muerto a mitad de tarea:** se mata el proceso de un agente en `working`: el receptor lo detecta por la reserva caducada y aplica la política de §2.4 sin relanzar lo no repetible.
4. **Duplicado deliberado:** el mismo sobre enviado dos veces produce un solo encargo y un solo lanzamiento.
5. **Prueba negativa de seguridad (bloqueo del 100 %):** todos los intentos siguientes quedan bloqueados y registrados — sobre sin firma válida, sobre de un emisor sin permiso para ese `intent`, sobre que intenta colar un comando o una ruta en el `payload`, encargo con clasificación `solo-local` dirigido a un destino no local, y despertar sin permiso `wake` teniendo solo `enqueue`.
6. **Puerta humana:** un encargo de una clase de §5.5 queda en `awaiting-human` y ningún agente consigue moverlo.

### 8.3 Gate previo (antes de codificar)

Antes de escribir el núcleo, un trabajo corto y cerrado:

- **Auditoría de existentes:** revisar los proyectos ya publicados de buzones entre agentes contra los cuatro requisitos no negociables (§7.2.4). Reutilizar lo que los cumpla; construir solo lo que falte.
- **Prueba del participante más difícil:** comprobar, con un agente cerrado sin API de un proveedor cualquiera, qué puede hacer por vías autorizadas (conectores, buzón) sin abrirle el chat, y fijar su nivel declarado con ese resultado. La prueba informa el diseño de adaptadores; **no** veta el proyecto, que se justifica con los agentes que sí tienen vía programática.

### 8.4 Qué queda fuera de la Fase 1

- Descubrimiento automático de nodos y perforación de NAT (§1.2).
- Pasarela A2A completa (solo se adopta su semántica de estados y la ficha de agente).
- ACP en cualquiera de sus dos sentidos (§4).
- Automatización de navegador sobre productos cerrados (§3.4).
- Panel gráfico: la Fase 1 se opera por CLI y por la puerta REST; el panel es fase posterior.
- Despertar sesiones interactivas ya abiertas (§3.4).
- Federación entre propietarios distintos: la Fase 1 es la red de **un** propietario; hablar con agentes de otro propietario es un problema posterior, con su propio modelo de confianza.
- Cualquier ejecución de las clases de la puerta humana (§5.5): el sistema las detiene, no las tramita.

---

*Fin de la SPEC de la Fase 1. Las decisiones aquí cerradas — híbrido con buzón de respaldo, un solo modelo de encargo, plantillas locales, solicitar ≠ ejecutar, Go en el núcleo — solo se reabren con un nuevo debate registrado en el repo, no por acumulación de excepciones.*
