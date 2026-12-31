#!/usr/bin/env python3
"""Adaptador de despertar para un CLI REAL (prueba de uso real, Fase 2).

Lo lanza la plantilla fija del nodo, como a cualquier agente. El adaptador
es el borde entre el protocolo y el CLI instalado: reclama la tarea por la
puerta MCP firmando con la clave del agente (vía `fakeagent mcpcall`),
ejecuta el CLI real con el payload del sobre como prompt, y cierra la
tarea con lo que el CLI respondió. El trabajo cognitivo lo hace el CLI
real; el adaptador solo habla el protocolo. Todo inventado e inocuo.
"""
import json
import os
import re
import subprocess
import sys


def log(*a):
    print("[adapter]", *a, flush=True)


def run(cmd, **kw):
    log("$", " ".join(cmd))
    r = subprocess.run(cmd, capture_output=True, text=True, **kw)
    out = (r.stdout or "") + (r.stderr or "")
    for line in out.splitlines():
        log(">", line)
    return r.returncode, r.stdout or "", out


def main():
    args = sys.argv[1:]
    opts = {}
    for i in range(0, len(args) - 1, 2):
        opts[args[i]] = args[i + 1]
    key = opts["--key"]
    fake = opts["--fakeagent"]
    cli = opts.get("--cli", "codex")
    cli_path = opts["--cli-path"]

    task_id = os.environ["AIC_TASK_ID"]
    agent_id = os.environ["AIC_AGENT_ID"]
    node_url = os.environ["AIC_NODE_URL"]
    task_dir = os.environ["AIC_TASK_DIR"]
    log("task", task_id, "agent", agent_id, "cli", cli)

    with open(os.path.join(task_dir, "envelope.json")) as f:
        env = json.load(f)
    prompt = env["payload"]
    log("prompt:", prompt)

    # 1) Reclamo obligatorio por la puerta MCP (firmado).
    rc, _, _ = run([fake, "mcpcall", "--node", node_url, "--key", key,
                    "--agent", agent_id, "--tool", "task_claim", "--task", task_id])
    if rc != 0:
        log("claim failed")
        return 1

    # 2) El trabajo de verdad: el CLI real responde al prompt.
    if cli == "codex":
        cmd = [cli_path, "exec", "--skip-git-repo-check", prompt]
    elif cli == "agy":
        cmd = [cli_path, "--print", prompt]
    else:
        log("unknown cli", cli)
        return 1
    rc, stdout, combined = run(cmd, cwd=task_dir, stdin=subprocess.DEVNULL, timeout=240)
    with open(os.path.join(task_dir, "cli-output.txt"), "w") as f:
        f.write(combined)
    if rc != 0:
        log("cli exited", rc)
        return 1
    numeric = [ln.strip() for ln in stdout.splitlines() if re.fullmatch(r"\d+", ln.strip())]
    if numeric:
        answer = numeric[-1]
    else:
        lines = [ln.strip() for ln in stdout.splitlines() if ln.strip()]
        answer = lines[-1] if lines else ""
    log("answer extracted:", answer)

    # 3) Cierre con el resultado del CLI (firmado).
    result = f"el CLI real ({cli}) respondio: {answer}"
    rc, _, _ = run([fake, "mcpcall", "--node", node_url, "--key", key,
                    "--agent", agent_id, "--tool", "task_close", "--task", task_id,
                    "--state", "completed", "--result", result])
    if rc != 0:
        log("close failed")
        return 1
    log("done")
    return 0


if __name__ == "__main__":
    sys.exit(main())
