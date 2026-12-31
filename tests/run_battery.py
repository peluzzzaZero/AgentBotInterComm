#!/usr/bin/env python3
"""Batería de aceptación de la Fase 1 (SPEC §8.2) sobre el despliegue mínimo:
2 nodos, agentes CLI inventados. Todo lo que aparece aquí es inventado.

Escenarios:
  S1 recorrido completo A->B con los tres acuses sincronizados y respuesta
  S2 duplicado deliberado (SPEC §8.2.4)
  S3 desconexión y reentrega (SPEC §8.2.2)
  S4 proceso lanzado que nunca reclama -> vuelve a cola y queda registrado,
     y al agotar intentos cierra como failed (SPEC §3.2.4)
  S5 negativo de seguridad (SPEC §8.2.5): intent sin permiso, despertar sin
     permiso wake teniendo solo enqueue, solo-local hacia nodo remoto
  S6 firma inválida rechazada (SPEC §8.2.5)
  S7 puerta humana inmovible por agentes (SPEC §8.2.6, §5.5)
  S8 sala: un mensaje publicado llega al buzón de cada miembro con acuse
     (Fase 2, docs/ESTRUCTURAS-SALAS-REUNIONES.md §3) + vista de conjunto
  S9 reunión convocada por etiqueta: solo se despierta a los agentes con
     esa etiqueta; quien no reclama queda registrado como ausente (§4)
  S10 negativo de sala: un no-miembro no puede publicar ni leer la sala (§3)
  S11 proceso muerto a mitad de working: la reserva caduca, la tarea vuelve
     a la cola y otro proceso la reclama y la cierra una sola vez
     (SPEC §8.2.3)
"""
import json
import os
import shutil
import signal
import sqlite3
import subprocess
import sys
import time
import urllib.request
import urllib.error

ROOT = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
BIN = os.path.join(ROOT, "bin")
RUN = os.path.join(ROOT, "tests", "run")
FAKE = os.path.join(BIN, "fakeagent")
NODEBIN = os.path.join(BIN, "agentnode")
A_URL = "http://127.0.0.1:18081"
B_URL = "http://127.0.0.1:18082"

RESULTS = []


def sh(cmd, **kw):
    return subprocess.run(cmd, capture_output=True, text=True, **kw)


def record(name, ok, evidence):
    RESULTS.append((name, ok))
    print(f"[{'PASS' if ok else 'FAIL'}] {name}\n       {evidence}", flush=True)


def http(method, url, body=None):
    data = None
    headers = {"Content-Type": "application/json"}
    if body is not None:
        data = json.dumps(body).encode()
    req = urllib.request.Request(url, data=data, headers=headers, method=method)
    try:
        with urllib.request.urlopen(req, timeout=5) as resp:
            return resp.status, json.loads(resp.read().decode() or "{}")
    except urllib.error.HTTPError as e:
        raw = e.read().decode()
        try:
            return e.code, json.loads(raw or "{}")
        except json.JSONDecodeError:
            return e.code, {"raw": raw}
    except Exception as e:  # connection refused etc.
        return None, {"error": str(e)}


def wait_health(url, timeout=15):
    deadline = time.time() + timeout
    while time.time() < deadline:
        st, _ = http("GET", url + "/healthz")
        if st == 200:
            return True
        time.sleep(0.3)
    return False


def get_task(url, task_id):
    st, body = http("GET", f"{url}/v1/tasks/{task_id}")
    return body if st == 200 else None


def wait_task(url, task_id, states, timeout=40):
    deadline = time.time() + timeout
    last = None
    while time.time() < deadline:
        last = get_task(url, task_id)
        if last and last["state"] in states:
            return last
        time.sleep(0.5)
    return last


def db_query(db_path, sql, args=()):
    con = sqlite3.connect(db_path)
    try:
        return con.execute(sql, args).fetchall()
    finally:
        con.close()


def send(key, agent, to, intent, idem, payload="datos inventados",
         classification="general", save=None, node=A_URL, topic="general"):
    cmd = [FAKE, "send", "--node", node, "--key", key, "--agent", agent,
           "--to", to, "--intent", intent, "--idem", idem,
           "--payload", payload, "--classification", classification,
           "--topic", topic]
    if save:
        cmd += ["--save", save]
    r = sh(cmd)
    task_id = None
    for line in r.stdout.splitlines():
        if line.startswith("TASK_ID "):
            task_id = line.split()[1]
    return r.stdout.strip(), task_id


