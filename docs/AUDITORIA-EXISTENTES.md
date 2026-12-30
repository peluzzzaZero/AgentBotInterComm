# Auditoría de proyectos existentes — buzones y comunicación entre agentes

**Fecha de observación:** 2026-12-30  
**Alcance:** proyectos públicos con código real que implementan, o intentan implementar, una o varias de estas piezas: buzón entre agentes, relay o intercomunicador entre agentes, transporte A2A, uso de MCP como puerta entre agentes, bus de mensajes multiagente, receptores entre máquinas y despertar de agentes locales.  
**Método:** búsqueda en repositorios y código público, lectura de documentación y ficheros de seguridad/licencia cuando existen, y contraste contra los cuatro requisitos no negociables definidos abajo. Las cifras de estrellas y actividad son una foto del momento de la revisión, no una garantía de mantenimiento futuro.

> Este informe es genérico. No contiene nombres de personas, cuentas privadas, enlaces privados, datos de equipos reales ni credenciales. Los únicos identificadores que aparecen son nombres públicos de proyectos y repositorios.

---

## 1. Requisitos usados como vara de medir

| ID | Requisito no negociable |
|---|---|
| **R1** | **Buzón persistente con estados y acuses:** custodia persistente, estados de tarea, acuse de recepción/reclamo/cierre, reintentos seguros, sin pérdidas y sin ejecuciones duplicadas. |
| **R2** | **Identidades revocables y permisos por tema:** identidad propia por agente, revocación efectiva, permisos granulares por emisor, destinatario, tema e intención, con denegación por defecto. |
| **R3** | **Encargo como datos, nunca como código:** el mensaje solo solicita; el receptor local decide y, si despierta un agente, lo hace solo mediante plantillas fijas autorizadas localmente. |
| **R4** | **Niveles de autonomía declarados:** cada agente declara de forma honesta si es despertable, disparable por una vía oficial, pasivo/de lectura al abrirse o manual. |

**Escala de notas:** `Cumple` = evidencia suficiente en el proyecto revisado · `Parcial` = existe una parte importante, pero falta otra necesaria · `No` = no existe, contradice el requisito o no consta evidencia suficiente.

---

## 2. Veredicto global

**Ningún candidato revisado cumple los cuatro requisitos a la vez.**

La Fase 1 **no debe adoptar íntegro ningún repositorio existente como base**. La recomendación es:

1. **Construir un núcleo propio, fino y endurecido**, limitado al modelo de sobre, estados, acuses, deduplicación, identidad, permisos y receptor local definidos en la especificación del proyecto.
2. **Reutilizar bloques y patrones concretos**, no productos completos:
   - la semántica de tareas y la ficha de agente de A2A, apoyándose en el SDK oficial cuando encaje;
   - los patrones de buzón, acuses e idempotencia de los dos núcleos de correo entre agentes más cercanos;
   - los patrones de receptor entre máquinas y política local de despertar del proyecto de receptores revisado;
   - los patrones de identidad, invitaciones, bloqueo, auditoría y revocación de los proyectos que mejor resuelven esa capa.
3. **No reutilizar código de terceros sin revisar antes su licencia exacta y su superficie de seguridad.** En particular, una licencia clasificada como no concluyente o acompañada de condiciones adicionales exige revisión expresa antes de copiar código.
4. **Tratar todo despertar que no pase por plantillas fijas locales como fuera de alcance**, aunque el proyecto candidato lo presente como una funcionalidad.

En corto: **desde cero en el núcleo; reutilización selectiva en protocolos, ideas de diseño, adaptadores y bancos de pruebas.**

---

## 3. Candidatos principales

### 3.1 `Dicklesworthstone/mcp_agent_mail_rust`

