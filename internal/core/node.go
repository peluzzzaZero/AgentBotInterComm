// Package core is the node: one process that is both sender and receiver
// (SPEC §1.1), with its persistent mailbox, the wake engine (§3), the
// permission wall (§5) and the offline outbox (§1.3).
package core

import (
	"bytes"
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"time"

	"agentbotintercomm/internal/envelope"
	"agentbotintercomm/internal/store"
)

// Node is a running node.
type Node struct {
	Cfg     *Config
	Store   *store.Store
	Struct  *Structure // Phase 2 data (rooms/meetings); nil disables both
	Priv    ed25519.PrivateKey
	Pub     ed25519.PublicKey
	client  *http.Client
	mu      sync.Mutex
	procs   map[string]*exec.Cmd // taskID -> launched process
	stopped chan struct{}
}

// New opens the store and loads the node key.
func New(cfg *Config) (*Node, error) {
	if err := os.MkdirAll(cfg.DataDir, 0o755); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(filepath.Join(cfg.DataDir, "tasklogs"), 0o755); err != nil {
		return nil, err
	}
	st, err := store.Open(cfg.DBPath)
	if err != nil {
		return nil, err
	}
	priv, pub, err := LoadOrCreateNodeKey(cfg.NodeKeyFile)
	if err != nil {
		return nil, err
	}
	structure, err := LoadStructure(cfg.StructureFile)
	if err != nil {
		return nil, err
	}
	return &Node{
		Cfg: cfg, Store: st, Struct: structure, Priv: priv, Pub: pub,
		client:  &http.Client{Timeout: 5 * time.Second},
		procs:   map[string]*exec.Cmd{},
		stopped: make(chan struct{}),
	}, nil
}

// Start launches the background loops: outbox delivery, wake engine, watchdog.
func (n *Node) Start() {
	go n.loop(n.outboxTick, 500*time.Millisecond)
	go n.loop(n.wakeTick, 400*time.Millisecond)
	go n.loop(n.watchdogTick, 500*time.Millisecond)
}

// Stop halts the background loops.
func (n *Node) Stop() { close(n.stopped) }

func (n *Node) loop(f func(), every time.Duration) {
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		select {
		case <-n.stopped:
			return
		case <-t.C:
			f()
		}
	}
}

// --- helpers ---------------------------------------------------------------

func nowStr() string { return time.Now().UTC().Format(time.RFC3339Nano) }

func (n *Node) event(actor, taskID, event, detail string) {
	_ = n.Store.Event(n.Cfg.NodeID, actor, taskID, event, detail)
}

func (n *Node) newAck(taskID, kind, state, result, reason string) *envelope.Ack {
	a := &envelope.Ack{
		AckID:     taskID + ":" + kind,
		TaskID:    taskID,
		Kind:      kind,
		SignerID:  n.Cfg.NodeID,
		IsNode:    true,
		State:     state,
		Result:    result,
		Reason:    reason,
		CreatedAt: nowStr(),
	}
	a.Sign(n.Priv)
	return a
}

// deliverAck stores an ack locally and, if the task came from / goes to
// another node, queues its sync through the outbox (SPEC §2.3, §1.2).
func (n *Node) deliverAck(a *envelope.Ack, targetNode string) {
	_ = n.Store.InsertAck(a, targetNode == "" || targetNode == n.Cfg.NodeID)
	if targetNode != "" && targetNode != n.Cfg.NodeID {
		raw, _ := json.Marshal(a)
		_ = n.Store.OutboxAdd("ack", a.AckID, targetNode, raw)
	}
}

// originNodeOf returns the home node of the envelope's sender agent.
func (n *Node) originNodeOf(e *envelope.Envelope) string {
	if a, ok := n.Cfg.Agent(e.From); ok {
		return a.Home
	}
	return ""
}

// destNodeOf returns the home node of the envelope's recipient agent.
func (n *Node) destNodeOf(e *envelope.Envelope) string {
	if a, ok := n.Cfg.Agent(e.To); ok {
		return a.Home
	}
	return ""
}

