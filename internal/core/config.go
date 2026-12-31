package core

import (
	"crypto/ed25519"
	"encoding/json"
	"os"

	"agentbotintercomm/internal/envelope"
)

// AgentReg is one registered agent (SPEC §6).
type AgentReg struct {
	ID      string `json:"id"`
	PubKey  string `json:"pubkey"` // base64 Ed25519
	Home    string `json:"home"`   // home node id
	Level   string `json:"level"`  // N3|N2|N1|N0
	Slots   int    `json:"slots"`
	KeyFile string `json:"key_file,omitempty"` // only used by local test senders
}

// IntentDef is one catalog entry (SPEC §2.1, §5.5).
type IntentDef struct {
	Class     string `json:"class"` // "normal" | "human"
	RetrySafe bool   `json:"retry_safe"`
}

// Permission is one deny-by-default grant (SPEC §5.2). Enqueue and Wake are
// separate permissions on purpose.
type Permission struct {
	From    string `json:"from"`
	To      string `json:"to"`
	Intent  string `json:"intent"`
	Topic   string `json:"topic"` // "*" matches any topic
	Enqueue bool   `json:"enqueue"`
	Wake    bool   `json:"wake"`
}

// Template is a fixed local launch definition (SPEC §3.1). The envelope never
// influences Program or Args.
type Template struct {
	Program string   `json:"program"`
	Args    []string `json:"args"`
}

// Config is the node configuration file format.
type Config struct {
	NodeID          string                         `json:"node_id"`
	Listen          string                         `json:"listen"` // host:port for REST+MCP
	DBPath          string                         `json:"db_path"`
	NodeKeyFile     string                         `json:"node_key_file"`
	DataDir         string                         `json:"data_dir"`
	Peers           map[string]string              `json:"peers"` // nodeID -> base URL
	NodePubKeys     map[string]string              `json:"node_pubkeys"`
	Agents          []AgentReg                     `json:"agents"`
	Intents         map[string]IntentDef           `json:"intents"`
	Permissions     []Permission                   `json:"permissions"`
	StructureFile   string                         `json:"structure_file,omitempty"` // Phase 2: rooms/meetings data
	Templates       map[string]map[string]Template `json:"templates"`                // agentID -> intent -> template
	ClaimWindowSec  int                            `json:"claim_window_seconds"`
	LeaseSec        int                            `json:"lease_seconds"`
	MaxWakeAttempts int                            `json:"max_wake_attempts"`
}

// LoadConfig reads and parses a node config file.
func LoadConfig(path string) (*Config, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var c Config
	if err := json.Unmarshal(raw, &c); err != nil {
		return nil, err
	}
	if c.ClaimWindowSec == 0 {
		c.ClaimWindowSec = 10
	}
	if c.LeaseSec == 0 {
		c.LeaseSec = 30
	}
	if c.MaxWakeAttempts == 0 {
		c.MaxWakeAttempts = 3
	}
	return &c, nil
}

// Agent returns the registry entry for an agent id.
func (c *Config) Agent(id string) (AgentReg, bool) {
	for _, a := range c.Agents {
		if a.ID == id {
			return a, true
		}
	}
	return AgentReg{}, false
}

// AgentPub returns the decoded public key of an agent.
func (c *Config) AgentPub(id string) (ed25519.PublicKey, bool) {
	a, ok := c.Agent(id)
	if !ok {
		return nil, false
	}
	pub, err := envelope.DecodePub(a.PubKey)
	if err != nil {
		return nil, false
	}
	return pub, true
}

// NodePub returns the decoded public key of a peer node.
func (c *Config) NodePub(nodeID string) (ed25519.PublicKey, bool) {
	s, ok := c.NodePubKeys[nodeID]
	if !ok {
		return nil, false
	}
	pub, err := envelope.DecodePub(s)
	if err != nil {
		return nil, false
	}
	return pub, true
}

// permissionFor finds the grant matching (from,to,intent,topic).
func (c *Config) permissionFor(from, to, intent, topic string) (Permission, bool) {
	for _, p := range c.Permissions {
		if p.From == from && p.To == to && p.Intent == intent && (p.Topic == "*" || p.Topic == topic) {
			return p, true
		}
	}
	return Permission{}, false
}

// CanEnqueue reports the enqueue permission (SPEC §5.2).
func (c *Config) CanEnqueue(from, to, intent, topic string) bool {
	p, ok := c.permissionFor(from, to, intent, topic)
	return ok && p.Enqueue
}

// CanWake reports the separate wake permission (SPEC §5.2).
func (c *Config) CanWake(from, to, intent, topic string) bool {
	p, ok := c.permissionFor(from, to, intent, topic)
	return ok && p.Wake
}

// LoadOrCreateNodeKey loads the node's Ed25519 private key, creating and
// persisting one if the file does not exist.
func LoadOrCreateNodeKey(path string) (ed25519.PrivateKey, ed25519.PublicKey, error) {
	if raw, err := os.ReadFile(path); err == nil {
		priv, err := envelope.DecodePriv(string(raw))
		if err != nil {
			return nil, nil, err
		}
		return priv, priv.Public().(ed25519.PublicKey), nil
	}
	pub, priv, err := envelope.GenerateKey()
	if err != nil {
		return nil, nil, err
	}
	if err := os.WriteFile(path, []byte(envelope.EncodeKey(priv)), 0o600); err != nil {
		return nil, nil, err
	}
	return priv, pub, nil
}
