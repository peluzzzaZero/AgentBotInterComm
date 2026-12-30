# Cierre del debate — Fachada universal entre agentes

Fecha: 2026-12-30 · Dos rondas (1ª ciega, 2ª abierta) · Voces: Opus 5.6, GPT (Codex), Gemini (agy) · Salidas literales en ronda1/ y ronda2/ · Síntesis de la ronda 1 en SINTESIS-R1.md

## Resultado: las tres voces FIRMAN una propuesta conjunta

| Voz | Voto final | Nota idea original | Nota propuesta conjunta | Movimiento entre rondas |
|---|---|---|---|---|
| Opus 5.6 | CONSTRUIR (por fases) | 6,5/10 | 8,5/10 | Sube la idea de 6 a 6,5; pasa de «otra cosa» a construir |
| GPT (Codex) | CONSTRUIR (alcance progresivo) | 7,5/10 | 9,3/10 | Baja la idea de 8,5 a 7,5 (concede que puntuó de más la arquitectura) |
| Gemini | CONSTRUIR (la reformulada) | 6,5/10 | 8,5/10 | Idea sin cambio (el muro sigue); la conjunta sube +2 |

## La propuesta conjunta firmada

**Gate previo (3 días, antes de codificar):** auditar lo que ya existe (`mcp_agent_mail` y similares) contra cuatro requisitos no negociables — reutilizar si cumple, construir si no — y correr la **prueba del dot**: si el dot puede recoger y responder encargos por una vía autorizada (conector/MCP) sin que nadie le abra el chat. La prueba informa el diseño; según GPT no tiene veto: el proyecto se justifica ya con los agentes que sí tienen vía programática.

**Fase 1 (2-3 semanas) — buzón local del dueño:** núcleo local-first con buzón persistente (SQLite), puerta MCP (+ REST/OpenAPI), identidades revocables por agente, permisos por tema con denegar por defecto, clasificación de datos (etiqueta «solo-local»), niveles de autonomía declarados por agente (el dot hoy: lee al pasar, no despertable), despertador para los CLI locales con verificación de proceso vivo, y un solo puente de respaldo (Drive) para los agentes sin vía. **Criterio de paso:** una semana real con ≥90 % de los encargos llegando a estado terminal sin que el dueño copie texto entre plataformas, cero perdidos, cero duplicados, y prueba negativa de seguridad 100 % bloqueada.

**Fase 2 (30-60 días) — rodaje privado:** los ~8 agentes del equipo operando sobre el buzón, con métricas (encargos sin copia humana, pérdidas, duplicados), segundo adaptador, panel mínimo, A2A básico y revisión de seguridad independiente. **Criterio de paso:** 30 días sin incidentes y puerta explícita del dueño para abrir.

**Fase 3 (3-4 semanas, solo si la 2 pasa) — apertura:** proyecto open-source en GitHub con instalación en una orden, matriz pública y honesta de compatibilidad por proveedor y nivel de autonomía, y pasarela A2A cuando exista un interlocutor real. Publicar lo decide el dueño.

## Lo que el debate dejó fijado

- «Fachada universal» como promesa de lanzamiento es humo: la arquitectura nace abierta y compatible con A2A, el producto nace como buzón local, y la promesa pública será solo lo verificado.
- El muro no se mueve: despertar a un agente cerrado depende de su proveedor. Por eso cada agente declara su nivel de autonomía en vez de fingir uniformidad.
- Automatización de navegador para hablar con agentes cerrados: fuera del producto (línea roja de Gemini, aceptada por Opus; GPT la deja fuera del producto oficial).
- Un mensaje entre agentes nunca concede permisos; la seguridad es deny-by-default con clasificación por destinatario.

## Decisión que queda en el dueño

Aprobar la Fase 1 con su gate de 3 días (auditoría de existentes + prueba del dot), o aparcar la idea. Opus recomienda aprobar solo la Fase 1 y la prueba, sin comprometer más.
