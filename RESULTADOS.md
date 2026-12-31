# RESULTADOS — Fase 1, primer tramo (despliegue mínimo de la SPEC)

**Fecha:** 2026-12-30 · **Alcance:** el tramo pedido del despliegue mínimo de `docs/SPEC.md` §8.1–8.2, con el núcleo propio fino que recomienda `docs/AUDITORIA-EXISTENTES.md` (sin reutilizar bases).
**Privacidad:** todos los agentes, datos, claves y encargos de las pruebas son **inventados** (`ana`, `beto`, `caro`, `dario`; nodos `nodo-a`/`nodo-b` en localhost). Nada real.

## Qué se ha construido

Un único binario Go por nodo (`cmd/agentnode`, ~2.100 líneas de Go en total) que es emisor+receptor, más un agente de ejemplo inventado (`cmd/fakeagent`) que hace de CLI despertable y de emisor en las pruebas.

| Pieza de la SPEC | Implementación en este tramo |
|---|---|
| Buzón SQLite (§1.2, §2) | `internal/store`: sobres con estado, **los tres acuses persistentes** (custodia, reclamo, cierre) firmados por el nodo emisor del acuse, registro de eventos de auditoría, bandeja de salida persistente y reclamos con reserva (lease) |
| Sobre y firma (§2.1, §2.5) | `internal/envelope`: sobre completo con `topic` e `idempotency_key`, firma **Ed25519** sobre la forma canónica (incluye el hash del payload), verificada al recibir antes de confiar en ningún campo |
| Deduplicación (§2.4) | Unicidad persistente de `(from, idempotency_key)` en cada nodo; un duplicado devuelve el acuse de custodia original y no crea encargo ni lanzamiento |
| Puerta REST entre nodos (§4) | `POST /v1/envelopes` (entrega con acuse de custodia síncrono), `POST /v1/acks` (sincronización de acuses reclamo/cierre hacia el nodo origen, con verificación de la firma del nodo emisor), `POST /v1/local/send`, `GET /v1/tasks/{id}`, `GET /v1/agents/{id}/inbox`, `/healthz`. Contrato JSON versionado `/v1` |
| Puerta MCP local (§4) | `POST /mcp`: subconjunto JSON-RPC de MCP (initialize, tools/list, tools/call) con 4 herramientas — `inbox_list`, `task_claim`, `task_renew`, `task_close` — y firma de acción del agente (Ed25519 sobre acción+task_id) obligatoria en las mutaciones |
| Despertar (§3) | Plantilla fija local **sin shell** (`exec` directo; programa y argumentos solo de la configuración local), un tipo de CLI (el agente de ejemplo; comando inventado en la configuración), entrega del encargo por identificador vía entorno y directorio de tarea aislado, **reclamo obligatorio por MCP** dentro de la ventana de arranque y verificación de proceso vivo; si no reclama, el proceso se mata, **el encargo vuelve a cola y queda registrado** (`wake_failed_no_claim`); al agotar los intentos configurados cierra `failed` con acuse de cierre motivado |
| Permisos (§5.2) | Denegar por defecto por pareja (from, to, intent, topic), con **`enqueue` y `wake` separados**: encolar sin despertar deja el encargo en `queued` para siempre hasta recogida manual |
| Puerta humana (§5.5) | Los intents de clase `human` del catálogo quedan en `awaiting-human` al llegar: nunca se despiertan y **ningún agente puede reclamarlos ni cerrarlos** (comprobado en S7) |
| Clasificación (§5.4) | Un sobre `solo-local` no se enruta a un nodo remoto (lo rechaza el origen) y se rechaza si llega desde un nodo remoto |
| Slots y reservas (§3.2–3.3) | Límite de slots por agente al reclamar; reserva con caducidad, renovación por MCP y política al caducar (reencolar si el intent es `retry_safe`, `failed` si no) |
| Sin conexión (§1.3) | Bandeja de salida persistente con reintentos de espera creciente; la deduplicación hace seguro reenviar |

## Pruebas — batería corrida de verdad

Conductor: `tests/run_battery.py` (levanta 2 nodos reales en 2 puertos, 4 agentes inventados, 2 plantillas — una que reclama y una que nunca reclama — y ejecuta los escenarios contra la SPEC §8.2 aplicable a este tramo). Salida literal completa: `logs/battery-raw.log`. Logs de nodo: `logs/node-a.log`, `logs/node-b.log`, `logs/node-b2.log`. Logs de los procesos lanzados: `logs/tasklogs/`. Las bases SQLite y configuraciones generadas quedan en `tests/run/`.