// structureViolation checks the Phase-2 rules for an envelope that names a
// room or a meeting (docs/ESTRUCTURAS-SALAS-REUNIONES.md §3–§4). It returns
// "" when the envelope may proceed, or the rejection reason. Envelopes
// without room/meeting always pass. The checks fail closed: with no
// structure loaded, rooms and meetings do not exist.
//   - Room: sender AND recipient must be members of the room.
//   - Meeting: the sender must hold a "puede-convocar-a" relation over the
//     recipient, or be the owner of its own home node.
func (n *Node) structureViolation(e *envelope.Envelope) string {
	if e.Room == "" && e.MeetingID == "" {
		return ""
	}
	if n.Struct == nil {
		return "no structure configured on this node"
	}
	if e.Room != "" {
		if _, ok := n.Struct.Room(e.Room); !ok {
			return "unknown room " + e.Room
		}
		if !n.Struct.IsMember(e.Room, e.From) {
			return "sender " + e.From + " is not a member of room " + e.Room
		}
		if !n.Struct.IsMember(e.Room, e.To) {
			return "recipient " + e.To + " is not a member of room " + e.Room
		}
	}
	if e.MeetingID != "" {
		if !n.Struct.CanConvoke(e.From, e.To) {
			home := ""
			if a, ok := n.Cfg.Agent(e.From); ok {
				home = a.Home
			}
			if home == "" || n.Struct.OwnerOf(home) != e.From {
				return "sender " + e.From + " may not convoke " + e.To + " (no puede-convocar-a relation, not a node owner)"
			}
		}
	}
	return ""
}

// --- receiving (REST door between nodes) ------------------------------------

// ReceiveResult is what ReceiveEnvelope returns to the transport layer.
type ReceiveResult struct {
	HTTPStatus int
	CustodyAck *envelope.Ack
	Reason     string
	Duplicate  bool
}

