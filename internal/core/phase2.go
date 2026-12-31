package core

import (
	"net/http"

	"agentbotintercomm/internal/envelope"
	"agentbotintercomm/internal/store"
)

// Phase-2 read views (docs/ESTRUCTURAS-SALAS-REUNIONES.md §3–§5). All of
// them are reconstructions over the local mailbox: a room's history is the
// set of fan-out tasks this node holds, a meeting's result is the set of
// its invitee tasks and their audit events. No new tables. Reads are
// signed by the requesting agent, like every other agent action.

// verifyRead checks an agent action signature for a read view.
func (n *Node) verifyRead(agentID, action, subject, sigB64 string) bool {
	pub, ok := n.Cfg.AgentPub(agentID)
	return ok && envelope.VerifyAgentAction(pub, action, subject, sigB64)
}

// RoomMessage is one entry of a room history.
type RoomMessage struct {
	TaskID  string `json:"task_id"`
	From    string `json:"from"`
	To      string `json:"to"`
	State   string `json:"state"`
	Payload string `json:"payload"`
}

// RoomHistory returns the messages of a room held by this node. Only a
// member of the room may read it (§3: a non-member cannot read a room).
func (n *Node) RoomHistory(room, agentID, sigB64 string) (int, []RoomMessage, string) {
	if n.Struct == nil {
		return 404, nil, "no structure configured on this node"
	}
	if _, ok := n.Struct.Room(room); !ok {
		return 404, nil, "unknown room " + room
	}
	if !n.Struct.IsMember(room, agentID) {
		n.event(agentID, "", "room_read_denied", "not a member of room "+room)
		return 403, nil, "agent is not a member of room " + room
	}
	if !n.verifyRead(agentID, "room_read", room, sigB64) {
		return 401, nil, "invalid read signature"
	}
	tasks, err := n.Store.AllTasks()
	if err != nil {
		return 500, nil, err.Error()
	}
	var out []RoomMessage
	for _, tr := range tasks {
		if tr.Envelope.Room == room {
			out = append(out, RoomMessage{
				TaskID: tr.Envelope.TaskID, From: tr.Envelope.From,
				To: tr.Envelope.To, State: tr.State, Payload: tr.Envelope.Payload,
			})
		}
	}
	return 200, out, ""
}

// InviteeStatus is one invitee's outcome inside a meeting.
type InviteeStatus struct {
	Agent      string `json:"agent"`
	TaskID     string `json:"task_id"`
	State      string `json:"state"`
	Attendance string `json:"attendance"` // attended | absent | invited | awaiting-human
}

// MeetingResult is the computed result of a meeting (§4): who was invited,
// what state each invitee's task reached, and who counts as absent — an
// invitee whose wake failed (the process never claimed within its window,
// or exhausted its attempts) is recorded as absent, never silently
// replaced.
type MeetingResult struct {
	MeetingID string          `json:"meeting_id"`
	Convener  string          `json:"convener"`
	Invitees  []InviteeStatus `json:"invitees"`
}

