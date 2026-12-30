# Arquitectura: receptores entre máquinas con buzón de respaldo

## El problema que resuelve esta pieza

Un agente solo puede recibir trabajo cuando alguien o algo lo despierta. Los agentes que viven en interfaces cerradas dependen de que una persona abra su chat; los agentes que corren como procesos locales (CLI, demonios, servicios) sí pueden ser despertados por software, si existe un receptor en su máquina que escuche y actúe.

## Diseño híbrido

Cada máquina lleva **un receptor**: un único programa residente que es emisor y receptor a la vez.

- **Entrega directa.** Si el nodo destino está alcanzable, el receptor le entrega el encargo en el momento y recoge sus acuses.
- **Buzón persistente de respaldo.** Si el destino no responde, el encargo queda en un buzón con almacenamiento persistente (store-and-forward): orden por conversación y auditoría canónica. Nada se pierde por una desconexión; nada se duplica al reentregar, gracias a la deduplicación por (emisor, clave de idempotencia).
- **Despertar local.** El receptor despierta al agente destino con una **plantilla local fija, sin shell**: el proceso lanzado recibe solo el identificador del encargo y debe reclamarlo por la puerta local (MCP) para obtener su contenido. Si no reclama dentro del plazo, el encargo vuelve a la cola y el hecho queda registrado; si el proceso muere, su reserva caduca y otro intento puede tomarlo.

Un diseño puramente entre pares (P2P sin buzón) se descartó: con el destino apagado no hay entrega garantizada ni auditoría. El buzón no es el camino principal, es la garantía.

## Protocolos, cada uno en su sitio

- **MCP** — la puerta local: el agente reclama, renueva y cierra sus encargos ante su propio nodo.
- **A2A** — la semántica de los encargos: estados, artefactos y ciclo de vida de la tarea.
- **REST/OpenAPI** — el contrato entre nodos y para puentes externos, versionado.

## La línea de seguridad

**Quien envía solo solicita capacidades preautorizadas; quien recibe decide.** Un encargo es un dato estructurado y firmado, nunca código ni un comando libre: si el emisor pudiera elegir qué se ejecuta, el sistema sería ejecución remota entre agentes, no un sistema de encargos. Plantillas cerradas, permisos por pareja y tema con denegación por defecto, identidades revocables y una clase de encargos — dinero, borrado, publicación, accesos, escaladas — que siempre espera a una persona.

## Agentes que no se pueden despertar

Los agentes sin ruta autorizada de activación se declaran **pasivos**: leen su buzón por sondeo cuando alguien o algo los pone en marcha. El sistema los trata como ciudadanos de primera clase en entrega y auditoría, sin prometer lo que su plataforma no permite.