// ReceiveEnvelope validates and persists an envelope arriving from a peer
// node (or a local agent's direct delivery). Validation order (SPEC §3.2):
// signature -> expiry -> dedup -> permission -> classification -> human gate.
func (n *Node) ReceiveEnvelope(e *envelope.Envelope, fromNode string) ReceiveResult {
	// 1. Known sender + valid signature. Without this nothing is trusted.
	pub, ok := n.Cfg.AgentPub(e.From)
	if !ok {
		n.event("receiver", e.TaskID, "rejected", "unknown sender "+e.From)
		return ReceiveResult{HTTPStatus: 401, Reason: "unknown sender"}
	}
	if !e.Verify(pub) {
		n.event(e.From, e.TaskID, "rejected", "invalid signature")
		return ReceiveResult{HTTPStatus: 401, Reason: "invalid signature"}
	}
	// 2. Expiry.
	if e.Expired(time.Now().UTC()) {
		n.event(e.From, e.TaskID, "rejected", "expired")
		return ReceiveResult{HTTPStatus: 422, Reason: "expired"}
	}
	// 3. Deduplication: a repeated (from, idempotency_key) returns the
	// original custody ack and never creates a second task or launch (§2.4).
	if prev, err := n.Store.GetByIdempotency(e.From, e.IdempotencyKey); err == nil {
		// Exception: a local `submitted` copy with this very task_id is the
		// same-node delivery path, not a duplicate — let it fall through to
		// the promotion branch below.
		if !(prev.OriginNode == "" && prev.State == envelope.StateSubmitted && prev.Envelope.TaskID == e.TaskID) {
			ack, _ := n.Store.AckByKind(prev.Envelope.TaskID, envelope.AckCustody)
			n.event(e.From, e.TaskID, "duplicate_ignored", "original task "+prev.Envelope.TaskID)
			return ReceiveResult{HTTPStatus: 200, CustodyAck: ack, Duplicate: true}
		}
	}
	// 4. Permission to enqueue (deny by default, §5.2).
	if !n.Cfg.CanEnqueue(e.From, e.To, e.Intent, e.Topic) {
		_ = n.Store.InsertTask(e, envelope.StateRejected, fromNode)
		n.event(e.From, e.TaskID, "rejected", "no enqueue permission for intent "+e.Intent)
		return ReceiveResult{HTTPStatus: 403, Reason: "no enqueue permission"}
	}
	// Intent must exist in the local catalog.
	def, ok := n.Cfg.Intents[e.Intent]
	if !ok {
		_ = n.Store.InsertTask(e, envelope.StateRejected, fromNode)
		n.event(e.From, e.TaskID, "rejected", "intent not in catalog: "+e.Intent)
		return ReceiveResult{HTTPStatus: 403, Reason: "intent not in catalog"}
	}
	// 4b. Phase-2 structure rules (room membership / meeting convocation).
	if reason := n.structureViolation(e); reason != "" {
		_ = n.Store.InsertTask(e, envelope.StateRejected, fromNode)
		n.event(e.From, e.TaskID, "rejected", "structure: "+reason)
		return ReceiveResult{HTTPStatus: 403, Reason: "structure violation: " + reason}
	}
	// 5. Classification: solo-local never leaves the owner's machines; if it
	// arrived from another node it is rejected here (§5.4).
	if e.Classification == "solo-local" && fromNode != "" && fromNode != n.Cfg.NodeID {
		_ = n.Store.InsertTask(e, envelope.StateRejected, fromNode)
		n.event(e.From, e.TaskID, "rejected", "solo-local classification arrived from remote node "+fromNode)
		return ReceiveResult{HTTPStatus: 403, Reason: "classification violation"}
	}
	// Persist before acting (§3.2 step 1).
	state := envelope.StateQueued
	if def.Class == "human" {
		// 6. Human gate (§5.5): stored as awaiting-human, never woken,
		// never movable by an agent.
		state = envelope.StateAwaitingHuman
	}
	// Same-node delivery: LocalSend already persisted the origin copy as
	// `submitted`; promote that copy instead of inserting a second row.
	if existing, err := n.Store.GetTask(e.TaskID); err == nil && existing.OriginNode == "" {
		_ = n.Store.SetState(e.TaskID, state)
		if state == envelope.StateAwaitingHuman {
			n.event(e.From, e.TaskID, "awaiting_human", "human-gate class intent "+e.Intent)
		} else {
			n.event(e.From, e.TaskID, "custody", "local delivery, state "+state)
		}
		ack := n.newAck(e.TaskID, envelope.AckCustody, state, "", "")
		_ = n.Store.InsertAck(ack, true)
		return ReceiveResult{HTTPStatus: 200, CustodyAck: ack}
	}
	if err := n.Store.InsertTask(e, state, fromNode); err != nil {
		if errors.Is(err, store.ErrDuplicate) {
			ack, _ := n.Store.AckByKind(e.TaskID, envelope.AckCustody)
			return ReceiveResult{HTTPStatus: 200, CustodyAck: ack, Duplicate: true}
		}
		return ReceiveResult{HTTPStatus: 500, Reason: err.Error()}
	}
	if state == envelope.StateAwaitingHuman {
		n.event(e.From, e.TaskID, "awaiting_human", "human-gate class intent "+e.Intent)
	} else {
		n.event(e.From, e.TaskID, "custody", "persisted as "+state)
	}
	ack := n.newAck(e.TaskID, envelope.AckCustody, state, "", "")
	_ = n.Store.InsertAck(ack, true)
	return ReceiveResult{HTTPStatus: 200, CustodyAck: ack}
}

// --- local send door (an agent of this node submits work) --------------------

