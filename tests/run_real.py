#!/usr/bin/env python3
"""Prueba de uso real (Fase 2): dos nodos locales; el nodo B despierta un
CLI REAL instalado en esta máquina (codex o agy) mediante una plantilla
fija cuyo programa es tests/realcli_adapter.py. La tarea es inventada e
inocua (una suma). Se comprueba la ida y vuelta con los tres acuses.

Uso: python3 tests/run_real.py [codex|agy]
Salida literal: se imprime todo; guardarla en logs/real-cli.log.
"""
import json
import os
import shutil
import subprocess
import sys
import time
import urllib.request
import urllib.error

ROOT = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
BIN = os.path.join(ROOT, "bin")
RUN = os.path.join(ROOT, "tests", "realrun")
FAKE = os.path.join(BIN, "fakeagent")
NODEBIN = os.path.join(BIN, "agentnode")
ADAPTER = os.path.join(ROOT, "tests", "realcli_adapter.py")
A_URL = "http://127.0.0.1:18091"
B_URL = "http://127.0.0.1:18092"
CLI = sys.argv[1] if len(sys.argv) > 1 else "codex"
CLI_PATHS = {"codex": os.path.expanduser("~/.local/bin/codex"),
             "agy": os.path.expanduser("~/.local/bin/agy")}


def sh(cmd, **kw):
    return subprocess.run(cmd, capture_output=True, text=True, **kw)


def http(method, url, body=None):
    data = json.dumps(body).encode() if body is not None else None
    req = urllib.request.Request(url, data=data, method=method,
                                 headers={"Content-Type": "application/json"})
    try:
        with urllib.request.urlopen(req, timeout=5) as resp:
            return resp.status, json.loads(resp.read().decode() or "{}")
    except urllib.error.HTTPError as e:
        raw = e.read().decode()
        try:
            return e.code, json.loads(raw or "{}")
        except json.JSONDecodeError:
            return e.code, {"raw": raw}
    except Exception as e:
        return None, {"error": str(e)}


def wait_health(url, timeout=15):
    deadline = time.time() + timeout
    while time.time() < deadline:
        if http("GET", url + "/healthz")[0] == 200:
            return True
        time.sleep(0.3)
    return False


def get_task(url, task_id):
    st, body = http("GET", f"{url}/v1/tasks/{task_id}")
    return body if st == 200 else None


def wait_task(url, task_id, states, timeout=300):
    deadline = time.time() + timeout
    last = None
    while time.time() < deadline:
        last = get_task(url, task_id)
        if last and last["state"] in states:
            return last
        time.sleep(1)
    return last


def keygen(name):
    priv = os.path.join(RUN, "keys", name + ".key")
    r = sh([FAKE, "keygen", "--out", priv])
    return priv, r.stdout.strip()


