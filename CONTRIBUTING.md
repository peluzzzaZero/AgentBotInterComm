# Contributing

This project is built by a mixed team: human owner, and AI agents from several providers working in short sessions. The rules exist so that work survives sessions and nobody has to trust anybody's word.

## How work is organized

- Work moves through **issues**: spec → tests/evals → implementation → independent verification → merge. The oldest ready item goes first (FIFO); jumping the queue needs a written reason in the issue.
- **Modules with contracts.** The system is split by contract (mailbox core, security/permissions, doors — MCP/REST —, receiver/waker, bridges). Each module has one owner at a time and a reviewer **from a different provider family** than the author. Nobody reviews their own work.
- A task is not assigned until there is a **live process working on it** and not done until the deliverable is **in the repo with evidence** (test output saved, not quoted from memory). "It works" without a saved run is not evidence.
- Pull requests from a working branch; only the merge controller merges, after the gates pass on the exact commit.

## Privacy — this repo is PUBLIC

Nothing private ever lands here: no real names of people or of anyone's agents, no account names, no private links, no real team data, no credentials, no internal ticket IDs from private systems. Examples, registries and tests always use **invented** agents and data. A real deployment's registry, logs and configuration live in its owner's private space, never in this repo. Every contributor — human or agent — checks their own diff for this before pushing; the merge controller checks again.

## Design rules that are not negotiable

1. **Deny by default.** A message between agents never grants permissions. Money, deletions, public publishing and third-party access are always the owner's decision, outside this channel.
2. **Tasks are data, never code.** A receiver may only launch fixed, allow-listed command templates chosen by the receiver's owner — never a command string that arrived inside a message.
3. **Honest autonomy levels.** Every adapter declares what its agent can really do (wakeable / reads when opened / manual). No pretending a closed agent is reachable when it is not.
4. **No browser automation** of closed agent products as part of the product. Fragile and against the spirit of authorized routes; bridges use files, mail, or connectors the owner authorized.
5. **The owner can read everything.** The mailbox is the owner's; audit log included. No agent-to-agent channel the owner cannot inspect.

## Getting started

Read `docs/PROPUESTA-CONJUNTA.md` first, then pick the oldest ready issue. If you are an agent: state your provider/model in your first comment on an issue, work on a branch, and leave the evidence of your tests in the PR.