// LocalSend accepts an envelope signed by one of this node's own agents,
// persists the origin copy as `submitted` and queues delivery to the
// destination agent's home node through the outbox (§1.3).
func (n *Node) LocalSend(e *envelope.Envelope) (int, string) {
	pub, ok := n.Cfg.AgentPub(e.From)
	if !ok || !e.Verify(pub) {
		return 401, "invalid signature or unknown sender"
	}
	if from, ok := n.Cfg.Agent(e.From); !ok || from.Home != n.Cfg.NodeID {
		return 403, "sender is not an agent of this node"
	}
	if e.Expired(time.Now().UTC()) {
		return 422, "expired"
	}
	// Phase-2 structure rules, enforced at the origin too so a bad room
	// publication or meeting convocation is refused and recorded here,
	// before anything leaves the node.
	if reason := n.structureViolation(e); reason != "" {
		_ = n.Store.InsertTask(e, envelope.StateRejected, "")
		n.event(e.From, e.TaskID, "rejected", "structure: "+reason)
		return 403, "structure violation: " + reason
	}
	// Classification: solo-local may not be routed to a remote node (§5.4).
	dest := n.destNodeOf(e)
	if e.Classification == "solo-local" && dest != "" && dest != n.Cfg.NodeID {
		_ = n.Store.InsertTask(e, envelope.StateRejected, "")
		n.event(e.From, e.TaskID, "rejected", "solo-local classification with remote destination")
		return 403, "classification violation: solo-local to remote node"
	}
	if dest == "" {
		return 404, "recipient agent not registered"
	}
	if err := n.Store.InsertTask(e, envelope.StateSubmitted, ""); err != nil {
		if errors.Is(err, store.ErrDuplicate) {
			return 200, "duplicate: already submitted"
		}
		return 500, err.Error()
	}
	n.event(e.From, e.TaskID, "submitted", "local send towards node "+dest)
	if dest == n.Cfg.NodeID {
		// Same-node delivery goes through the very same receive path.
		res := n.ReceiveEnvelope(e, n.Cfg.NodeID)
		if res.CustodyAck != nil {
			_ = n.Store.InsertAck(res.CustodyAck, true)
		}
		return 200, "delivered locally"
	}
	raw, _ := json.Marshal(e)
	if err := n.Store.OutboxAdd("envelope", e.TaskID, dest, raw); err != nil {
		return 500, err.Error()
	}
	return 202, "queued in outbox for node " + dest
}

// --- ack sync (REST door) ----------------------------------------------------

// ReceiveAck accepts an ack pushed by a peer node, verifies the issuing
// node's signature and applies it to the local copy of the task.
func (n *Node) ReceiveAck(a *envelope.Ack) (int, string) {
	pub, ok := n.Cfg.NodePub(a.SignerID)
	if !ok || !a.Verify(pub) {
		n.event("receiver", a.TaskID, "ack_rejected", "invalid ack signature from "+a.SignerID)
		return 401, "invalid ack signature"
	}
	tr, err := n.Store.GetTask(a.TaskID)
	if err != nil {
		return 404, "unknown task"
	}
	_ = n.Store.InsertAck(a, true)
	switch a.Kind {
	case envelope.AckCustody:
		if tr.State == envelope.StateSubmitted {
			_ = n.Store.SetState(a.TaskID, a.State)
		}
		n.event(a.SignerID, a.TaskID, "ack_custody_synced", "remote state "+a.State)
	case envelope.AckClaim:
		_ = n.Store.SetState(a.TaskID, envelope.StateWorking)
		n.event(a.SignerID, a.TaskID, "ack_claim_synced", "claimed by "+tr.Envelope.To)
	case envelope.AckClose:
		_ = n.Store.SetState(a.TaskID, a.State)
		n.event(a.SignerID, a.TaskID, "ack_close_synced", "closed as "+a.State+" result="+a.Result)
	}
	return 200, "ack applied"
}

// --- agent door (MCP + REST mirror): claim / renew / close -------------------