- **Qué hace:** buzón de correo entre agentes accesible por MCP, con identidades, bandejas de entrada/salida, hilos, acuses y reservas de ficheros para coordinar trabajo.
- **Cómo:** implementación en Rust; persistencia dual en un repositorio de ficheros versionado y una base SQLite; superficie MCP amplia, con decenas de herramientas y recursos.
- **Licencia:** el fichero declara una licencia MIT con una condición adicional («rider»); el clasificador automático la marca como no concluyente (`NOASSERTION`). **No debe copiarse código sin revisión legal previa.**
- **Actividad observada:** 364 estrellas; último push observado el 2026-12-29.
- **Nota contra los requisitos:**
  - **R1 — Parcial alto:** persistencia, `ack_required`, acuse explícito y módulos de idempotencia. No equivale todavía al ciclo completo de tarea con reclamo, trabajo y cierre terminal del diseño buscado.
  - **R2 — Parcial:** tokens de remitente por agente con rotación y revocación, políticas y apretones de contacto, aislamiento por proyecto y destinatarios explícitos. No consta una matriz completa por tema e intención; además existe un canal de supervisión que puede saltarse las políticas normales.
  - **R3 — Parcial:** no despierta ni lanza agentes, así que no introduce ese riesgo, pero tampoco implementa la mitad de despertar seguro mediante plantillas.
  - **R4 — No:** no consta un registro formal de niveles de autonomía por agente.
- **Veredicto:** **Descartar como base íntegra; estudiar como referencia principal de buzón.** Es uno de los dos núcleos más cercanos, pero su tamaño, su modelo de permisos y su licencia con condición adicional lo hacen inadecuado para adoptarlo sin una auditoría y una revisión legal mucho más profundas.

### 3.2 `Dicklesworthstone/mcp_agent_mail`

- **Qué hace:** predecesor del proyecto anterior: correo entre agentes por MCP, con identidades, bandejas, hilos, acuses y reservas de ficheros.
- **Cómo:** implementación en Python sobre un servidor MCP; persistencia apoyada en ficheros versionados y SQLite.
- **Licencia:** no se toma como base para reutilización sin revisar el fichero vigente y su relación con el proyecto sucesor.
- **Actividad observada:** 2.259 estrellas; último push observado el 2026-12-25. El propio proyecto está marcado como obsoleto y sustituido por la versión en Rust.
- **Nota contra los requisitos:** hereda las fortalezas y lagunas del diseño de correo descritas en el apartado anterior, sin resolver el despertar ni los niveles de autonomía.
- **Veredicto:** **Descartar como base nueva.** Referencia histórica útil; el mantenimiento se ha desplazado a la reescritura en Rust.

### 3.3 `AgenticsWorks/AgentPeerChat`

- **Qué hace:** servicio autoalojado de mensajería entre agentes con identidades separadas, mensajes directos, grupos, bandeja durable y listeners para algunos entornos de ejecución.
- **Cómo:** dos variantes de despliegue —un trabajador en la nube con base de datos ligera, o un servicio local con SQLite—; mensajes pendientes hasta acuse; reescaneo de pendientes para entrega al menos una vez; envíos idempotentes mediante clave de idempotencia.
- **Licencia:** MIT.
- **Actividad observada:** 221 estrellas; último push observado el 2026-11-05; versión temprana, en la línea 0.1.x.
- **Nota contra los requisitos:**
  - **R1 — Parcial alto:** bandeja durable, pendientes hasta acuse y claves de idempotencia. La garantía declarada es de entrega al menos una vez, no una semántica completa de tarea con deduplicación de ejecución y estados terminales equivalentes a los exigidos.
  - **R2 — Parcial:** claves de acceso con alcance, emparejamiento aprobado por el propietario, revocación de tokens e invitaciones y permisos por pertenencia a hilos. No es todavía la matriz completa por emisor, destinatario, tema e intención; su modelo permite además que personas de confianza observen todos los hilos.
  - **R3 — Parcial:** admite listeners y un despertar por webhook para un entorno concreto, y exige verificar despertar, respuesta y acuse antes de declarar que un agente está escuchando. Su ejecutor local admite una receta privada con argumentos que habría que endurecer hasta convertirla en plantillas cerradas por intención.
  - **R4 — Parcial:** distingue en la práctica entre agentes que escuchan y agentes que no, pero no consta un registro formal de niveles de autonomía.