// MeetingStatus computes a meeting's result from the local mailbox. Only a
// participant (the convener or an invitee) may read it.
func (n *Node) MeetingStatus(meetingID, agentID, sigB64 string) (int, *MeetingResult, string) {
	if n.Struct == nil {
		return 404, nil, "no structure configured on this node"
	}
	tasks, err := n.Store.AllTasks()
	if err != nil {
		return 500, nil, err.Error()
	}
	var mine []*store.TaskRow
	for _, tr := range tasks {
		if tr.Envelope.MeetingID == meetingID {
			mine = append(mine, tr)
		}
	}
	if len(mine) == 0 {
		return 404, nil, "unknown meeting " + meetingID
	}
	convener := mine[0].Envelope.From
	participant := agentID == convener
	for _, tr := range mine {
		if tr.Envelope.To == agentID {
			participant = true
		}
	}
	if !participant {
		n.event(agentID, "", "meeting_read_denied", "not a participant of meeting "+meetingID)
		return 403, nil, "agent is not a participant of this meeting"
	}
	if !n.verifyRead(agentID, "meeting_read", meetingID, sigB64) {
		return 401, nil, "invalid read signature"
	}
	res := &MeetingResult{MeetingID: meetingID, Convener: convener}
	for _, tr := range mine {
		st := InviteeStatus{Agent: tr.Envelope.To, TaskID: tr.Envelope.TaskID, State: tr.State}
		switch tr.State {
		case envelope.StateCompleted, envelope.StateWorking:
			st.Attendance = "attended"
		case envelope.StateAwaitingHuman:
			st.Attendance = "awaiting-human"
		case envelope.StateFailed, envelope.StateQueued:
			// Absent if the wake failed at least once: the invitee was
			// launched and never claimed (recorded in the audit trail).
			st.Attendance = "invited"
			events, _ := n.Store.EventsForTask(tr.Envelope.TaskID)
			for _, ev := range events {
				if ev["event"] == "wake_failed_no_claim" || ev["event"] == "wake_failed_final" {
					st.Attendance = "absent"
				}
			}
			if tr.State == envelope.StateFailed && st.Attendance == "invited" {
				st.Attendance = "absent"
			}
		default:
			st.Attendance = "invited"
		}
		res.Invitees = append(res.Invitees, st)
	}
	return 200, res, ""
}

// AgentStatus is one row of the roster view (§5).
type AgentStatus struct {
	ID           string   `json:"id"`
	Node         string   `json:"node"`
	Capabilities []string `json:"capabilities"`
	Tags         []string `json:"tags"`
	State        string   `json:"state"` // idle | working | awaiting-human | offline
}

// RosterView is the read-only overview of a structure (§5): every agent,
// its node, and its current state as far as this node can tell. Local
// agents report from this mailbox; remote agents report working /
// awaiting-human when this node holds such a copy, offline when their
// home node does not answer, and idle otherwise.
func (n *Node) RosterView() (int, map[string]any, string) {
	if n.Struct == nil {
		return 404, nil, "no structure configured on this node"
	}
	tasks, err := n.Store.AllTasks()
	if err != nil {
		return 500, nil, err.Error()
	}
	stateOf := map[string]string{}
	for _, tr := range tasks {
		to := tr.Envelope.To
		switch tr.State {
		case envelope.StateWorking:
			stateOf[to] = "working"
		case envelope.StateAwaitingHuman:
			if stateOf[to] != "working" {
				stateOf[to] = "awaiting-human"
			}
		}
	}
	reachable := map[string]bool{}
	var agents []AgentStatus
	for _, a := range n.Struct.Agents {
		st := stateOf[a.ID]
		if st == "" {
			if a.Node == n.Cfg.NodeID {
				st = "idle"
			} else {
				ok, seen := reachable[a.Node]
				if !seen {
					ok = n.peerReachable(a.Node)
					reachable[a.Node] = ok
				}
				if ok {
					st = "idle"
				} else {
					st = "offline"
				}
			}
		}
		agents = append(agents, AgentStatus{
			ID: a.ID, Node: a.Node, Capabilities: a.Capabilities, Tags: a.Tags, State: st,
		})
	}
	var rooms []map[string]any
	for _, r := range n.Struct.Rooms {
		rooms = append(rooms, map[string]any{"name": r.Name, "members": r.Members})
	}
	return 200, map[string]any{
		"node": n.Cfg.NodeID, "agents": agents, "rooms": rooms,
		"relations": n.Struct.Relations, "owners": n.Struct.Owners,
	}, ""
}

// peerReachable probes a peer node's health endpoint.
func (n *Node) peerReachable(nodeID string) bool {
	base, ok := n.Cfg.Peers[nodeID]
	if !ok {
		return false
	}
	req, err := http.NewRequest(http.MethodGet, base+"/healthz", nil)
	if err != nil {
		return false
	}
	resp, err := n.client.Do(req)
	if err != nil {
		return false
	}
	defer resp.Body.Close()
	return resp.StatusCode == 200
}