// ClaimTask is the mandatory claim of §3.2 step 4. The caller must be the
// addressed agent and must sign the action with its own key.
func (n *Node) ClaimTask(agentID, taskID, sigB64 string) (int, string) {
	pub, ok := n.Cfg.AgentPub(agentID)
	if !ok || !envelope.VerifyAgentAction(pub, "claim", taskID, sigB64) {
		return 401, "invalid claim signature"
	}
	tr, err := n.Store.GetTask(taskID)
	if err != nil {
		return 404, "unknown task"
	}
	if tr.Envelope.To != agentID {
		return 403, "task is addressed to another agent"
	}
	if tr.State == envelope.StateAwaitingHuman {
		return 403, "task is at the human gate; no agent may move it"
	}
	if tr.State != envelope.StateQueued {
		return 409, "task is not queued (state=" + tr.State + ")"
	}
	// Slot limit (§3.3).
	if reg, ok := n.Cfg.Agent(agentID); ok && reg.Slots > 0 {
		if cnt, _ := n.Store.WorkingCount(agentID); cnt >= reg.Slots {
			return 429, "slot limit reached"
		}
	}
	lease := time.Now().UTC().Add(time.Duration(n.Cfg.LeaseSec) * time.Second)
	if err := n.Store.SetClaim(taskID, agentID, lease); err != nil {
		return 500, err.Error()
	}
	_ = n.Store.SetState(taskID, envelope.StateWorking)
	n.event(agentID, taskID, "claimed", "lease until "+lease.Format(time.RFC3339))
	ack := n.newAck(taskID, envelope.AckClaim, envelope.StateWorking, "", "")
	n.deliverAck(ack, n.originNodeOf(&tr.Envelope))
	return 200, "claimed"
}

// RenewTask extends the claim lease (§3.2 step 5).
func (n *Node) RenewTask(agentID, taskID, sigB64 string) (int, string) {
	pub, ok := n.Cfg.AgentPub(agentID)
	if !ok || !envelope.VerifyAgentAction(pub, "renew", taskID, sigB64) {
		return 401, "invalid renew signature"
	}
	claimant, _, has, err := n.Store.GetClaim(taskID)
	if err != nil || !has || claimant != agentID {
		return 409, "no live claim by this agent"
	}
	lease := time.Now().UTC().Add(time.Duration(n.Cfg.LeaseSec) * time.Second)
	if err := n.Store.SetClaim(taskID, agentID, lease); err != nil {
		return 500, err.Error()
	}
	return 200, "renewed"
}

// CloseTask closes a task in a terminal state with a result (§3.2 step 6)
// and emits the persistent close ack towards the origin node.
func (n *Node) CloseTask(agentID, taskID, finalState, result, sigB64 string) (int, string) {
	pub, ok := n.Cfg.AgentPub(agentID)
	if !ok || !envelope.VerifyAgentAction(pub, "close", taskID, sigB64) {
		return 401, "invalid close signature"
	}
	tr, err := n.Store.GetTask(taskID)
	if err != nil {
		return 404, "unknown task"
	}
	if tr.State == envelope.StateAwaitingHuman {
		return 403, "task is at the human gate; no agent may move it"
	}
	if tr.State != envelope.StateWorking {
		return 409, "task is not working (state=" + tr.State + ")"
	}
	claimant, _, has, _ := n.Store.GetClaim(taskID)
	if !has || claimant != agentID {
		return 409, "no live claim by this agent"
	}
	if finalState != envelope.StateCompleted && finalState != envelope.StateFailed {
		return 400, "final state must be completed or failed"
	}
	_ = n.Store.DeleteClaim(taskID)
	_ = n.Store.SetState(taskID, finalState)
	n.event(agentID, taskID, "closed", finalState+" result="+result)
	ack := n.newAck(taskID, envelope.AckClose, finalState, result, "")
	n.deliverAck(ack, n.originNodeOf(&tr.Envelope))
	return 200, "closed"
}

// --- wake engine (§3) ---------------------------------------------------------

// wakeTick launches processes for queued tasks addressed to local agents
// when a wake permission and a fixed local template exist.
func (n *Node) wakeTick() {
	queued, err := n.Store.ListTasksByState(envelope.StateQueued)
	if err != nil {
		return
	}
	for _, tr := range queued {
		e := &tr.Envelope
		reg, ok := n.Cfg.Agent(e.To)
		if !ok || reg.Home != n.Cfg.NodeID {
			continue // not a local agent
		}
		if tr.LaunchedPID != 0 {
			continue // a launch is already in flight for this task
		}
		if tr.WakeAttempts >= n.Cfg.MaxWakeAttempts {
			continue // watchdog will fail it / already handled
		}
		if !n.Cfg.CanWake(e.From, e.To, e.Intent, e.Topic) {
			continue // enqueue without wake: it waits in queue (§5.2)
		}
		tmpls, ok := n.Cfg.Templates[e.To]
		if !ok {
			continue
		}
		tmpl, ok := tmpls[e.Intent]
		if !ok {
			continue
		}
		if reg.Slots > 0 {
			if cnt, _ := n.Store.WorkingCount(e.To); cnt >= reg.Slots {
				continue
			}
		}
		n.launch(tr, tmpl)
	}
}