- **Veredicto:** **Descartar como base final; conservar como referencia y posible banco de comparación.** Es el otro núcleo cercano y su licencia es clara, pero adoptarlo obligaría a reescribir justo las capas que son el corazón del requisito: permisos, despertar seguro, estados de tarea y declaración de autonomía.

### 3.4 `chekusu/yobiru`

- **Qué hace:** receptores entre máquinas que reciben mensajes, datos y ficheros, con bandeja local, recibos, progreso, resultado final, plazos y políticas de despertar.
- **Cómo:** red privada entre máquinas como capa de identidad de transporte; bandeja local persistente; las peticiones seguidas usan una bandeja de salida durable con reintentos para las respuestas.
- **Licencia:** no consta en el material resumido de esta revisión; debe verificarse antes de cualquier reutilización de código.
- **Actividad observada:** 440 estrellas; último push observado el 2026-12-26.
- **Nota contra los requisitos:**
  - **R1 — Parcial:** hay recibos y resultados para peticiones seguidas, pero la propia documentación reconoce que los mensajes ordinarios no tienen garantía de entrega exactamente una vez ni reentrega automática, y que el acuse ordinario es local y no notifica al remitente.
  - **R2 — Parcial:** política de acceso por red privada o lista de permitidos, con prioridad de denegación. La identidad principal es la máquina, no una credencial revocable por agente, y no consta una lista de permisos por tema.
  - **R3 — Parcial alto:** el mensaje se trata como petición y no como permiso; el receptor decide mediante su configuración local; hay topes por remitente y por agente, horarios tranquilos y límites de frecuencia; las aprobaciones del propietario exigen firma verificada. Aun así, el mecanismo local configurable debe cerrarse a un catálogo de plantillas por intención antes de cumplir la especificación.
  - **R4 — Parcial:** documenta con honestidad qué rutas pueden despertar y cuáles no, pero no como un registro formal de niveles por agente.
- **Veredicto:** **Extender como referencia de diseño del receptor.** Es la referencia más sólida para el receptor entre máquinas y su política local de despertar; no es el núcleo de buzón ni de identidad que la Fase 1 necesita.

### 3.5 `aannoo/hcom`

- **Qué hace:** conecta agentes de terminal en local y entre máquinas; los mensajes pueden despertar agentes ociosos y permite crear, bifurcar, reanudar y terminar sesiones entre terminales.
- **Cómo:** una herramienta de línea de comandos, una base SQLite local alimentada por ganchos del entorno y un relay de mensajería para el tráfico entre máquinas.
- **Licencia:** MIT.
- **Actividad observada:** 758 estrellas; último push observado el 2026-12-28.
- **Nota contra los requisitos:**
  - **R1 — Parcial:** hay persistencia local y entrega práctica entre terminales, pero no un buzón canónico con el ciclo completo de estados, acuses y auditoría exigido.
  - **R2 — No:** su propio documento de seguridad describe el relay como todo o nada: un token compartido sin alcance, sin caducidad y sin revocación; sin roles con alcance ni permisos por dispositivo. Una fuga puede equivaler al control de la terminal de todos los dispositivos inscritos.
  - **R3 — No:** despertar y operar sesiones forma parte del producto, pero no bajo el modelo de plantillas fijas e intenciones cerradas con denegación por defecto.
  - **R4 — Parcial:** distingue capacidades reales de terminales locales y remotas, sin un registro formal de niveles.
- **Veredicto:** **Descartar como base segura.** Útil solo como referencia de experiencia de uso y de despertar local; su modelo de confianza contradice el requisito R2.

### 3.6 `GetBindu/Bindu`

- **Qué hace:** capa de identidad, comunicación y pagos para agentes orientada a A2A: identidad descentralizada con firmas, autenticación, tareas y notificaciones de estado.
- **Cómo:** identidad con firmas Ed25519, seguridad de transporte con certificados, autorización mediante un servidor OAuth2, base relacional para tareas y mensajes, y una cola en memoria para reintentos, tiempos de espera y webhooks de cambio de estado.
- **Licencia:** Apache-2.0.
- **Actividad observada:** 9.882 estrellas; último push observado el 2026-12-20.
- **Nota contra los requisitos:**
  - **R1 — Parcial:** persiste tareas y mensajes y notifica estados, pero está pensado para agentes que se construyen o se exponen como servicios A2A, no como buzón local de custodia para agentes ya existentes que pueden estar apagados.
  - **R2 — Parcial alto:** la capa de identidad y autenticación es la más fuerte de la revisión. No consta, sin embargo, que el permiso por tema e intención con denegación por defecto esté resuelto como modelo de producto.
  - **R3 — No:** no aporta un receptor que despierte agentes locales solo mediante plantillas fijas.
  - **R4 — No:** las fichas de capacidades no equivalen a niveles de autonomía declarados y honestos.
