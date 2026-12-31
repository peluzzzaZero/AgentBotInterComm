// Package httpapi exposes the node's doors (SPEC §4): REST between nodes
// and for scripts, and the local MCP door an agent uses to claim its tasks.
// Both doors are thin adapters over the same core; neither keeps state.
package httpapi

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"

	"agentbotintercomm/internal/core"
	"agentbotintercomm/internal/envelope"
)

// Server is the HTTP door of one node.
type Server struct {
	Node *core.Node
	Mux  *http.ServeMux
}

// New builds the HTTP handler for a node.
func New(n *core.Node) *Server {
	s := &Server{Node: n, Mux: http.NewServeMux()}
	s.Mux.HandleFunc("/v1/envelopes", s.handleEnvelopes)  // peer nodes deliver here
	s.Mux.HandleFunc("/v1/acks", s.handleAcks)            // peer nodes sync acks here
	s.Mux.HandleFunc("/v1/local/send", s.handleLocalSend) // own agents submit work
	s.Mux.HandleFunc("/v1/tasks/", s.handleTask)          // inspection: state, acks, events
	s.Mux.HandleFunc("/v1/agents/", s.handleInbox)        // REST mirror of the agent door
	s.Mux.HandleFunc("/v1/rooms/", s.handleRoom)          // Phase 2: room history (members only, signed)
	s.Mux.HandleFunc("/v1/meetings/", s.handleMeeting)    // Phase 2: meeting result (participants only, signed)
	s.Mux.HandleFunc("/v1/structure", s.handleStructure)  // Phase 2: roster view (read-only)
	s.Mux.HandleFunc("/mcp", s.handleMCP)                 // local MCP door (§4)
	s.Mux.HandleFunc("/healthz", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 200, map[string]string{"node": n.Cfg.NodeID, "status": "ok"})
	})
	return s
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func readBody(r *http.Request) ([]byte, error) {
	return io.ReadAll(io.LimitReader(r.Body, 4<<20))
}

// --- node-to-node REST -------------------------------------------------------

func (s *Server) handleEnvelopes(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, 405, map[string]string{"error": "method not allowed"})
		return
	}
	raw, err := readBody(r)
	if err != nil {
		writeJSON(w, 400, map[string]string{"error": "bad body"})
		return
	}
	var wrap struct {
		Envelope   *envelope.Envelope `json:"envelope"`
		SourceNode string             `json:"source_node"`
	}
	// Accept both the wrapped form and a bare envelope.
	var e envelope.Envelope
	if err := json.Unmarshal(raw, &wrap); err == nil && wrap.Envelope != nil {
		e = *wrap.Envelope
	} else if err := json.Unmarshal(raw, &e); err != nil {
		writeJSON(w, 400, map[string]string{"error": "bad envelope json"})
		return
	}
	res := s.Node.ReceiveEnvelope(&e, wrap.SourceNode)
	resp := map[string]any{"task_id": e.TaskID}
	if res.Duplicate {
		resp["duplicate"] = true
	}
	if res.CustodyAck != nil {
		resp["ack"] = res.CustodyAck
	}
	if res.Reason != "" {
		resp["reason"] = res.Reason
	}
	writeJSON(w, res.HTTPStatus, resp)
}

func (s *Server) handleAcks(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, 405, map[string]string{"error": "method not allowed"})
		return
	}
	raw, err := readBody(r)
	if err != nil {
		writeJSON(w, 400, map[string]string{"error": "bad body"})
		return
	}
	var a envelope.Ack
	if err := json.Unmarshal(raw, &a); err != nil {
		writeJSON(w, 400, map[string]string{"error": "bad ack json"})
		return
	}
	status, msg := s.Node.ReceiveAck(&a)
	writeJSON(w, status, map[string]string{"result": msg})
}

func (s *Server) handleLocalSend(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, 405, map[string]string{"error": "method not allowed"})
		return
	}
	raw, err := readBody(r)
	if err != nil {
		writeJSON(w, 400, map[string]string{"error": "bad body"})
		return
	}
	var e envelope.Envelope
	if err := json.Unmarshal(raw, &e); err != nil {
		writeJSON(w, 400, map[string]string{"error": "bad envelope json"})
		return
	}
	status, msg := s.Node.LocalSend(&e)
	writeJSON(w, status, map[string]string{"task_id": e.TaskID, "result": msg})
}