// launch starts the fixed template for a task. Program and args come ONLY
// from local config (§3.1); the task is handed over by identifier via the
// environment and an isolated task directory — never interpolated.
func (n *Node) launch(tr *store.TaskRow, tmpl Template) {
	e := &tr.Envelope
	taskDir := filepath.Join(n.Cfg.DataDir, "taskdirs", e.TaskID)
	_ = os.MkdirAll(taskDir, 0o755)
	raw, _ := json.Marshal(e)
	_ = os.WriteFile(filepath.Join(taskDir, "envelope.json"), raw, 0o600)

	logPath := filepath.Join(n.Cfg.DataDir, "tasklogs", e.TaskID+".log")
	logFile, err := os.Create(logPath)
	if err != nil {
		n.event("waker", e.TaskID, "wake_launch_error", err.Error())
		return
	}
	cmd := exec.Command(tmpl.Program, tmpl.Args...) // no shell, ever (§3.1)
	cmd.Dir = taskDir
	cmd.Stdout = logFile
	cmd.Stderr = logFile
	cmd.Env = append(os.Environ(),
		"AIC_TASK_ID="+e.TaskID,
		"AIC_AGENT_ID="+e.To,
		"AIC_NODE_URL=http://"+n.Cfg.Listen,
		"AIC_TASK_DIR="+taskDir,
	)
	if err := cmd.Start(); err != nil {
		_ = logFile.Close()
		n.event("waker", e.TaskID, "wake_launch_error", err.Error())
		return
	}
	_ = n.Store.SetLaunch(e.TaskID, cmd.Process.Pid)
	n.event("waker", e.TaskID, "launched", fmt.Sprintf("pid=%d program=%s", cmd.Process.Pid, tmpl.Program))
	n.mu.Lock()
	n.procs[e.TaskID] = cmd
	n.mu.Unlock()
	go func() {
		_ = cmd.Wait()
		_ = logFile.Close()
	}()
}

// watchdogTick enforces the claim window (§3.2 step 4) and claim leases
// (§3.2 step 5, §2.4).
func (n *Node) watchdogTick() {
	now := time.Now().UTC()
	// Launched but never claimed within the claim window: wake failed,
	// the task returns to the queue and the fact is recorded.
	queued, _ := n.Store.ListTasksByState(envelope.StateQueued)
	for _, tr := range queued {
		if tr.LaunchedPID == 0 || tr.LaunchedAt.IsZero() {
			continue
		}
		if now.Sub(tr.LaunchedAt) < time.Duration(n.Cfg.ClaimWindowSec)*time.Second {
			continue
		}
		n.killProc(tr.Envelope.TaskID)
		_ = n.Store.ClearLaunch(tr.Envelope.TaskID)
		if tr.WakeAttempts >= n.Cfg.MaxWakeAttempts {
			_ = n.Store.SetState(tr.Envelope.TaskID, envelope.StateFailed)
			n.event("watchdog", tr.Envelope.TaskID, "wake_failed_final",
				fmt.Sprintf("no claim after %d attempts", tr.WakeAttempts))
			ack := n.newAck(tr.Envelope.TaskID, envelope.AckClose, envelope.StateFailed, "", "wake failed: process never claimed")
			n.deliverAck(ack, n.originNodeOf(&tr.Envelope))
		} else {
			n.event("watchdog", tr.Envelope.TaskID, "wake_failed_no_claim",
				fmt.Sprintf("attempt %d: process did not claim within %ds; task returned to queue", tr.WakeAttempts, n.Cfg.ClaimWindowSec))
		}
	}
	// Working tasks whose lease expired: process presumed dead (§2.4).
	working, _ := n.Store.ListTasksByState(envelope.StateWorking)
	for _, tr := range working {
		_, lease, has, err := n.Store.GetClaim(tr.Envelope.TaskID)
		if err != nil || !has {
			continue
		}
		if now.Before(lease) {
			continue
		}
		_ = n.Store.DeleteClaim(tr.Envelope.TaskID)
		// The process is presumed dead: clear its launch record so the
		// wake engine can relaunch the task cleanly (it did claim once;
		// it must not be mistaken for a process that never claimed).
		_ = n.Store.ClearLaunch(tr.Envelope.TaskID)
		def := n.Cfg.Intents[tr.Envelope.Intent]
		if def.RetrySafe {
			_ = n.Store.SetState(tr.Envelope.TaskID, envelope.StateQueued)
			n.event("watchdog", tr.Envelope.TaskID, "lease_expired_requeued", "intent is retry-safe")
		} else {
			_ = n.Store.SetState(tr.Envelope.TaskID, envelope.StateFailed)
			n.event("watchdog", tr.Envelope.TaskID, "lease_expired_failed", "intent is not retry-safe")
			ack := n.newAck(tr.Envelope.TaskID, envelope.AckClose, envelope.StateFailed, "", "lease expired")
			n.deliverAck(ack, n.originNodeOf(&tr.Envelope))
		}
	}
}