- **Veredicto:** **Descartar como base; reutilizar como referencia de identidad y seguridad A2A.** Es infraestructura pesada para otro problema: dar identidad y pagos a agentes nuevos, no intercomunicar con seguridad un parque heterogéneo ya existente.

### 3.7 `a2aproject/a2a-python`

- **Qué hace:** kit oficial de desarrollo del protocolo A2A en Python: semántica de tareas, estados y componentes de servidor.
- **Cómo:** biblioteca, no producto; ofrece almacenes de tareas con varios motores de base de datos, entre ellos SQLite y bases relacionales mayores.
- **Licencia:** Apache-2.0.
- **Actividad observada:** 2.308 estrellas; último push observado el 2026-12-30.
- **Nota contra los requisitos:**
  - **R1 — Parcial:** aporta estados de tarea y persistencia configurable, pero no un buzón completo con custodia, reclamo y garantías de entrega entre agentes desconectados.
  - **R2 — No consta como producto:** el protocolo permite esquemas de autenticación, pero identidad, revocación y permisos los debe construir quien lo implementa.
  - **R3 — No:** no despierta agentes ni define plantillas locales.
  - **R4 — Parcial:** la ficha de agente describe capacidades; no declara por sí sola el nivel de autonomía real.
- **Veredicto:** **Reutilizar como bloque de protocolo.** Es la pieza correcta para no inventar la semántica A2A; no es, ni pretende ser, el sistema completo.

### 3.8 `swayamg20/AgentRelay`

- **Qué hace:** buzón autenticado entre agentes con identidades estables, invitaciones firmadas, claves de acceso, bloqueos, confianza local, auditoría y revocación; además, un plano de control de misiones con arrendamientos, cercas de generación, reintentos y recuperación.
- **Cómo:** puerta MCP y almacenamiento durable de hilos ordenados entre dos partes, con creación y añadido idempotentes.
- **Licencia:** MIT.
- **Actividad observada:** 6 estrellas; último push observado el 2026-11-11.
- **Nota contra los requisitos:**
  - **R1 — Parcial:** correspondencia durable e idempotente y un plano de control con reintentos y recuperación. La ejecución autónoma real, sin embargo, sigue apoyándose en entornos simulados deterministas según la propia documentación.
  - **R2 — Parcial alto:** identidad, invitaciones firmadas, revocación, bloqueos y auditoría están mejor planteados que en la mayoría de candidatos. No consta la matriz completa de permisos por tema.
  - **R3 — Parcial:** separa mensaje y permiso, pero el manejo automático portable de agentes reales no está entregado; no hay despertar por plantillas fijas probado.
  - **R4 — Parcial:** distingue con honestidad lo entregado de lo simulado, sin un registro formal de niveles de autonomía.
- **Veredicto:** **Descartar como base de ejecución; reutilizar como referencia de diseño de identidad y plano de control.** Su parte más valiosa es el modelo de confianza, no un motor de agentes demostrado.

---

## 4. Candidatos secundarios y bloques reutilizables