// --- inspection ---------------------------------------------------------------

func (s *Server) handleTask(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimPrefix(r.URL.Path, "/v1/tasks/")
	tr, err := s.Node.Store.GetTask(id)
	if err != nil {
		writeJSON(w, 404, map[string]string{"error": "unknown task"})
		return
	}
	acks, _ := s.Node.Store.AcksForTask(id)
	events, _ := s.Node.Store.EventsForTask(id)
	writeJSON(w, 200, map[string]any{
		"task_id": id, "state": tr.State, "envelope": tr.Envelope,
		"wake_attempts": tr.WakeAttempts, "acks": acks, "events": events,
	})
}

func (s *Server) handleInbox(w http.ResponseWriter, r *http.Request) {
	// /v1/agents/{id}/inbox
	parts := strings.Split(strings.Trim(r.URL.Path, "/"), "/")
	if len(parts) != 4 || parts[3] != "inbox" {
		writeJSON(w, 404, map[string]string{"error": "not found"})
		return
	}
	tasks, err := s.Node.Store.Inbox(parts[2])
	if err != nil {
		writeJSON(w, 500, map[string]string{"error": err.Error()})
		return
	}
	var out []map[string]any
	for _, tr := range tasks {
		out = append(out, map[string]any{
			"task_id": tr.Envelope.TaskID, "state": tr.State, "envelope": tr.Envelope,
		})
	}
	writeJSON(w, 200, map[string]any{"agent": parts[2], "tasks": out})
}

// --- Phase 2 views -----------------------------------------------------------

func (s *Server) handleRoom(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeJSON(w, 405, map[string]string{"error": "method not allowed"})
		return
	}
	name := strings.TrimPrefix(r.URL.Path, "/v1/rooms/")
	q := r.URL.Query()
	status, msgs, msg := s.Node.RoomHistory(name, q.Get("agent"), q.Get("signature"))
	if status != 200 {
		writeJSON(w, status, map[string]string{"error": msg})
		return
	}
	writeJSON(w, 200, map[string]any{"room": name, "messages": msgs})
}

func (s *Server) handleMeeting(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeJSON(w, 405, map[string]string{"error": "method not allowed"})
		return
	}
	id := strings.TrimPrefix(r.URL.Path, "/v1/meetings/")
	q := r.URL.Query()
	status, res, msg := s.Node.MeetingStatus(id, q.Get("agent"), q.Get("signature"))
	if status != 200 {
		writeJSON(w, status, map[string]string{"error": msg})
		return
	}
	writeJSON(w, 200, res)
}

func (s *Server) handleStructure(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeJSON(w, 405, map[string]string{"error": "method not allowed"})
		return
	}
	status, view, msg := s.Node.RosterView()
	if status != 200 {
		writeJSON(w, status, map[string]string{"error": msg})
		return
	}
	writeJSON(w, 200, view)
}

// --- MCP door (minimal JSON-RPC subset, SPEC §4) ------------------------------
//
// Implements the MCP handshake and tools/call for exactly four tools:
// inbox_list, task_claim, task_renew, task_close. Every mutating call must
// carry the agent's Ed25519 action signature (see envelope.AgentActionSignature).

type rpcRequest struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params"`
}