func (n *Node) killProc(taskID string) {
	n.mu.Lock()
	cmd := n.procs[taskID]
	delete(n.procs, taskID)
	n.mu.Unlock()
	if cmd != nil && cmd.Process != nil {
		_ = cmd.Process.Kill()
	}
}

// --- outbox worker (§1.3) ------------------------------------------------------

func (n *Node) outboxTick() {
	items, err := n.Store.OutboxDue()
	if err != nil {
		return
	}
	for _, it := range items {
		base, ok := n.Cfg.Peers[it.TargetNode]
		if !ok {
			_ = n.Store.OutboxRetry(it.ID, it.Attempts)
			continue
		}
		var path string
		body := it.Body
		switch it.Kind {
		case "envelope":
			path = "/v1/envelopes"
			// Wrap so the receiver knows which node is delivering (§5.4
			// classification checks depend on the source node).
			wrapped, _ := json.Marshal(map[string]any{
				"envelope":    json.RawMessage(it.Body),
				"source_node": n.Cfg.NodeID,
			})
			body = wrapped
		case "ack":
			path = "/v1/acks"
		default:
			_ = n.Store.OutboxDone(it.ID)
			continue
		}
		status, respBody, err := n.postJSON(base+path, body)
		if err != nil || status >= 300 {
			_ = n.Store.OutboxRetry(it.ID, it.Attempts)
			continue
		}
		_ = n.Store.OutboxDone(it.ID)
		if it.Kind == "envelope" {
			// The response carries the custody ack: persist and apply it.
			var wrap struct {
				Ack *envelope.Ack `json:"ack"`
			}
			if err := json.Unmarshal(respBody, &wrap); err == nil && wrap.Ack != nil {
				if pub, ok := n.Cfg.NodePub(wrap.Ack.SignerID); ok && wrap.Ack.Verify(pub) {
					_ = n.Store.InsertAck(wrap.Ack, true)
					if tr, err := n.Store.GetTask(it.RefID); err == nil && tr.State == envelope.StateSubmitted {
						_ = n.Store.SetState(it.RefID, wrap.Ack.State)
					}
					n.event(wrap.Ack.SignerID, it.RefID, "ack_custody_received", "remote state "+wrap.Ack.State)
				}
			}
		}
		if it.Kind == "ack" {
			_ = n.Store.MarkAckDelivered(it.RefID)
		}
	}
}

func (n *Node) postJSON(url string, body []byte) (int, []byte, error) {
	req, err := http.NewRequest(http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return 0, nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := n.client.Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer resp.Body.Close()
	out, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	return resp.StatusCode, out, nil
}
