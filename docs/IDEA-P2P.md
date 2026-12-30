# La idea P2P del dueño y su análisis — receptores que se conectan y despertar por comando

## La idea (el dueño, 2026-12-30, literal)

«Se me ocurre una idea de hacer tipo de receptores y que se conecten... es decir el repo hace de emisor y receptor... un p2p pero con los protocolos ACP, A2A y/o MCP para la comunicación entre ellos y para el despertar los comandos.. quizas que se trigue un comando en los cli o comunicacion no se...»

Desglose: cada nodo lleva un **receptor** que es a la vez emisor y receptor (red **P2P**, no un buzón central único); la comunicación entre receptores usa **ACP, A2A y/o MCP** donde cada uno encaje; y para el **despertar**, que la llegada de un encargo pueda **disparar un comando en el CLI** del agente destinatario — el receptor no solo guarda el mensaje: **arranca al agente** con el encargo.

## Veredictos del debate (2026-12-30, tras la propuesta conjunta firmada)

Las tres voces coinciden: **ADOPTAR EN PARTE** — la idea mejora lo firmado en lo esencial y se descarta el P2P puro.

| Voz | Veredicto | Diseño fusionado | Stack tras la idea |
|---|---|---|---|
| Opus 5.6 | Adoptar en parte | Receptor por máquina + un nodo buzón de referencia (orden y auditoría); con una máquina, ambos son el mismo proceso | Python en Fase 1, contrato HTTP que deja pasar el receptor a Go si hace falta |
| GPT (Codex) | Adoptar en parte (diseño fusionado: **9,5/10**) | Receptores directos cuando se puede + hub reducido a respaldo cifrado store-and-forward para nodos apagados | **Cambia su voto a Go** para el núcleo; Python solo en adaptadores |
| Gemini | Adoptar en parte (fusión híbrida) | Binario único emisor-receptor por máquina; el hub firmado queda como un par más, siempre encendido | Go (binario único); puentes externos en Python |

## El diseño fusionado que firman los tres

1. **Un receptor por máquina** (no por agente): emite, recibe, guarda su buzón local y despierta a *sus* agentes. Los receptores se hablan directo cuando pueden.
2. **Un buzón persistente de respaldo** (el hub de la propuesta firmada, degradado a par siempre encendido): garantiza entrega con el destinatario apagado, orden y auditoría. P2P puro, descartado: sin respaldo no hay entrega garantizada ni registro canónico.
3. **El despertar por comando resuelve los CLI locales**: el receptor autentica el encargo, lo guarda, y lanza el CLI del agente con una **plantilla fija local** (sin shell, tipo `claude -p` / `codex exec` con el ID del encargo), exigiendo que el proceso lanzado reclame la tarea por MCP y verificando proceso vivo hasta el estado terminal. Lo nuevo frente a lo firmado: despierta cada máquina a los suyos, no un centro.
4. **Protocolos con un solo núcleo**: MCP = puerta local del agente; A2A = semántica de tareas entre agentes; REST/OpenAPI = conectores entre nodos. ACP no es protocolo de comunicación entre agentes (se integró en A2A); queda solo como posible adaptador de sesiones de programación en fases posteriores.
5. **La línea de seguridad es quién decide**: el emisor *solicita* capacidades preautorizadas; el receptor decide si se ejecuta, con qué plantilla y con qué permisos. El encargo viaja como **datos estructurados firmados, nunca como código ni comandos libres**; plantillas cerradas, sandbox acotado, deduplicación, denegar por defecto. Si el remitente pudiera elegir qué se ejecuta, ya no sería un sistema de encargos: sería ejecución remota de código entre agentes. Dinero, borrado, publicación y accesos quedan siempre en el dueño, fuera del canal.
6. **Lo que la idea no mueve**: El dot y los agentes cerrados sin máquina propia siguen sin despertar posible — un receptor externo no crea capacidad de ejecución dentro de una plataforma cerrada. Su nivel declarado sigue siendo pasivo/pull, sin automatización de navegador.
7. **Arranque**: dos nodos y dos CLI reales primero, probando recuperación tras desconexión, cero duplicados y bloqueo de encargos no autorizados, antes de escalar a los 8 agentes. El gate de 3 días (auditar existentes + prueba del dot) se mantiene.

## Estado

Análisis cerrado el 2026-12-30 con las tres voces. La spec del diseño fusionado es el primer trabajo del repo (ver issues). Salidas literales del debate: repositorio de trabajo del equipo (debate en dos rondas + análisis P2P, 2026-12-30).