Salida literal de la corrida final (2026-12-30, contra el código tal como queda entregado):

```
[PASS] S1 recorrido completo con tres acuses y respuesta
       B=completed A=completed acuses_B=['claim', 'close', 'custody'] lanzamientos=1 respuestas_en_A=1
[PASS] S2 duplicado deliberado: un solo encargo y un solo lanzamiento
       respuestas=[(200, True), (200, True)] filas_en_B=1 lanzamientos=1
[PASS] S3 desconexión y reentrega sin pérdida ni duplicado
       ausente_con_B_apagado=True estado_en_A=submitted B=completed A=completed filas=1 lanzamientos=1
[PASS] S4 proceso sin reclamo: vuelve a cola, queda registrado, y al agotar intentos cierra failed
       evento=[('wake_failed_no_claim', 'attempt 1: process did not claim within 4s; task returned to queue')] B=failed intentos=2 A=failed acuses_reclamo=0
[PASS] S5 negativos de seguridad: sin permiso / sin wake / solo-local remoto
       (a) B=rejected (b) B=queued lanzamientos=0 (c) origen: HTTP 403 {"result":"classification violation: solo-local to remote node","task_id":"eba0201e-fc4d-46b5-b34d-b0e10596f63a"}
[PASS] S6 firma inválida rechazada y registrada
       HTTP=401 tarea_creada=False eventos=[('rejected', 'invalid signature')]
[PASS] S7 puerta humana: awaiting-human, sin lanzamiento, ningún agente lo mueve
       B=awaiting-human lanzamientos=0 claim=task_claim -> ERROR: task is at the human gate; no agent may move it close=task_close -> ERROR: task is at the human gate; no agent may move it

RESUMEN: 7/7 escenarios en PASS
```

Trazas de auditoría literales del encargo de S1 (task `ccfc7285-f9c5-4815-8d37-d242829f412b`), lado receptor:

```
2026-12-30T15:33:15.615355663Z | ana | custody | persisted as queued
2026-12-30T15:33:15.907756612Z | waker | launched | pid=33130 program=.../bin/fakeagent
2026-12-30T15:33:15.914569622Z | beto | claimed | lease until 2026-12-30T15:33:23Z
2026-12-30T15:33:16.216668287Z | beto | closed | completed result=trabajo inventado completado para la tarea ccfc7285-...
2026-12-30T15:33:16.875364837Z | ana | duplicate_ignored | original task ccfc7285-...
2026-12-30T15:33:16.876122664Z | ana | duplicate_ignored | original task ccfc7285-...
```

y el registro del proceso lanzado (`logs/tasklogs/ccfc7285-....log`):

```
claim: claimed
renew: renewed
close: closed
reply send: HTTP 202 {"result":"queued in outbox for node nodo-a","task_id":"5b700e28-4a22-4540-8ac9-183d73943d21"}
```

Correspondencia con la batería de la SPEC §8.2: S2 = §8.2.4 (duplicado deliberado), S3 = §8.2.2 (desconexión y vuelta), S5+S6 = §8.2.5 (prueba negativa de seguridad: sin permiso, wake sin wake, solo-local, firma inválida — todos bloqueados y registrados), S7 = §8.2.6 (puerta humana). S1 ejercita el primer recorrido obligatorio de §8.1 y S4 el despertar fallido de §3.2.4.

## Qué NO cubre este tramo (siguiente tramo)

- **§8.2.1** (semana real de uso con ≥90 % a estado terminal): es una prueba de duración, no ejecutable en este tramo; el despliegue queda listo para correrla.
- **§8.2.3** (matar el proceso a mitad de `working`): el mecanismo está implementado (reserva caducada → reencolar o `failed` según `retry_safe`) pero la batería de este tramo cubre el caso hermano pedido (proceso que nunca reclama, S4); queda añadir el escenario de muerte a mitad de tarea. **Cubierto en la Fase 2 mínima: escenario S11 (ver la sección al final de este documento).**
- El agente N1 pasivo de §8.1 está declarado en el registro de las pruebas (`dario`, usado en S5b) pero no hay aún un recorrido de recogida manual completo.
- Pasarela A2A (solo se usa su semántica de estados, como manda la SPEC), esquema OpenAPI publicado como fichero, instalación como servicio (systemd/launchd), sandbox por plantilla (directorio acotado sí; límites de red/recursos no), freno de cadenas y revocación de identidades con propagación: fuera del alcance de este tramo, en la SPEC para los siguientes.
- La puerta MCP es un subconjunto mínimo hecho a mano (initialize/tools), no el SDK oficial; cumple el contrato de reclamo pero no aspira a conformidad MCP completa.

