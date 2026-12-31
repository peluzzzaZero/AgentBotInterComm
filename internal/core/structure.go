package core

import (
	"encoding/json"
	"os"
)

// Structure is the Phase-2 configuration file: pure data that declares
// agents, rooms and relations on top of the Phase-1 core (see
// docs/ESTRUCTURAS-SALAS-REUNIONES.md). The topology is configuration,
// never code: the same binary serves a flat team, a hierarchy or a mesh —
// only this file changes. A structure grants nothing by itself: the
// deny-by-default permission wall of the node config still decides what
// may be enqueued or woken.
type Structure struct {
	Agents    []StructureAgent  `json:"agents"`
	Rooms     []StructureRoom   `json:"rooms"`
	Relations []Relation        `json:"relations"`
	Owners    map[string]string `json:"owners"` // nodeID -> agentID that owns the node
}

// StructureAgent is one agent as declared in the structure.
type StructureAgent struct {
	ID           string   `json:"id"`
	Node         string   `json:"node"` // home node id
	Capabilities []string `json:"capabilities"`
	Tags         []string `json:"tags"` // interest tags, used to select meeting invitees
}

// StructureRoom is one group room: a name and its visible members.
type StructureRoom struct {
	Name    string   `json:"name"`
	Members []string `json:"members"`
}

// Relation is one typed edge between two agents. Only two types have
// effects in this minimal phase: "puede-convocar-a" gates meetings;
// "coordina-a" is data (shown in the roster view, no effect by itself).
type Relation struct {
	From string `json:"from"`
	Type string `json:"type"` // "coordina-a" | "puede-convocar-a"
	To   string `json:"to"`
}

// LoadStructure reads and parses a structure file. An empty path yields a
// nil structure (Phase-1 behaviour: rooms and meetings are disabled).
func LoadStructure(path string) (*Structure, error) {
	if path == "" {
		return nil, nil
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var s Structure
	if err := json.Unmarshal(raw, &s); err != nil {
		return nil, err
	}
	return &s, nil
}

// Agent returns the structure entry for an agent id.
func (s *Structure) Agent(id string) (StructureAgent, bool) {
	if s == nil {
		return StructureAgent{}, false
	}
	for _, a := range s.Agents {
		if a.ID == id {
			return a, true
		}
	}
	return StructureAgent{}, false
}

// Room returns the room declaration for a name.
func (s *Structure) Room(name string) (StructureRoom, bool) {
	if s == nil {
		return StructureRoom{}, false
	}
	for _, r := range s.Rooms {
		if r.Name == name {
			return r, true
		}
	}
	return StructureRoom{}, false
}

// IsMember reports whether an agent belongs to a room.
func (s *Structure) IsMember(room, agentID string) bool {
	r, ok := s.Room(room)
	if !ok {
		return false
	}
	for _, m := range r.Members {
		if m == agentID {
			return true
		}
	}
	return false
}

// CanConvoke reports whether a "puede-convocar-a" relation from->to exists.
func (s *Structure) CanConvoke(from, to string) bool {
	if s == nil {
		return false
	}
	for _, rel := range s.Relations {
		if rel.From == from && rel.To == to && rel.Type == "puede-convocar-a" {
			return true
		}
	}
	return false
}

// OwnerOf returns the agent that owns a node, per the structure.
func (s *Structure) OwnerOf(nodeID string) string {
	if s == nil {
		return ""
	}
	return s.Owners[nodeID]
}

// AgentsByTag returns the ids of agents carrying an interest tag.
func (s *Structure) AgentsByTag(tag string) []string {
	if s == nil {
		return nil
	}
	var out []string
	for _, a := range s.Agents {
		for _, t := range a.Tags {
			if t == tag {
				out = append(out, a.ID)
			}
		}
	}
	return out
}