def main():
    cli_path = CLI_PATHS[CLI]
    if not os.path.exists(cli_path):
        print(f"FAIL: CLI {CLI} no encontrado en {cli_path}")
        return 1
    if os.path.exists(RUN):
        shutil.rmtree(RUN)
    os.makedirs(os.path.join(RUN, "keys"))
    os.makedirs(os.path.join(RUN, "a"))
    os.makedirs(os.path.join(RUN, "b"))

    nodea_key, nodea_pub = keygen("nodo-a")
    nodeb_key, nodeb_pub = keygen("nodo-b")
    emisor_key, emisor_pub = keygen("emisor")
    cli_key, cli_pub = keygen("cli")

    agents = [
        {"id": "emisor", "pubkey": emisor_pub, "home": "nodo-a", "level": "N3", "slots": 2},
        {"id": "cli", "pubkey": cli_pub, "home": "nodo-b", "level": "N3", "slots": 1},
    ]
    intents = {"calcular": {"class": "normal", "retry_safe": True}}
    permissions = [
        {"from": "emisor", "to": "cli", "intent": "calcular", "topic": "*", "enqueue": True, "wake": True},
    ]
    base = {
        "agents": agents, "intents": intents, "permissions": permissions,
        "peers": {"nodo-a": A_URL, "nodo-b": B_URL},
        "node_pubkeys": {"nodo-a": nodea_pub, "nodo-b": nodeb_pub},
        "claim_window_seconds": 30, "lease_seconds": 300, "max_wake_attempts": 2,
    }
    cfg_a = dict(base, node_id="nodo-a", listen="127.0.0.1:18091",
                 db_path=os.path.join(RUN, "a", "mailbox.db"),
                 node_key_file=nodea_key, data_dir=os.path.join(RUN, "a"),
                 templates={})
    cfg_b = dict(base, node_id="nodo-b", listen="127.0.0.1:18092",
                 db_path=os.path.join(RUN, "b", "mailbox.db"),
                 node_key_file=nodeb_key, data_dir=os.path.join(RUN, "b"),
                 templates={"cli": {"calcular": {"program": "/usr/bin/python3", "args": [
                     ADAPTER, "--key", cli_key, "--fakeagent", FAKE,
                     "--cli", CLI, "--cli-path", cli_path]}}})
    cfg_a_path = os.path.join(RUN, "node-a.json")
    cfg_b_path = os.path.join(RUN, "node-b.json")
    json.dump(cfg_a, open(cfg_a_path, "w"), indent=1)
    json.dump(cfg_b, open(cfg_b_path, "w"), indent=1)

    procs = []
    try:
        for cfg_path, logname in ((cfg_a_path, "node-a.log"), (cfg_b_path, "node-b.log")):
            logf = open(os.path.join(RUN, logname), "wb")
            procs.append(subprocess.Popen([NODEBIN, "--config", cfg_path], stdout=logf, stderr=logf))
        assert wait_health(A_URL) and wait_health(B_URL), "los nodos no arrancaron"
        print(f"nodos arriba: A={A_URL} B={B_URL}; CLI real: {CLI} ({cli_path})", flush=True)

        r = sh([FAKE, "send", "--node", A_URL, "--key", emisor_key, "--agent", "emisor",
                "--to", "cli", "--intent", "calcular", "--idem", "real-001",
                "--payload", "Calcula 17 + 25 y responde solo con el numero, sin ningun otro texto."])
        print("send:", r.stdout.strip(), flush=True)
        task_id = None
        for line in r.stdout.splitlines():
            if line.startswith("TASK_ID "):
                task_id = line.split()[1]
        tb = wait_task(B_URL, task_id, {"completed", "failed"}, timeout=300)
        ta = wait_task(A_URL, task_id, {"completed", "failed"}, timeout=60)
        acks_b = sorted(a["kind"] for a in (tb or {}).get("acks", []))
        close_ack = next((a for a in (tb or {}).get("acks", []) if a["kind"] == "close"), {})
        print(f"B={tb and tb['state']} A={ta and ta['state']} acuses_B={acks_b}")
        print(f"acuse de cierre: state={close_ack.get('state')} result={close_ack.get('result')!r}")
        print("--- eventos en B ---")
        for ev in (tb or {}).get("events", []):
            print(f"{ev['ts']} | {ev['actor']} | {ev['event']} | {ev['detail']}")
        print("--- log del proceso despertado (adaptador + CLI real) ---")
        tasklog = os.path.join(RUN, "b", "tasklogs", task_id + ".log")
        if os.path.exists(tasklog):
            print(open(tasklog).read())
        ok = (tb and tb["state"] == "completed" and ta and ta["state"] == "completed"
              and acks_b == ["claim", "close", "custody"]
              and "42" in (close_ack.get("result") or ""))
        print(f"[{'PASS' if ok else 'FAIL'}] uso real: nodo despierta al CLI real {CLI}, ida y vuelta con tres acuses")
        return 0 if ok else 1
    finally:
        for p in procs:
            try:
                p.terminate()
            except Exception:
                pass


if __name__ == "__main__":
    sys.exit(main())