## Cómo reproducir

```sh
export PATH=<go>/bin:$PATH   # Go 1.24 (en esta máquina: ~/workspace/tools/go)
cd agentbotintercomm-build
go build -o bin/agentnode ./cmd/agentnode
go build -o bin/fakeagent ./cmd/fakeagent
python3 tests/run_battery.py   # genera claves/configs inventados en tests/run/
python3 tests/run_real.py codex  # prueba de uso real con un CLI instalado
```

---

# Fase 2 mínima — estructuras configurables, salas y reuniones (2026-12-31)

Alcance: el mínimo suficiente de `docs/ESTRUCTURAS-SALAS-REUNIONES.md`
sobre el núcleo de la Fase 1, sin tocar ninguna regla del núcleo (quien
envía solo solicita, quien recibe decide, ningún mensaje transporta
código). Todos los agentes, datos y encargos siguen siendo inventados
(`ana`, `beto`, `caro`, `dario`, `elias`).

## Qué se ha construido

| Pieza | Implementación |
|---|---|
| Fichero de estructura | `internal/core/structure.go`: JSON con la librería estándar — agentes (id, nodo, capacidades, etiquetas de interés), salas (nombre + miembros), relaciones (`coordina-a`, `puede-convocar-a`) y dueños de nodo. Es **dato**: la topología (plana, árbol, malla) cambia sin tocar el programa. El nodo lo carga con `structure_file` en su config |
| Salas (§3) | Publicar = fan-out del cliente: un sobre firmado por miembro, cada uno con el nombre de la sala en el sobre (`room`), entregado por la puerta normal — cada copia tiene su acuse de custodia y pasa por despertar/reclamo/cierre como cualquier tarea. El nodo **exige** en origen y en destino que emisor y destinatario sean miembros; si no, rechaza (403), guarda la fila como `rejected` y lo registra. El historial de la sala (`GET /v1/rooms/{nombre}`, lectura firmada, solo miembros) se reconstruye de las tareas del buzón local: **sin tablas nuevas**. La copia del propio publicante es su registro en la sala y queda `queued` si no tiene plantilla |
| Reuniones (§4) | Una reunión es un `meeting_id` compartido por las tareas de los convocados, seleccionados por lista explícita o por **etiqueta de interés**. El nodo exige por sobre la relación `puede-convocar-a` o que el convocante sea el dueño de su nodo. Cada convocado pasa por el despertar y el reclamo normales. El resultado (`GET /v1/meetings/{id}`, lectura firmada, solo participantes) se calcula del buzón y sus eventos: quien no reclamó en su ventana queda **`absent`** — registrado, nunca sustituido en silencio |
| Vista de conjunto (§5) | `GET /v1/structure`: agentes de la estructura con nodo, capacidades, etiquetas y estado (`working`/`awaiting-human` desde el buzón; `idle` si su nodo responde; `offline` si no responde), más salas, relaciones y dueños. Solo lectura |
| Muerte a mitad de `working` (SPEC §8.2.3) | Cubierta por S11. Al caducar la reserva, el watchdog ahora también limpia el registro de lanzamiento del proceso presunto muerto, para que el re-despertar no lo confunda con un proceso que nunca reclamó |

El sobre gana dos campos opcionales firmados (`room`, `meeting_id`); los
sobres que no los usan no cambian de comportamiento.

## Batería extendida — corrida final sobre el código entregado

`tests/run_battery.py` crece a 11 escenarios (los 7 de la Fase 1 intactos
más S8–S11). Salida literal completa: `logs/battery-raw.log`.

