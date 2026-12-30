// Command fakeagent is an INVENTED example agent used by the Phase-1 tests.
// It is not a real agent: it generates keys, sends signed envelopes through
// its home node, and — when launched by a node's wake template — claims its
// task over the MCP door, does trivial work and closes it. A "silent" mode
// never claims, to exercise the wake watchdog. All identities and data in
// the tests are invented (public repo: nothing real).
package main

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"time"

	"agentbotintercomm/internal/envelope"
)

func fatal(format string, args ...any) {
	fmt.Fprintf(os.Stderr, "fakeagent: "+format+"\n", args...)
	os.Exit(1)
}

func newUUID() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}

func loadPriv(path string) ed25519.PrivateKey {
	raw, err := os.ReadFile(path)
	if err != nil {
		fatal("read key: %v", err)
	}
	priv, err := envelope.DecodePriv(string(raw))
	if err != nil {
		fatal("decode key: %v", err)
	}
	return priv
}

func postJSON(url string, body any) (int, []byte) {
	raw, _ := json.Marshal(body)
	resp, err := http.Post(url, "application/json", bytes.NewReader(raw))
	if err != nil {
		fatal("post %s: %v", url, err)
	}
	defer resp.Body.Close()
	out, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, out
}

// --- MCP client (minimal) ----------------------------------------------------

var rpcID = 0

func mcpCall(nodeURL, method string, params any) map[string]any {
	rpcID++
	req := map[string]any{"jsonrpc": "2.0", "id": rpcID, "method": method, "params": params}
	_, out := postJSON(nodeURL+"/mcp", req)
	var resp map[string]any
	if err := json.Unmarshal(out, &resp); err != nil {
		fatal("mcp %s: bad response %s", method, out)
	}
	return resp
}

func mcpTool(nodeURL, tool string, args map[string]any) string {
	resp := mcpCall(nodeURL, "tools/call", map[string]any{"name": tool, "arguments": args})
	result, _ := resp["result"].(map[string]any)
	content, _ := result["content"].([]any)
	if len(content) == 0 {
		return fmt.Sprintf("no content in response: %v", resp)
	}
	first, _ := content[0].(map[string]any)
	text, _ := first["text"].(string)
	if isErr, _ := result["isError"].(bool); isErr {
		return "ERROR: " + text
	}
	return text
}

func mcpInit(nodeURL string) {
	mcpCall(nodeURL, "initialize", map[string]any{
		"protocolVersion": "2024-11-05",
		"capabilities":    map[string]any{},
		"clientInfo":      map[string]any{"name": "fakeagent", "version": "0.1.0"},
	})
}

// --- modes ---------------------------------------------------------------------

func modeKeygen(args []string) {
	var out, pubOut string
	for i := 0; i+1 < len(args); i += 2 {
		switch args[i] {
		case "--out":
			out = args[i+1]
		case "--pubout":
			pubOut = args[i+1]
		}
	}
	if out == "" {
		fatal("keygen needs --out")
	}
	pub, priv, err := envelope.GenerateKey()
	if err != nil {
		fatal("generate: %v", err)
	}
	if err := os.WriteFile(out, []byte(envelope.EncodeKey(priv)), 0o600); err != nil {
		fatal("write key: %v", err)
	}
	if pubOut != "" {
		if err := os.WriteFile(pubOut, []byte(envelope.EncodeKey(pub)), 0o644); err != nil {
			fatal("write pub: %v", err)
		}
	}
	fmt.Println(envelope.EncodeKey(pub))
}

type sendOpts struct {
	node, key, agent, to, intent, topic, payload, idem string
	classification, conv, replyTo, save                string
	seq, expiresSec                                    int
}

func parseSend(args []string) sendOpts {
	o := sendOpts{topic: "general", classification: "general", expiresSec: 3600, seq: 1}
	for i := 0; i+1 < len(args); i += 2 {
		switch args[i] {
		case "--node":
			o.node = args[i+1]
		case "--key":
			o.key = args[i+1]
		case "--agent":
			o.agent = args[i+1]
		case "--to":
			o.to = args[i+1]
		case "--intent":
			o.intent = args[i+1]
		case "--topic":
			o.topic = args[i+1]
		case "--payload":
			o.payload = args[i+1]
		case "--idem":
			o.idem = args[i+1]
		case "--classification":
			o.classification = args[i+1]
		case "--conv":
			o.conv = args[i+1]
		case "--reply-to":
			o.replyTo = args[i+1]
		case "--save":
			o.save = args[i+1]
		}
	}
	return o
}

func buildEnvelope(o sendOpts, priv ed25519.PrivateKey) *envelope.Envelope {
	now := time.Now().UTC()
	conv := o.conv
	if conv == "" {
		conv = newUUID()
	}
	e := &envelope.Envelope{
		TaskID:         newUUID(),
		IdempotencyKey: o.idem,
		From:           o.agent,
		To:             o.to,
		Intent:         o.intent,
		Topic:          o.topic,
		ConversationID: conv,
		Seq:            o.seq,
		InReplyTo:      o.replyTo,
		Payload:        o.payload,
		Classification: o.classification,
		CreatedAt:      now.Format(time.RFC3339),
		ExpiresAt:      now.Add(time.Duration(o.expiresSec) * time.Second).Format(time.RFC3339),
	}
	e.Sign(priv)
	return e
}

func modeSend(args []string) {
	o := parseSend(args)
	if o.node == "" || o.key == "" || o.agent == "" || o.to == "" || o.intent == "" || o.idem == "" {
		fatal("send needs --node --key --agent --to --intent --idem")
	}
	priv := loadPriv(o.key)
	e := buildEnvelope(o, priv)
	if o.save != "" {
		raw, _ := json.Marshal(e)
		if err := os.WriteFile(o.save, raw, 0o644); err != nil {
			fatal("save envelope: %v", err)
		}
	}
	status, out := postJSON(o.node+"/v1/local/send", e)
	fmt.Printf("HTTP %d %s\n", status, out)
	fmt.Printf("TASK_ID %s\n", e.TaskID)
}