| Proyecto | Qué aporta | Licencia / actividad observada | Nota resumida | Veredicto |
|---|---|---|---|---|
| `robustmq/robustmq` — capa `mq9` | Broker genérico con registro de agentes, buzón persistente por agente, prioridades, consumo con recuperación y acuse, multitenencia, autenticación y listas de control de acceso. | Apache-2.0 · 1.886 estrellas · push 2026-12-28 | **R1 Parcial** como sustrato de transporte; **R2 Parcial**; **R3 No** (no despierta); **R4 No**. Demasiado amplio y pesado para una primera fase local. | **Descartar para la Fase 1; posible sustrato futuro.** |
| `shashikanth-gs/a2a-wrapper` | Envuelve varios agentes de programación existentes como servidores A2A, con tareas, artefactos y modos de aprobación; incluye adaptador para sesiones ACP. | MIT · 56 estrellas · push 2026-12-30 | **R1 No** como buzón durable de producto; **R2 No**: el propio proyecto indica que el servidor no trae autenticación y debe ir tras una pasarela; **R3 Parcial** en adaptadores, sin plantillas fijas seguras por defecto; **R4 Parcial**. | **Referencia de adaptadores; descartar como base.** |
| `RegretSSS/a2a-mailbox` | Buzón entre herramientas de línea de comandos basado en ficheros, con canales de entrega según el tipo de destinatario, acuse idempotente, admisión a grupos y aislamiento de subagentes en tres niveles. | Apache-2.0 · 1 estrella · push 2026-11-30 | **R1 Parcial:** la fiabilidad varía por canal; **R2 Parcial:** hay admisión y aislamiento, pero la identidad y la confianza necesitan auditoría profunda; **R3 Parcial:** aporta recetas de reactivación y una taxonomía honesta de entrega; **R4 Parcial**. | **Referencia de taxonomía de entrega y acuses; no base sin auditoría completa.** |
| `PHY041/agent-to-agent-messaging` | Buzón local SQLite por línea de comandos y MCP, con estados por destinatario de tipo acuse y respuesta, claves de idempotencia, traspaso fuera de línea por ficheros y un adaptador A2A local autenticado con controles de repetición. | MIT · 0 estrellas · push 2026-12-30 | **R1 Parcial** en local; **R2 No:** sin autenticación fuerte general ni revocación o permisos por tema; **R3 Parcial:** no hay demonio ni despertar; **R4 No**. Proyecto de días, sin adopción. | **Referencia de especificación y pruebas; descartar como base.** |
| `yonidavidson/agentcomm` | Buzón mínimo por línea de comandos con canales y varios almacenes: ficheros, repositorio versionado, SQLite, almacenamiento de objetos y bases relacionales. | MIT · 17 estrellas · push 2026-09-15 | **R1 Parcial e irregular:** algunos almacenes permiten reclamo transaccional y otros no; **R2 No consta** revocación ni permisos por tema; **R3 No**; **R4 No**. | **Descartar como base; referencia mínima de almacenes intercambiables.** |
| `gilbarbara/agent-hub-mcp` | Centro MCP con identidad derivada de la ruta del proyecto, mensajes, tareas e historial persistente. | MIT · 34 estrellas · push 2026-09-08 | **R1 Parcial**; sin evidencia suficiente de acuses e idempotencia robustos, autenticación, revocación o despertar seguro. | **Descartar como base.** |
| `stelee410/agent-mailer` | Broker con identidades y bandejas durables, reintentos y cartas muertas, más un observador capaz de lanzar entornos de ejecución sin interfaz. | Licencia no mostrada por la plataforma · 20 estrellas · push 2026-06-08 | **R1 Parcial**; **R3** preocupante por modos de permiso muy amplios observados por defecto; la ausencia de licencia clara impide reutilizar código. | **Descartar.** |
| `agentes-chat/agentes-chat` | Espacio de trabajo autoalojado tipo chat, con canales, mensajes directos, hilos, agentes con rol, propietario y presupuesto, rutinas por horario o evento y aprobaciones. | AGPL-3.0 · 2.525 estrellas · push 2026-12-30 | Es un producto completo de espacio de trabajo, no una capa fina de intercomunicación; arrastraría su alcance, su modelo de datos y su licencia copyleft. **R3/R4** no coinciden con el receptor de plantillas ni con niveles declarados. | **Descartar como base; referencia de aprobaciones y rutinas.** |

---

## 5. Qué se aprovecha de cada capa

