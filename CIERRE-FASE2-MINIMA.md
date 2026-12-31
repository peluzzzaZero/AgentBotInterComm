# CIERRE — Fase 2 mínima (estructuras, salas, reuniones)

**Fecha:** 2026-12-31 · **Estado:** terminado y probado. Todo lo descrito
funciona sobre el núcleo de la Fase 1 sin cambiar ninguna de sus reglas.
Ejemplos y pruebas: siempre inventados.

## Qué quedó funcionando

1. **Fichero de estructura** (JSON, `internal/core/structure.go`): declara
   agentes (id, nodo, capacidades, etiquetas de interés), salas (nombre y
   miembros) y relaciones (`coordina-a`, `puede-convocar-a`), más el dueño
   de cada nodo. Es dato, no código: la misma build sirve una estructura
   plana, un árbol o una malla cambiando solo el fichero. El nodo lo carga
   con el campo `structure_file` de su configuración. Sin fichero, el nodo
   se comporta exactamente como en la Fase 1 y las salas/reuniones no
   existen (falla cerrado).
2. **Salas**: publicar es un fan-out de sobres firmados, uno por miembro,
   cada uno con su acuse de custodia y el ciclo normal de
   despertar/reclamo/cierre. El nodo comprueba la pertenencia en origen y
   en destino: un no-miembro no puede publicar (403, fila `rejected`,
   evento registrado) ni leer el historial (403, denegación registrada).
   El historial (`GET /v1/rooms/{nombre}`, lectura firmada) se reconstruye
   de las tareas del buzón local — sin tablas nuevas.
3. **Reuniones**: un `meeting_id` compartido por las tareas de los
   convocados, elegidos por lista explícita o por etiqueta de interés.
   Convocar exige la relación `puede-convocar-a` sobre cada convocado o
   ser el dueño del nodo propio. El resultado (`GET /v1/meetings/{id}`,
   solo participantes) marca `attended` / `absent`: quien no reclamó en su
   ventana queda registrado como ausente, nunca sustituido en silencio.
4. **Vista de conjunto** (`GET /v1/structure`, solo lectura): cada agente
   con su nodo, capacidades, etiquetas y estado
   (`idle` / `working` / `awaiting-human` / `offline`).
5. **Muerte a mitad de `working`** (SPEC §8.2.3, pendiente de la Fase 1):
   la reserva caduca, la tarea vuelve a la cola y otro proceso la reclama
   y la cierra **una sola vez** (un único acuse de cierre). Incluye una
   corrección del watchdog: al caducar una reserva se limpia el registro
   de lanzamiento del proceso presunto muerto.

El sobre gana dos campos opcionales firmados: `room` y `meeting_id`.

## Resultados

- **Batería completa S1–S11: 11/11 PASS** sobre el código final
  (`tests/run_battery.py`; salida literal en `logs/battery-raw.log` y
  detalle en `RESULTADOS.md`). S8 = sala con acuses + vista de conjunto;
  S9 = reunión por etiqueta con ausente registrado; S10 = negativa de
  no-miembro; S11 = muerte a mitad de `working`.
- **Prueba de uso real**: dos nodos locales; el nodo B despierta un CLI
  real instalado (Codex) vía `tests/realcli_adapter.py`; el CLI responde
  la tarea inventada («17 + 25» → «42») y la ida y vuelta cierra con los
  tres acuses (`logs/real-cli.log`). Reproducible con
  `python3 tests/run_real.py codex` (o `agy`).

## Cómo se arranca un nodo con una estructura de ejemplo

Estructura (`estructura.json`, datos inventados):

```json
{
  "agents": [
    {"id": "coordina", "node": "nodo-a", "capabilities": ["coordinar"], "tags": ["coordinacion"]},
    {"id": "campo-1", "node": "nodo-b", "capabilities": ["diagnosticar"], "tags": ["red"]},
    {"id": "campo-2", "node": "nodo-b", "capabilities": ["diagnosticar"], "tags": ["red", "datos"]}
  ],
  "rooms": [
    {"name": "avisos", "members": ["coordina", "campo-1", "campo-2"]}
  ],
  "relations": [
    {"from": "coordina", "type": "coordina-a", "to": "campo-1"},
    {"from": "coordina", "type": "puede-convocar-a", "to": "campo-1"},
    {"from": "coordina", "type": "puede-convocar-a", "to": "campo-2"}
  ],
  "owners": {"nodo-a": "coordina", "nodo-b": "campo-1"}
}
```

Config del nodo: la de la Fase 1 más una línea —
`"structure_file": "estructura.json"`. Arranque, como siempre:

```sh
go build -o bin/agentnode ./cmd/agentnode
go build -o bin/fakeagent ./cmd/fakeagent
./bin/agentnode --config nodo-a.json
```

Publicar en la sala y convocar una reunión (con el agente de ejemplo):

```sh
./bin/fakeagent room-send --node http://127.0.0.1:18081 --key coordina.key \
  --agent coordina --room avisos --intent aviso --idem pub-001 \
  --payload "aviso inventado" --structure estructura.json
./bin/fakeagent meeting --node http://127.0.0.1:18081 --key coordina.key \
  --agent coordina --intent diagnosticar --idem reu-001 --tag red \
  --payload "reunion inventada" --structure estructura.json
./bin/fakeagent meeting-status --node http://127.0.0.1:18081 --key coordina.key \
  --agent coordina --meeting <meeting_id>
curl http://127.0.0.1:18081/v1/structure
```

(La batería genera esta misma forma de ficheros, con claves inventadas,
en `tests/run/`.)

## Qué queda fuera de esta fase mínima

- La semana real de uso de la SPEC §8.2.1 (prueba de duración; el
  despliegue queda listo para correrla).
- Federación entre estructuras de organizaciones distintas.
- Salas con humanos mezclados más allá del convocante y la puerta humana.
- Pasarela A2A completa, OpenAPI publicado como fichero, instalación como
  servicio, sandbox de red/recursos por plantilla, freno de cadenas,
  revocación de identidades con propagación.
- El recorrido completo de recogida manual del agente N1 pasivo.
- La puerta MCP sigue siendo el subconjunto mínimo hecho a mano de la
  Fase 1.