func modeWorker(args []string) {
	var keyPath, mode, replyText string
	workMs := 300
	for i := 0; i+1 < len(args); i += 2 {
		switch args[i] {
		case "--key":
			keyPath = args[i+1]
		case "--mode":
			mode = args[i+1]
		case "--reply":
			replyText = args[i+1]
		}
	}
	taskID := os.Getenv("AIC_TASK_ID")
	agentID := os.Getenv("AIC_AGENT_ID")
	nodeURL := os.Getenv("AIC_NODE_URL")
	taskDir := os.Getenv("AIC_TASK_DIR")
	if taskID == "" || agentID == "" || nodeURL == "" || keyPath == "" {
		fatal("worker needs env AIC_TASK_ID/AIC_AGENT_ID/AIC_NODE_URL and --key")
	}
	if mode == "silent" {
		// Never claims: exercises the wake watchdog (SPEC §3.2 step 4).
		fmt.Printf("fakeagent %s: silent mode, task %s, never claiming\n", agentID, taskID)
		time.Sleep(5 * time.Minute)
		return
	}
	priv := loadPriv(keyPath)
	mcpInit(nodeURL)
	sig := envelope.AgentActionSignature(priv, "claim", taskID)
	out := mcpTool(nodeURL, "task_claim", map[string]any{
		"agent_id": agentID, "task_id": taskID, "signature": sig,
	})
	fmt.Printf("claim: %s\n", out)
	if len(out) >= 5 && out[:5] == "ERROR" {
		os.Exit(1)
	}
	time.Sleep(time.Duration(workMs) * time.Millisecond)
	sig = envelope.AgentActionSignature(priv, "renew", taskID)
	out = mcpTool(nodeURL, "task_renew", map[string]any{
		"agent_id": agentID, "task_id": taskID, "signature": sig,
	})
	fmt.Printf("renew: %s\n", out)
	result := "trabajo inventado completado para la tarea " + taskID
	sig = envelope.AgentActionSignature(priv, "close", taskID)
	out = mcpTool(nodeURL, "task_close", map[string]any{
		"agent_id": agentID, "task_id": taskID, "state": "completed",
		"result": result, "signature": sig,
	})
	fmt.Printf("close: %s\n", out)
	if len(out) >= 5 && out[:5] == "ERROR" {
		os.Exit(1)
	}
	// Optional reply envelope in the same conversation (§3.2 step 6).
	if replyText != "" && taskDir != "" {
		raw, err := os.ReadFile(taskDir + "/envelope.json")
		if err == nil {
			var orig envelope.Envelope
			if json.Unmarshal(raw, &orig) == nil {
				e := &envelope.Envelope{
					TaskID:         newUUID(),
					IdempotencyKey: "reply-" + taskID,
					From:           agentID,
					To:             orig.From,
					Intent:         "informar",
					Topic:          orig.Topic,
					ConversationID: orig.ConversationID,
					Seq:            orig.Seq + 1,
					InReplyTo:      orig.TaskID,
					Payload:        replyText,
					Classification: orig.Classification,
					CreatedAt:      time.Now().UTC().Format(time.RFC3339),
					ExpiresAt:      time.Now().UTC().Add(time.Hour).Format(time.RFC3339),
				}
				e.Sign(priv)
				status, body := postJSON(nodeURL+"/v1/local/send", e)
				fmt.Printf("reply send: HTTP %d %s\n", status, body)
			}
		}
	}
}

// modeMCPCall performs one signed MCP tool call (claim/renew/close) — used by
// the tests to prove, e.g., that no agent can move a human-gate task.
func modeMCPCall(args []string) {
	var nodeURL, keyPath, agentID, tool, taskID, state, result string
	for i := 0; i+1 < len(args); i += 2 {
		switch args[i] {
		case "--node":
			nodeURL = args[i+1]
		case "--key":
			keyPath = args[i+1]
		case "--agent":
			agentID = args[i+1]
		case "--tool":
			tool = args[i+1]
		case "--task":
			taskID = args[i+1]
		case "--state":
			state = args[i+1]
		case "--result":
			result = args[i+1]
		}
	}
	if nodeURL == "" || keyPath == "" || agentID == "" || tool == "" || taskID == "" {
		fatal("mcpcall needs --node --key --agent --tool --task")
	}
	priv := loadPriv(keyPath)
	action := map[string]string{"task_claim": "claim", "task_renew": "renew", "task_close": "close"}[tool]
	mcpInit(nodeURL)
	callArgs := map[string]any{
		"agent_id":  agentID,
		"task_id":   taskID,
		"signature": envelope.AgentActionSignature(priv, action, taskID),
	}
	if tool == "task_close" {
		callArgs["state"] = state
		callArgs["result"] = result
	}
	out := mcpTool(nodeURL, tool, callArgs)
	fmt.Printf("%s -> %s\n", tool, out)
}

func main() {
	if len(os.Args) < 2 {
		fatal("usage: fakeagent <keygen|send|worker|mcpcall> [flags]")
	}
	switch os.Args[1] {
	case "keygen":
		modeKeygen(os.Args[2:])
	case "send":
		modeSend(os.Args[2:])
	case "worker":
		modeWorker(os.Args[2:])
	case "mcpcall":
		modeMCPCall(os.Args[2:])
	default:
		fatal("unknown mode %q", os.Args[1])
	}
}