```
[PASS] S1 recorrido completo con tres acuses y respuesta
       B=completed A=completed acuses_B=['claim', 'close', 'custody'] lanzamientos=1 respuestas_en_A=1
[PASS] S2 duplicado deliberado: un solo encargo y un solo lanzamiento
       respuestas=[(200, True), (200, True)] filas_en_B=1 lanzamientos=1
[PASS] S3 desconexión y reentrega sin pérdida ni duplicado
       ausente_con_B_apagado=True estado_en_A=submitted B=completed A=completed filas=1 lanzamientos=1
[PASS] S4 proceso sin reclamo: vuelve a cola, queda registrado, y al agotar intentos cierra failed
       evento=[('wake_failed_no_claim', 'attempt 1: process did not claim within 4s; task returned to queue')] B=failed intentos=2 A=failed acuses_reclamo=0
[PASS] S5 negativos de seguridad: sin permiso / sin wake / solo-local remoto
       (a) B=rejected (b) B=queued lanzamientos=0 (c) origen: HTTP 403 {"result":"classification violation: solo-local to remote node","task_id":"557f4396-539f-4e4c-925c-8313ddb62f18"}
[PASS] S6 firma inválida rechazada y registrada
       HTTP=401 tarea_creada=False eventos=[('rejected', 'invalid signature')]
[PASS] S7 puerta humana: awaiting-human, sin lanzamiento, ningún agente lo mueve
       B=awaiting-human lanzamientos=0 claim=task_claim -> ERROR: task is at the human gate; no agent may move it close=task_close -> ERROR: task is at the human gate; no agent may move it
[PASS] S8 sala: el mensaje llega a los 3 buzones con acuse de custodia (+ vista de conjunto)
       miembros=['ana', 'beto', 'caro'] custodia={'ana': True, 'beto': True, 'caro': True} beto=completed caro=completed ana=queued historial_A=3 historial_B=2 roster=['ana', 'beto', 'caro', 'dario', 'elias']
[PASS] S9 reunión por etiqueta: solo los de la etiqueta, ausente registrado
       convocados=['beto', 'caro'] dario_tareas_reunion=0 beto=completed caro=failed asistencia={'beto': 'attended', 'caro': 'absent'}
[PASS] S10 no-miembro: no puede publicar ni leer la sala (rechazado y registrado)
       publicar: HTTP 403 {"result":"structure violation: sender dario is not a member of room avisos","task_id":"6a08e48b-3e85-4dba-932d-e4b602c40aff"} fila=[('rejected',)] eventos_rechazo=1 leer: HTTP 403 {"error":"agent is not a member of room avisos"} denegaciones_lectura=1
[PASS] S11 muerto a mitad de working: reserva caduca, reencola, otro proceso cierra una sola vez
       pid_muerto=10693 B=completed A=completed reencolados=1 lanzamientos=2 acuses_cierre=1

RESUMEN: 11/11 escenarios en PASS
```

## Prueba de uso real en esta máquina (2026-12-31)

Dos nodos locales (`tests/run_real.py`); la plantilla fija del nodo B
lanza `tests/realcli_adapter.py`, que reclama la tarea por la puerta MCP
y ejecuta un **CLI real instalado** con el payload como prompt; el CLI
responde y el adaptador cierra con su respuesta. Tarea inventada e inocua:
«Calcula 17 + 25 y responde solo con el numero».

```
send: HTTP 202 {"result":"queued in outbox for node nodo-b","task_id":"3e736693-e259-47d1-a9a9-fcacf96e915b"}
B=completed A=completed acuses_B=['claim', 'close', 'custody']
acuse de cierre: state=completed result='el CLI real (codex) respondio: 42'
2026-12-31T00:31:25.818109569Z | emisor | custody | persisted as queued
2026-12-31T00:31:26.102998719Z | waker | launched | pid=9945 program=/usr/bin/python3
2026-12-31T00:31:26.139322116Z | cli | claimed | lease until 2026-12-31T00:36:26Z
2026-12-31T00:31:34.221176003Z | cli | closed | completed result=el CLI real (codex) respondio: 42
[PASS] uso real: nodo despierta al CLI real codex, ida y vuelta con tres acuses
```

Salida literal (incluye la salida cruda del CLI; solo se redactan antes de
publicar la línea de modelo y el id de sesión del propio CLI):
`logs/real-cli.log`.
El adaptador es el patrón de borde previsto en la SPEC: el CLI hace el
trabajo; el adaptador habla el protocolo (reclamo/cierre firmados).

## Qué sigue fuera (sin cambios respecto a la Fase 1)

- La semana real de uso de la SPEC §8.2.1 (prueba de duración): el
  despliegue queda listo para correrla.
- Federación entre estructuras de organizaciones distintas, salas con
  humanos más allá del convocante y la puerta humana, pasarela A2A,
  OpenAPI como fichero, instalación como servicio, sandbox de red/recursos
  por plantilla, freno de cadenas y revocación propagada: fuera de esta
  fase mínima, en la SPEC para los siguientes tramos.
- El recorrido completo de recogida manual del agente N1 pasivo.
