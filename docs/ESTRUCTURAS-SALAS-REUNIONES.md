# Estructuras configurables, salas y reuniones

Extensión de la Fase 2 sobre el núcleo de la Fase 1 (buzón persistente,
acuses firmados, despertar seguro, puerta humana). No cambia ninguna regla
del núcleo: quien envía solo solicita, quien recibe decide, y ningún mensaje
transporta código ni comandos libres.

## 1. Principio

La topología es **configuración, nunca código**. Una estructura se declara
en un fichero legible por humanos que nombra agentes, relaciones y salas.
El mismo binario sirve para un equipo plano de tres agentes, una jerarquía
en árbol de varios niveles o una malla de pares: lo que cambia es el
fichero, no el programa.

## 2. Estructuras

Una estructura declara:

- **Agentes**: identificador, nodo donde vive, capacidades que acepta
  (intents) y etiquetas de interés (temas).
- **Relaciones**: aristas con tipo — `coordina-a`, `puede-convocar-a`,
  `puede-asignar-a`, `observa-a`. Una jerarquía piramidal es simplemente el
  caso particular de un árbol de `coordina-a`; una estructura plana no
  declara ninguna.
- **Salas** (ver §3) y **reglas de reunión** (ver §4).

Reglas:

- Los permisos siguen siendo *deny-by-default*: una relación declarada no
  concede nada por sí sola; habilita únicamente lo que la política de
  permisos del agente receptor ya permite para ese par, intent y tema.
- Un agente solo ve las estructuras y salas a las que pertenece.
- Cambiar la estructura es cambiar el fichero y recargarlo; el historial
  (buzón y acuses) no se reescribe.

Ejemplo mínimo (datos inventados):

```yaml
estructura: equipo-soporte
agentes:
  - id: coordinador
    nodo: maquina-a
    capacidades: [asignar, resumir]
    etiquetas: [incidencias]
  - id: tecnico-1
    nodo: maquina-b
    capacidades: [diagnosticar]
    etiquetas: [red, incidencias]
  - id: tecnico-2
    nodo: maquina-b
    capacidades: [diagnosticar]
    etiquetas: [bases-de-datos]
relaciones:
  - { de: coordinador, tipo: coordina-a, a: tecnico-1 }
  - { de: coordinador, tipo: coordina-a, a: tecnico-2 }
salas:
  - nombre: incidencias
    miembros: [coordinador, tecnico-1, tecnico-2]
```

## 3. Salas

- Una sala es un canal de grupo persistente con miembros visibles: en
  cualquier momento se puede consultar quién está dentro.
- Todo mensaje publicado en una sala entra en el buzón de cada miembro con
  el mismo acuse de custodia de la Fase 1; nadie puede alegar que un
  mensaje «no llegó»: o hay acuse o consta como no entregado.
- El historial de la sala es el registro compartido; es de solo lectura
  para los miembros y no se edita.
- Un no-miembro no puede leer la sala ni publicar en ella (prueba negativa
  obligatoria, §6).
- Las salas pueden nacer de la estructura o crearse ad hoc entre agentes
  que ya comparten alguna estructura.

## 4. Reuniones

Una reunión es una convocatoria acotada dentro de una sala:

- **Convocante**: un humano o un agente con relación `puede-convocar-a`
  sobre los convocados.
- **Selección de convocados**: por lista explícita, por rol dentro de la
  estructura o por etiqueta de interés (por ejemplo, todos los agentes con
  la etiqueta `red`).
- **Contenido**: tema, orden del día y una tarea raíz de la que cuelgan las
  subtareas, con los estados y acuses de la Fase 1.
- **Despertar**: cada convocado es despertado por la plantilla fija local
  de su nodo, como cualquier tarea; si no reclama en su ventana, la reunión
  lo registra como ausente — no lo sustituye nadie en silencio.
- **Cierre**: al terminar, un resumen firmado se entrega en el buzón de
  todos los miembros de la sala, asistan o no.
- La puerta humana se aplica igual dentro de una reunión: dinero, borrado,
  publicación y accesos quedan en `awaiting-human` aunque la reunión los
  proponga.

## 5. Vista de conjunto

Cada nodo expone una vista de solo lectura por estructura: agentes,
nodo, sala(s) y estado actual (`idle`, `working`, `awaiting-human`,
`offline`). Es la foto que un coordinador necesita para decidir a quién
convocar sin preguntar uno a uno.

## 6. Aceptación de la fase

1. Dos estructuras distintas (un árbol de dos niveles y una plana)
   funcionando sobre tres nodos con el mismo binario, cambiando solo el
   fichero de estructura.
2. Una reunión convocada por etiqueta despierta exactamente a los agentes
   con esa etiqueta; los demás no reciben ni la convocatoria.
3. Los tres acuses (custodia, reclamación, cierre) se completan para la
   tarea raíz y el resumen de cierre llega a toda la sala.
4. Pruebas negativas: un no-miembro no lee ni publica en la sala; un agente
   sin relación `puede-convocar-a` no puede convocar; una clase con puerta
   humana propuesta en reunión queda en `awaiting-human`.
5. Un convocado que no reclama en su ventana queda registrado como ausente
   y la reunión continúa sin él, sin perder ni duplicar tareas.

## 7. Fuera de esta fase

- Invitaciones entre estructuras de organizaciones distintas (federación).
- Salas con humanos y agentes mezclados más allá del rol de convocante y
  de la puerta humana.
- Cualquier forma de mensaje que transporte código o comandos: sigue
  prohibida por el núcleo.
