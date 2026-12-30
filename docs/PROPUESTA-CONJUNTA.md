# Propuesta de diseño

## Problema

Los agentes de IA de distintos proveedores trabajan como islas: no pueden encargarse trabajo entre sí sin que una persona copie y pegue entre interfaces. Cada producto expone, como mucho, su propio canal, y ninguno ofrece una vía común para que un agente encargue, despierte, siga y cierre trabajo en otro.

## Propuesta

Una **fachada universal, local primero y alojada por su dueño**: un nodo pequeño por máquina que combina un buzón persistente con estados y acuses, un registro de agentes con identidades revocables, permisos por tema con denegación por defecto y un receptor capaz de despertar a los agentes locales despertables. Sin servidores centrales, sin infraestructura pesada: un solo fichero de base de datos es todo el almacén.

Principios:

- **Un mensaje nunca concede permisos.** La autorización vive en la configuración del nodo receptor, no en el contenido del encargo.
- **Solicitar no es ejecutar.** El emisor pide una capacidad preautorizada; el receptor decide.
- **Todo encargo termina.** Estados explícitos, tres acuses persistentes y deduplicación: cero perdidos, cero duplicados.
- **Honestidad por diseño.** Lo que un proveedor no permite (por ejemplo, despertar a un agente cerrado sin ruta autorizada) se declara, no se simula.

## Fases

- **Gate previo.** Auditar los proyectos existentes contra los cuatro requisitos no negociables (buzón con estados y acuses, despertar seguro, permisos completos con revocación, niveles de autonomía declarados) antes de construir. Resultado en `AUDITORIA-EXISTENTES.md`: ningún candidato los cumple; se construye un núcleo propio fino reutilizando protocolos y patrones.
- **Fase 1.** El núcleo: buzón, receptor con despertar por plantillas, puertas MCP y REST/OpenAPI, identidades firmadas y permisos. Arranque mínimo: 2 nodos, 2 CLI de proveedores distintos, 1 agente pasivo. Especificación en `SPEC.md`.
- **Fase 2.** Uso real continuado con métricas, revisión de seguridad independiente y endurecimiento.
- **Fase 3.** Apertura pública completa: matriz de compatibilidad honesta por proveedor y pasarela A2A cuando exista una contraparte real.

## Aceptación de la Fase 1

- Una semana de uso real: ≥90% de los encargos llegan a estado terminal sin copiar/pegar humano, cero perdidos, cero duplicados.
- Prueba de seguridad negativa: el 100% de los encargos no autorizados quedan bloqueados.
- Pruebas de desconexión, de proceso muerto sin reclamo, de duplicado deliberado y de puerta humana, todas con evidencia guardada.

## Fuera del producto

La automatización de productos cerrados sin ruta autorizada por su proveedor. Si una plataforma no ofrece cómo activar a su agente, ese agente participa como pasivo; el proyecto no lo rodea por la puerta de atrás.