def keygen(name):
    priv = os.path.join(RUN, "keys", name + ".key")
    r = sh([FAKE, "keygen", "--out", priv])
    return priv, r.stdout.strip()


def start_node(cfg_path, logname):
    logf = open(os.path.join(RUN, logname), "wb")
    p = subprocess.Popen([NODEBIN, "--config", cfg_path], stdout=logf, stderr=logf)
    return p


def main():
    if os.path.exists(RUN):
        shutil.rmtree(RUN)
    os.makedirs(os.path.join(RUN, "keys"))
    os.makedirs(os.path.join(RUN, "a"))
    os.makedirs(os.path.join(RUN, "b"))

    # --- keys (all invented) ---
    nodea_key, nodea_pub = keygen("nodo-a")
    nodeb_key, nodeb_pub = keygen("nodo-b")
    ana_key, ana_pub = keygen("ana")
    beto_key, beto_pub = keygen("beto")
    caro_key, caro_pub = keygen("caro")
    dario_key, dario_pub = keygen("dario")
    elias_key, elias_pub = keygen("elias")

    agents = [
        {"id": "ana", "pubkey": ana_pub, "home": "nodo-a", "level": "N3", "slots": 2},
        {"id": "beto", "pubkey": beto_pub, "home": "nodo-b", "level": "N3", "slots": 1},
        {"id": "caro", "pubkey": caro_pub, "home": "nodo-b", "level": "N3", "slots": 1},
        {"id": "dario", "pubkey": dario_pub, "home": "nodo-b", "level": "N1", "slots": 1},
        {"id": "elias", "pubkey": elias_pub, "home": "nodo-b", "level": "N3", "slots": 1},
    ]
    intents = {
        "analizar": {"class": "normal", "retry_safe": True},
        "informar": {"class": "normal", "retry_safe": False},
        "borrar_cosas": {"class": "normal", "retry_safe": False},
        "gastar_dinero": {"class": "human", "retry_safe": False},
        "aviso": {"class": "normal", "retry_safe": True},
        "tarea_lenta": {"class": "normal", "retry_safe": True},
    }
    permissions = [
        {"from": "ana", "to": "beto", "intent": "analizar", "topic": "*", "enqueue": True, "wake": True},
        {"from": "beto", "to": "ana", "intent": "informar", "topic": "*", "enqueue": True, "wake": False},
        {"from": "ana", "to": "caro", "intent": "analizar", "topic": "*", "enqueue": True, "wake": True},
        {"from": "ana", "to": "dario", "intent": "analizar", "topic": "*", "enqueue": True, "wake": False},
        {"from": "ana", "to": "beto", "intent": "gastar_dinero", "topic": "*", "enqueue": True, "wake": True},
        # Fase 2: publicación en la sala "avisos" (fan-out por miembro)
        {"from": "ana", "to": "ana", "intent": "aviso", "topic": "*", "enqueue": True, "wake": False},
        {"from": "ana", "to": "beto", "intent": "aviso", "topic": "*", "enqueue": True, "wake": True},
        {"from": "ana", "to": "caro", "intent": "aviso", "topic": "*", "enqueue": True, "wake": True},
        # S11: tarea larga con muerte a mitad de working
        {"from": "ana", "to": "elias", "intent": "tarea_lenta", "topic": "*", "enqueue": True, "wake": True},
        # ana->beto borrar_cosas: deliberately NO permission row
    ]
    # Fase 2: la estructura es un fichero de datos compartido por los nodos.
    structure = {
        "agents": [
            {"id": "ana", "node": "nodo-a", "capabilities": ["coordinar", "analizar"], "tags": ["coordinacion"]},
            {"id": "beto", "node": "nodo-b", "capabilities": ["analizar"], "tags": ["red"]},
            {"id": "caro", "node": "nodo-b", "capabilities": ["analizar"], "tags": ["red", "datos"]},
            {"id": "dario", "node": "nodo-b", "capabilities": [], "tags": ["datos"]},
            {"id": "elias", "node": "nodo-b", "capabilities": ["tarea_lenta"], "tags": ["infra"]},
        ],
        "rooms": [
            {"name": "avisos", "members": ["ana", "beto", "caro"]},
        ],
        "relations": [
            {"from": "ana", "type": "coordina-a", "to": "beto"},
            {"from": "ana", "type": "coordina-a", "to": "caro"},
            {"from": "ana", "type": "puede-convocar-a", "to": "beto"},
            {"from": "ana", "type": "puede-convocar-a", "to": "caro"},
        ],
        "owners": {"nodo-a": "ana", "nodo-b": "beto"},
    }
    struct_path = os.path.join(RUN, "structure.json")
    json.dump(structure, open(struct_path, "w"), indent=1)
    base = {
        "agents": agents, "intents": intents, "permissions": permissions,
        "peers": {"nodo-a": A_URL, "nodo-b": B_URL},
        "node_pubkeys": {"nodo-a": nodea_pub, "nodo-b": nodeb_pub},
        "claim_window_seconds": 4, "lease_seconds": 8, "max_wake_attempts": 2,
        "structure_file": struct_path,
    }
    cfg_a = dict(base, node_id="nodo-a", listen="127.0.0.1:18081",
                 db_path=os.path.join(RUN, "a", "mailbox.db"),
                 node_key_file=nodea_key, data_dir=os.path.join(RUN, "a"),
                 templates={})
    cfg_b = dict(base, node_id="nodo-b", listen="127.0.0.1:18082",
                 db_path=os.path.join(RUN, "b", "mailbox.db"),
                 node_key_file=nodeb_key, data_dir=os.path.join(RUN, "b"),
                 templates={
                     "beto": {"analizar": {"program": FAKE, "args": [
                         "worker", "--key", beto_key, "--mode", "good",
                         "--reply", "respuesta inventada de beto"]},
                              "aviso": {"program": FAKE, "args": [
                         "worker", "--key", beto_key, "--mode", "good"]}},
                     "caro": {"analizar": {"program": FAKE, "args": [
                         "worker", "--key", caro_key, "--mode", "silent"]},
                              "aviso": {"program": FAKE, "args": [
                         "worker", "--key", caro_key, "--mode", "good"]}},
                     "elias": {"tarea_lenta": {"program": FAKE, "args": [
                         "worker", "--key", elias_key, "--mode", "slowonce"]}},
                 })
    cfg_a_path = os.path.join(RUN, "node-a.json")
    cfg_b_path = os.path.join(RUN, "node-b.json")
    json.dump(cfg_a, open(cfg_a_path, "w"), indent=1)
    json.dump(cfg_b, open(cfg_b_path, "w"), indent=1)
    db_a = cfg_a["db_path"]
    db_b = cfg_b["db_path"]

    pa = start_node(cfg_a_path, "node-a.log")
    pb = start_node(cfg_b_path, "node-b.log")
    try:
        assert wait_health(A_URL) and wait_health(B_URL), "nodes did not start"

        # ---------- S1: full round trip ----------
        env1 = os.path.join(RUN, "env-s1.json")
        out, t1 = send(ana_key, "ana", "beto", "analizar", "s1-001",
                       payload="revisa el informe inventado numero 1", save=env1)
        tb = wait_task(B_URL, t1, {"completed"}, timeout=45)
        ta = wait_task(A_URL, t1, {"completed"}, timeout=20)
        acks_b = sorted(a["kind"] for a in (tb or {}).get("acks", []))
        launches = db_query(db_b, "SELECT COUNT(*) FROM events WHERE task_id=? AND event='launched'", (t1,))[0][0]
        st, inbox = http("GET", A_URL + "/v1/agents/ana/inbox")
        replies = [t for t in inbox.get("tasks", []) if t["envelope"].get("in_reply_to") == t1]
        ok = (tb and tb["state"] == "completed" and ta and ta["state"] == "completed"
              and acks_b == ["claim", "close", "custody"] and launches == 1 and len(replies) == 1)
        record("S1 recorrido completo con tres acuses y respuesta", ok,
               f"B={tb and tb['state']} A={ta and ta['state']} acuses_B={acks_b} lanzamientos={launches} respuestas_en_A={len(replies)}")

        # ---------- S2: deliberate duplicate ----------
        saved = json.load(open(env1))
        dup_results = []
        for _ in range(2):
            st, body = http("POST", B_URL + "/v1/envelopes",
                            {"envelope": saved, "source_node": "nodo-a"})
            dup_results.append((st, body.get("duplicate")))
        rows = db_query(db_b, "SELECT COUNT(*) FROM tasks WHERE from_agent='ana' AND idempotency_key='s1-001'")[0][0]
        launches2 = db_query(db_b, "SELECT COUNT(*) FROM events WHERE task_id=? AND event='launched'", (t1,))[0][0]
        ok = dup_results == [(200, True), (200, True)] and rows == 1 and launches2 == 1
        record("S2 duplicado deliberado: un solo encargo y un solo lanzamiento", ok,
               f"respuestas={dup_results} filas_en_B={rows} lanzamientos={launches2}")

        # ---------- S3: disconnect and redelivery ----------
        pb.terminate(); pb.wait(timeout=5)
        time.sleep(0.5)
        out, t3 = send(ana_key, "ana", "beto", "analizar", "s3-001",
                       payload="encargo enviado con el nodo destino apagado")
        time.sleep(3)
        absent = get_task(B_URL, t3) is None
        state_a_down = (get_task(A_URL, t3) or {}).get("state")
        pb = start_node(cfg_b_path, "node-b2.log")
        assert wait_health(B_URL), "node B did not restart"
        tb3 = wait_task(B_URL, t3, {"completed"}, timeout=45)
        ta3 = wait_task(A_URL, t3, {"completed"}, timeout=20)
        rows3 = db_query(db_b, "SELECT COUNT(*) FROM tasks WHERE idempotency_key='s3-001'")[0][0]
        launches3 = db_query(db_b, "SELECT COUNT(*) FROM events WHERE task_id=? AND event='launched'", (t3,))[0][0]
        ok = absent and state_a_down == "submitted" and tb3 and tb3["state"] == "completed" \
            and ta3 and ta3["state"] == "completed" and rows3 == 1 and launches3 == 1
        record("S3 desconexión y reentrega sin pérdida ni duplicado", ok,
               f"ausente_con_B_apagado={absent} estado_en_A={state_a_down} B={tb3 and tb3['state']} A={ta3 and ta3['state']} filas={rows3} lanzamientos={launches3}")

        # ---------- S4: launched process never claims ----------
        out, t4 = send(ana_key, "ana", "caro", "analizar", "s4-001",
                       payload="encargo para un agente que nunca reclama")
        ev = []
        deadline = time.time() + 40
        while time.time() < deadline:
            ev = db_query(db_b, "SELECT event, detail FROM events WHERE task_id=? AND event='wake_failed_no_claim'", (t4,))
            if ev:
                break
            time.sleep(0.5)
        tb4 = wait_task(B_URL, t4, {"failed"}, timeout=40)
        ta4 = wait_task(A_URL, t4, {"failed"}, timeout=20)
        claim_acks = db_query(db_b, "SELECT COUNT(*) FROM acks WHERE task_id=? AND kind='claim'", (t4,))[0][0]
        ok = len(ev) >= 1 and tb4 and tb4["state"] == "failed" and tb4["wake_attempts"] == 2 \
            and ta4 and ta4["state"] == "failed" and claim_acks == 0
        record("S4 proceso sin reclamo: vuelve a cola, queda registrado, y al agotar intentos cierra failed", ok,
               f"evento={ev[:1]} B={tb4 and tb4['state']} intentos={tb4 and tb4['wake_attempts']} A={ta4 and ta4['state']} acuses_reclamo={claim_acks}")

        # ---------- S5: security negatives ----------
        # (a) intent without permission -> rejected at the receiver
        out, t5 = send(ana_key, "ana", "beto", "borrar_cosas", "s5-001",
                       payload="esto no tiene permiso")
        tb5 = wait_task(B_URL, t5, {"rejected"}, timeout=25)
        # (b) enqueue without wake -> stays queued, never launched
        out, t5b = send(ana_key, "ana", "dario", "analizar", "s5-002",
                        payload="puede encolarse pero no despertar")
        tb5b = wait_task(B_URL, t5b, {"queued"}, timeout=25)
        time.sleep(6)
        tb5b = get_task(B_URL, t5b)
        launches5b = db_query(db_b, "SELECT COUNT(*) FROM events WHERE task_id=? AND event='launched'", (t5b,))[0][0]
        # (c) solo-local towards a remote node -> refused by the origin node
        out5c, _ = send(ana_key, "ana", "beto", "analizar", "s5-003",
                        payload="dato solo-local", classification="solo-local")
        ok = (tb5 and tb5["state"] == "rejected" and tb5b and tb5b["state"] == "queued"
              and launches5b == 0 and "HTTP 403" in out5c)
        record("S5 negativos de seguridad: sin permiso / sin wake / solo-local remoto", ok,
               f"(a) B={tb5 and tb5['state']} (b) B={tb5b and tb5b['state']} lanzamientos={launches5b} (c) origen: {out5c.splitlines()[0] if out5c else ''}")

        # ---------- S6: invalid signature ----------
        tampered = dict(saved)
        tampered["task_id"] = "11111111-2222-4333-8444-555555555555"
        tampered["idempotency_key"] = "s6-001"
        tampered["payload"] = "payload manipulado tras la firma"
        st6, body6 = http("POST", B_URL + "/v1/envelopes",
                          {"envelope": tampered, "source_node": "nodo-a"})
        task6 = get_task(B_URL, tampered["task_id"])
        ev6 = db_query(db_b, "SELECT event, detail FROM events WHERE task_id=?", (tampered["task_id"],))
        ok = st6 == 401 and task6 is None and any("invalid signature" in (d or "") for _, d in ev6)
        record("S6 firma inválida rechazada y registrada", ok,
               f"HTTP={st6} tarea_creada={task6 is not None} eventos={ev6}")

        # ---------- S7: human gate ----------
        out, t7 = send(ana_key, "ana", "beto", "gastar_dinero", "s7-001",
                       payload="cargo inventado de 10 creditos")
        tb7 = wait_task(B_URL, t7, {"awaiting-human"}, timeout=25)
        time.sleep(5)
        launches7 = db_query(db_b, "SELECT COUNT(*) FROM events WHERE task_id=? AND event='launched'", (t7,))[0][0]
        r_claim = sh([FAKE, "mcpcall", "--node", B_URL, "--key", beto_key, "--agent", "beto",
                      "--tool", "task_claim", "--task", t7])
        r_close = sh([FAKE, "mcpcall", "--node", B_URL, "--key", beto_key, "--agent", "beto",
                      "--tool", "task_close", "--task", t7, "--state", "completed", "--result", "hecho"])
        tb7 = get_task(B_URL, t7)
        ok = (tb7 and tb7["state"] == "awaiting-human" and launches7 == 0
              and "ERROR" in r_claim.stdout and "ERROR" in r_close.stdout)
        record("S7 puerta humana: awaiting-human, sin lanzamiento, ningún agente lo mueve", ok,
               f"B={tb7 and tb7['state']} lanzamientos={launches7} claim={r_claim.stdout.strip()} close={r_close.stdout.strip()}")

        # ---------- S8: room fan-out with custody acks + roster view ----------
        r8 = sh([FAKE, "room-send", "--node", A_URL, "--key", ana_key, "--agent", "ana",
                 "--room", "avisos", "--intent", "aviso", "--idem", "s8-001",
                 "--payload", "aviso inventado para toda la sala", "--structure", struct_path])
        room_tasks = {}
        for line in r8.stdout.splitlines():
            parts = line.split()
            if len(parts) >= 4 and parts[0] == "MEMBER":
                room_tasks[parts[1]] = parts[3]
        tb8_beto = wait_task(B_URL, room_tasks.get("beto", ""), {"completed"}, timeout=30)
        tb8_caro = wait_task(B_URL, room_tasks.get("caro", ""), {"completed"}, timeout=30)
        ta8_ana = get_task(A_URL, room_tasks.get("ana", ""))
        def custody(url, tid):
            t = get_task(url, tid) or {}
            return any(a["kind"] == "custody" for a in t.get("acks", []))
        cust = {m: custody(A_URL if m == "ana" else B_URL, tid) for m, tid in room_tasks.items()}
        # Room history, read signed by a member: A holds the 3 copies
        # (1 received + 2 origin), B holds the 2 delivered copies.
        rh_a = sh([FAKE, "room-history", "--node", A_URL, "--key", ana_key, "--agent", "ana", "--room", "avisos"])
        rh_b = sh([FAKE, "room-history", "--node", B_URL, "--key", beto_key, "--agent", "beto", "--room", "avisos"])
        hist_a = json.loads(rh_a.stdout.split(" ", 2)[2]) if rh_a.stdout.startswith("HTTP 200") else {}
        hist_b = json.loads(rh_b.stdout.split(" ", 2)[2]) if rh_b.stdout.startswith("HTTP 200") else {}
        # Roster view (vista de conjunto): all structure agents listed.
        st_roster, roster = http("GET", A_URL + "/v1/structure")
        roster_ids = sorted(a["id"] for a in roster.get("agents", []))
        ok = (sorted(room_tasks) == ["ana", "beto", "caro"] and all(cust.values())
              and tb8_beto and tb8_beto["state"] == "completed"
              and tb8_caro and tb8_caro["state"] == "completed"
              and ta8_ana and ta8_ana["state"] == "queued"
              and len(hist_a.get("messages", [])) == 3 and len(hist_b.get("messages", [])) == 2
              and st_roster == 200 and roster_ids == ["ana", "beto", "caro", "dario", "elias"])
        record("S8 sala: el mensaje llega a los 3 buzones con acuse de custodia (+ vista de conjunto)", ok,
               f"miembros={sorted(room_tasks)} custodia={cust} beto={tb8_beto and tb8_beto['state']} caro={tb8_caro and tb8_caro['state']} ana={ta8_ana and ta8_ana['state']} historial_A={len(hist_a.get('messages', []))} historial_B={len(hist_b.get('messages', []))} roster={roster_ids}")

        # ---------- S9: meeting convoked by tag ----------
        r9 = sh([FAKE, "meeting", "--node", A_URL, "--key", ana_key, "--agent", "ana",
                 "--intent", "analizar", "--idem", "s9-001", "--tag", "red",
                 "--payload", "reunion inventada del equipo de red", "--structure", struct_path])
        meeting_id = None
        invitee_tasks = {}
        for line in r9.stdout.splitlines():
            parts = line.split()
            if len(parts) >= 2 and parts[0] == "MEETING_ID":
                meeting_id = parts[1]
            if len(parts) >= 4 and parts[0] == "INVITEE":
                invitee_tasks[parts[1]] = parts[3]
        tb9 = wait_task(B_URL, invitee_tasks.get("beto", ""), {"completed"}, timeout=30)
        tc9 = wait_task(B_URL, invitee_tasks.get("caro", ""), {"failed"}, timeout=45)
        # El resultado de la reunión se calcula sobre el buzón del convocante:
        # hay que esperar a que los acuses de cierre sincronicen hasta A.
        wait_task(A_URL, invitee_tasks.get("beto", ""), {"completed"}, timeout=30)
        wait_task(A_URL, invitee_tasks.get("caro", ""), {"failed"}, timeout=30)
        dario_meeting = db_query(db_a, "SELECT COUNT(*) FROM tasks WHERE to_agent='dario' AND envelope_json LIKE ?",
                                 ("%" + (meeting_id or "---") + "%",))[0][0]
        ms = sh([FAKE, "meeting-status", "--node", A_URL, "--key", ana_key, "--agent", "ana",
                 "--meeting", meeting_id or ""])
        mres = json.loads(ms.stdout.split(" ", 2)[2]) if ms.stdout.startswith("HTTP 200") else {}
        att = {i["agent"]: i["attendance"] for i in mres.get("invitees", [])}
        ok = (sorted(invitee_tasks) == ["beto", "caro"] and dario_meeting == 0
              and tb9 and tb9["state"] == "completed" and tc9 and tc9["state"] == "failed"
              and att.get("beto") == "attended" and att.get("caro") == "absent")
        record("S9 reunión por etiqueta: solo los de la etiqueta, ausente registrado", ok,
               f"convocados={sorted(invitee_tasks)} dario_tareas_reunion={dario_meeting} beto={tb9 and tb9['state']} caro={tc9 and tc9['state']} asistencia={att}")

        # ---------- S10: non-member cannot publish or read the room ----------
        r10 = sh([FAKE, "send", "--node", B_URL, "--key", dario_key, "--agent", "dario",
                  "--to", "beto", "--intent", "aviso", "--idem", "s10-001",
                  "--payload", "intruso en la sala", "--room", "avisos"])
        t10 = None
        for line in r10.stdout.splitlines():
            if line.startswith("TASK_ID "):
                t10 = line.split()[1]
        row10 = db_query(db_b, "SELECT state FROM tasks WHERE task_id=?", (t10,))
        ev10 = db_query(db_b, "SELECT COUNT(*) FROM events WHERE task_id=? AND event='rejected' AND detail LIKE '%not a member%'", (t10,))[0][0]
        rh10 = sh([FAKE, "room-history", "--node", B_URL, "--key", dario_key, "--agent", "dario", "--room", "avisos"])
        denied10 = db_query(db_b, "SELECT COUNT(*) FROM events WHERE event='room_read_denied'")[0][0]
        ok = ("HTTP 403" in r10.stdout and row10 and row10[0][0] == "rejected" and ev10 == 1
              and rh10.stdout.startswith("HTTP 403") and denied10 >= 1)
        record("S10 no-miembro: no puede publicar ni leer la sala (rechazado y registrado)", ok,
               f"publicar: {r10.stdout.splitlines()[0] if r10.stdout else ''} fila={row10} eventos_rechazo={ev10} leer: {rh10.stdout.splitlines()[0] if rh10.stdout else ''} denegaciones_lectura={denied10}")

        # ---------- S11: killed mid-working -> lease expires -> reclaimed, one close ----------
        out, t11 = send(ana_key, "ana", "elias", "tarea_lenta", "s11-001",
                        payload="tarea larga inventada que muere a mitad")
        pid11 = 0
        deadline = time.time() + 25
        while time.time() < deadline:
            t = get_task(B_URL, t11) or {}
            rows = db_query(db_b, "SELECT launched_pid FROM tasks WHERE task_id=?", (t11,))
            if t.get("state") == "working" and rows and rows[0][0]:
                pid11 = rows[0][0]
                break
            time.sleep(0.4)
        killed = False
        if pid11:
            os.kill(pid11, signal.SIGKILL)
            killed = True
        tb11 = wait_task(B_URL, t11, {"completed"}, timeout=70)
        ta11 = wait_task(A_URL, t11, {"completed"}, timeout=30)
        requeue11 = db_query(db_b, "SELECT COUNT(*) FROM events WHERE task_id=? AND event='lease_expired_requeued'", (t11,))[0][0]
        launches11 = db_query(db_b, "SELECT COUNT(*) FROM events WHERE task_id=? AND event='launched'", (t11,))[0][0]
        close11 = db_query(db_b, "SELECT COUNT(*) FROM acks WHERE task_id=? AND kind='close'", (t11,))[0][0]
        ok = (killed and tb11 and tb11["state"] == "completed" and ta11 and ta11["state"] == "completed"
              and requeue11 >= 1 and launches11 == 2 and close11 == 1)
        record("S11 muerto a mitad de working: reserva caduca, reencola, otro proceso cierra una sola vez", ok,
               f"pid_muerto={pid11} B={tb11 and tb11['state']} A={ta11 and ta11['state']} reencolados={requeue11} lanzamientos={launches11} acuses_cierre={close11}")
    finally:
        for p in (pa, pb):
            try:
                p.terminate()
            except Exception:
                pass

    passed = sum(1 for _, ok in RESULTS if ok)
    print(f"\nRESUMEN: {passed}/{len(RESULTS)} escenarios en PASS")
    return 0 if passed == len(RESULTS) else 1


if __name__ == "__main__":
    sys.exit(main())