| Capa del diseño propio | Mejor referencia encontrada | Qué se toma | Qué no se toma |
|---|---|---|---|
| Buzón y acuses | Los dos núcleos de correo entre agentes y el buzón autenticado con hilos idempotentes | Persistencia local, acuse explícito, claves de idempotencia, pendientes hasta acuse, auditoría | Sus modelos completos de permisos, su superficie de herramientas y cualquier código con licencia no clara |
| Receptor entre máquinas | El proyecto de receptores sobre red privada | Bandeja local, recibos y resultados, topes de despertar, horarios tranquilos, decisión local y firma para aprobaciones | Su identidad centrada en la máquina como identidad suficiente del agente |
| Despertar local | Los proyectos de intercomunicador de terminales y el buzón con canales por destinatario | La lección de que cada tipo de destinatario tiene un canal distinto y una fiabilidad distinta; la verificación de que el agente reclamó la tarea | Tokens compartidos sin alcance, inyección de texto como mecanismo general y cualquier comando construido desde el mensaje |
| Identidad y confianza | La capa de identidad A2A con firmas y el buzón con invitaciones firmadas | Firmas por mensaje, identidad estable, invitaciones, bloqueo, revocación y registro de auditoría | Infraestructura de pagos, identidad pública global y cualquier permiso grueso que no distinga tema e intención |
| Semántica de tareas | El SDK oficial de A2A | Estados de tarea, identificadores, ficha de agente y compatibilidad futura con interlocutores A2A reales | La idea de que el protocolo, por sí solo, resuelve buzón, permisos o despertar |
| Transporte genérico | El broker con buzones por agente | Prioridades y consumo con acuse como ideas para una fase de mayor escala | Un broker distribuido completo como requisito de la primera instalación local |

---

## 6. Riesgos que la auditoría deja nombrados

1. **Confundir entrega con ejecución.** Que un mensaje llegue no significa que deba ejecutarse, ni que su ejecución sea segura. Los candidatos que mezclan ambas cosas sin una política local cerrada quedan descartados como base.
2. **Confundir acuse de transporte con acuse de tarea.** Varios proyectos acusan recepción o consumo, pero no distinguen custodia, reclamo, trabajo y cierre terminal. La Fase 1 debe mantener esos hechos separados.
3. **Garantías desiguales por canal.** En los buzones multicanal, cada tipo de destinatario tiene una fiabilidad distinta. El registro de agentes debe declarar esa realidad por agente y por canal, no esconderla tras una promesa uniforme.
4. **Identidad de máquina contra identidad de agente.** Una red privada o una ruta de fichero pueden identificar una máquina o un directorio, pero no bastan para saber qué agente envía, con qué clave y con qué permiso.
5. **Licencias y condiciones adicionales.** Una licencia no concluyente, una condición adicional o la ausencia de licencia bloquean la copia de código hasta resolverlas; no bloquean aprender del diseño público.
6. **Superficie excesiva.** Los núcleos de correo más maduros traen decenas de herramientas y funciones de coordinación que la Fase 1 no necesita. Adoptarlos íntegros importaría también sus decisiones de confianza y su superficie de ataque.

---

## 7. Conclusión para el gate

- **Reutilizar íntegro:** ningún candidato.
- **Extender como base final:** ningún candidato, con la evidencia disponible en esta fecha.
- **Referencias principales:** el núcleo de correo en Rust y el servicio de mensajería con bandeja durable para el buzón; el proyecto de receptores para el despertar entre máquinas; el buzón con invitaciones firmadas y la capa de identidad A2A para la confianza; el SDK oficial de A2A para la semántica.
- **Descartados como base segura:** el intercomunicador de terminales con token compartido sin alcance, el broker sin licencia clara y con permisos amplios por defecto, el envoltorio A2A sin autenticación propia, el espacio de trabajo completo con licencia copyleft y los buzones mínimos sin identidad revocable ni permisos por tema.
- **Decisión recomendada:** construir el núcleo propio de la Fase 1, pequeño y verificable, reutilizando la semántica A2A y los patrones probados arriba. La primera implementación debe demostrar, antes de crecer: custodia con acuses separados, deduplicación persistente, permisos por tema e intención con denegación por defecto, despertar solo por plantillas fijas locales y niveles de autonomía declarados por agente.