type rpcResponse struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Result  any             `json:"result,omitempty"`
	Error   *rpcError       `json:"error,omitempty"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

var mcpTools = []map[string]any{
	{
		"name":        "inbox_list",
		"description": "List this agent's queued tasks on its home node.",
		"inputSchema": map[string]any{
			"type": "object",
			"properties": map[string]any{
				"agent_id": map[string]any{"type": "string"},
			},
			"required": []string{"agent_id"},
		},
	},
	{
		"name":        "task_claim",
		"description": "Claim a queued task (mandatory after a wake launch). Requires the agent's signature over the action.",
		"inputSchema": map[string]any{
			"type": "object",
			"properties": map[string]any{
				"agent_id":  map[string]any{"type": "string"},
				"task_id":   map[string]any{"type": "string"},
				"signature": map[string]any{"type": "string"},
			},
			"required": []string{"agent_id", "task_id", "signature"},
		},
	},
	{
		"name":        "task_renew",
		"description": "Renew the claim lease of a working task.",
		"inputSchema": map[string]any{
			"type": "object",
			"properties": map[string]any{
				"agent_id":  map[string]any{"type": "string"},
				"task_id":   map[string]any{"type": "string"},
				"signature": map[string]any{"type": "string"},
			},
			"required": []string{"agent_id", "task_id", "signature"},
		},
	},
	{
		"name":        "task_close",
		"description": "Close a working task as completed or failed, with a result.",
		"inputSchema": map[string]any{
			"type": "object",
			"properties": map[string]any{
				"agent_id":  map[string]any{"type": "string"},
				"task_id":   map[string]any{"type": "string"},
				"state":     map[string]any{"type": "string", "enum": []string{"completed", "failed"}},
				"result":    map[string]any{"type": "string"},
				"signature": map[string]any{"type": "string"},
			},
			"required": []string{"agent_id", "task_id", "state", "signature"},
		},
	},
}

func (s *Server) handleMCP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, 405, map[string]string{"error": "method not allowed"})
		return
	}
	raw, err := readBody(r)
	if err != nil {
		writeJSON(w, 400, map[string]string{"error": "bad body"})
		return
	}
	var req rpcRequest
	if err := json.Unmarshal(raw, &req); err != nil {
		writeJSON(w, 400, rpcResponse{JSONRPC: "2.0", Error: &rpcError{Code: -32700, Message: "parse error"}})
		return
	}
	// Notifications have no id and get no response body.
	if len(req.ID) == 0 || string(req.ID) == "null" {
		w.WriteHeader(202)
		return
	}
	resp := rpcResponse{JSONRPC: "2.0", ID: req.ID}
	switch req.Method {
	case "initialize":
		resp.Result = map[string]any{
			"protocolVersion": "2024-11-05",
			"capabilities":    map[string]any{"tools": map[string]any{}},
			"serverInfo":      map[string]any{"name": "agentbotintercomm-node", "version": "0.1.0"},
		}
	case "ping":
		resp.Result = map[string]any{}
	case "tools/list":
		resp.Result = map[string]any{"tools": mcpTools}
	case "tools/call":
		var p struct {
			Name      string         `json:"name"`
			Arguments map[string]any `json:"arguments"`
		}
		if err := json.Unmarshal(req.Params, &p); err != nil {
			resp.Error = &rpcError{Code: -32602, Message: "invalid params"}
			break
		}
		text, isErr := s.callTool(p.Name, p.Arguments)
		resp.Result = map[string]any{
			"content": []map[string]any{{"type": "text", "text": text}},
			"isError": isErr,
		}
	default:
		resp.Error = &rpcError{Code: -32601, Message: "method not found: " + req.Method}
	}
	writeJSON(w, 200, resp)
}

func argStr(args map[string]any, key string) string {
	if v, ok := args[key].(string); ok {
		return v
	}
	return ""
}

func (s *Server) callTool(name string, args map[string]any) (string, bool) {
	n := s.Node
	switch name {
	case "inbox_list":
		agentID := argStr(args, "agent_id")
		tasks, err := n.Store.Inbox(agentID)
		if err != nil {
			return err.Error(), true
		}
		var lines []string
		for _, tr := range tasks {
			lines = append(lines, tr.Envelope.TaskID+" "+tr.State+" intent="+tr.Envelope.Intent+" from="+tr.Envelope.From)
		}
		if len(lines) == 0 {
			return "inbox empty", false
		}
		return strings.Join(lines, "\n"), false
	case "task_claim":
		status, msg := n.ClaimTask(argStr(args, "agent_id"), argStr(args, "task_id"), argStr(args, "signature"))
		return msg, status >= 300
	case "task_renew":
		status, msg := n.RenewTask(argStr(args, "agent_id"), argStr(args, "task_id"), argStr(args, "signature"))
		return msg, status >= 300
	case "task_close":
		status, msg := n.CloseTask(argStr(args, "agent_id"), argStr(args, "task_id"),
			argStr(args, "state"), argStr(args, "result"), argStr(args, "signature"))
		return msg, status >= 300
	}
	return "unknown tool: " + name, true
}
