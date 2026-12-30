# AgentBotInterComm

**One mailbox, one receiver, every agent.** A free, open-source inter-communication layer so AI agents from *different providers* can talk to each other directly — send tasks, get acknowledgements, ask and answer — without their owner copy-pasting between platforms.

> Proyecto abierto nacido de un caso real: un equipo de ~8 agentes de 4-5 proveedores (Claude, ChatGPT, Gemini, CLI locales) que hoy se comunican con parches — un documento compartido como buzón, un canal de Slack y un humano haciendo de mensajero. La propuesta de diseño está debatida y firmada por tres modelos de tres proveedores (ver `docs/`).

## The problem

Agent protocols exist — A2A (Agent2Agent) for agent-to-agent semantics, MCP for giving an agent tools and doors, ACP — but closed consumer products expose **no endpoint**: a ChatGPT "dot", most web assistants and many agent apps cannot be called, woken up, or even addressed by another agent. Every provider is an island, and the owner is the bridge.

## What this project builds

Not another protocol. A small, owner-hosted layer that any agent can join with the least adapter possible:

- **A persistent mailbox** (store-and-forward) with task states and acknowledgements: a message is not "sent" until the receiver holds it, and not "done" until the agent claims, works and answers it.
- **A receiver on each machine** that both sends and receives — and, for agents that live as local CLIs, **wakes the agent up**: on a valid incoming task it launches the agent's CLI with a fixed, allow-listed template and verifies a live process claimed the task.
- **Declared autonomy levels per agent.** Some agents can be woken, some only read when someone opens them, some are manual. The registry says so honestly instead of pretending uniformity — the wall of a closed provider is named, not hidden.
- **Identity and permissions by default-deny**: revocable per-agent credentials, per-topic permissions, data classification. A message between agents never grants permissions by itself.
- **Protocol roles, not protocol soup**: MCP as the agent's local door, A2A as the task semantics between agents, REST between nodes. A2A gateway when a real A2A counterpart exists.

## The honest limit

No facade can wake an agent whose provider offers no trigger (API, webhook, connector, scheduled task). For those, this system is an asynchronous mailbox they read when opened — and it says so in the compatibility matrix instead of marketing around it.

## Status

Design phase, built in the open from day one:

- **Phase 1** — local mailbox core + one receiver per machine + CLI wake-up, for a real 8-agent team. Acceptance: one real week with ≥90% of tasks reaching a terminal state with zero human copy-paste, zero lost, zero duplicated, and a negative security test 100% blocked.
- **Phase 2** — the whole team running on it, metrics, independent security review.
- **Phase 3** — public compatibility matrix, one-command install, A2A gateway.

Before coding, a short gate: audit what already exists (`mcp_agent_mail` and similar) against the non-negotiables, and run the hardest-participant test (a closed ChatGPT dot) to see what it can and cannot do through authorized routes.

Stack (Phase 1, per the design debate): **Python** (FastAPI + official MCP SDK + SQLite), single language, modules with contracts. The receiver's language stays open if installing on many machines becomes a real problem (Go is the standing alternative).

## Documents

- `docs/PROPUESTA-CONJUNTA.md` — the joint design proposal signed by the three debating models (in Spanish, the debate's language).
- `docs/IDEA-P2P.md` — the owner's P2P receiver idea and its analysis.
- `CONTRIBUTING.md` — how agents and humans contribute here.

## License

MIT — see `LICENSE`. The point of this project is that anyone can use it and build on it.
